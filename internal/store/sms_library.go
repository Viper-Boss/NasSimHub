// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

const (
	libraryPage  = 60
	libraryScan  = 500
	libraryBatch = 250
)

var ErrLibraryInput = errors.New("invalid message library input")
var ErrLibraryKey = errors.New("message library secrets unavailable")

type LibraryBox interface {
	Seal([]byte, []byte) ([]byte, []byte, error)
	Open([]byte, []byte, []byte) ([]byte, error)
}

type LibraryQuery struct {
	View    string `json:"view"`
	Line    string `json:"line_id"`
	Keyword string `json:"keyword"`
	Sender  string `json:"sender"`
	Contact string `json:"contact"`
	Since   string `json:"since"`
	Before  string `json:"before"`
	Min     string `json:"min"`
	Max     string `json:"max"`
	Topic   string `json:"topic"`
	Purpose string `json:"purpose"`
	Cursor  string `json:"cursor"`
}
type LibraryRules struct {
	Allow      []string `json:"allow"`
	Block      []string `json:"block"`
	Keywords   []string `json:"keywords"`
	Promotions bool     `json:"promotions"`
	AutoClean  bool     `json:"auto_clean"`
}
type LibraryRequest struct {
	Correction *BrandEdit      `json:"correction,omitempty"`
	Action     string          `json:"action"`
	Query      LibraryQuery    `json:"query"`
	Rules      *LibraryRules   `json:"rules"`
	IDs        []string        `json:"ids"`
	Records    []LibraryRecord `json:"records"`
}
type LibraryRecord struct {
	Line      string `json:"line_id"`
	Peer      string `json:"peer"`
	At        string `json:"timestamp"`
	Direction string `json:"direction"`
	Content   string `json:"content"`
}
type LibraryRow struct {
	LibraryRecord
	ID      string           `json:"id"`
	Details smsclass.Details `json:"details"`
	Junk    bool             `json:"junk"`
	Reason  string           `json:"reason,omitempty"`
	Cluster string           `json:"cluster,omitempty"`
	Expires string           `json:"expires,omitempty"`
}
type LibraryResult struct {
	Brands     []SMSBrand    `json:"brands,omitempty"`
	Rows       []LibraryRow  `json:"rows"`
	Next       string        `json:"next,omitempty"`
	Rules      *LibraryRules `json:"rules,omitempty"`
	Count      int           `json:"count"`
	Duplicates int           `json:"duplicates"`
	Now        string        `json:"now"`
	Scanned    int           `json:"scanned"`
}

func validLibraryField(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (r LibraryRules) valid() bool {
	for _, list := range [][]string{r.Allow, r.Block, r.Keywords} {
		if len(list) > 128 {
			return false
		}
		for _, v := range list {
			if !validLibraryField(v, 160) || strings.TrimSpace(v) == "" {
				return false
			}
		}
	}
	return true
}
func librarySender(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(s))
}
func (r LibraryRules) match(row LibraryRow, manual string) (bool, string) {
	if row.Direction != "incoming" {
		return false, ""
	}
	if manual == "keep" {
		return false, "restored"
	}
	if manual == "junk" {
		return true, "manual"
	}
	number := librarySender(row.Peer)
	match := func(s string) bool { return number != "" && librarySender(s) == number }
	if slices.ContainsFunc(r.Allow, match) {
		return false, "allow"
	}
	if slices.ContainsFunc(r.Block, match) {
		return true, "block"
	}
	// Never silently file a code or a security alert because it has marketing copy.
	if row.Details.Code != "" || row.Details.Has("security") {
		return false, "priority"
	}
	text := strings.ToLower(row.Content)
	for _, k := range r.Keywords {
		if strings.Contains(text, strings.ToLower(strings.TrimSpace(k))) {
			return true, "keyword"
		}
	}
	if r.Promotions && row.Details.Has("promo") {
		return true, "promotion"
	}
	return false, ""
}
func libraryRulesAAD(owner string) []byte { return []byte("sms-library/v1/rules/" + owner) }
func readLibraryPrefs(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner string, box LibraryBox) (libraryPrefs, error) {
	var r libraryPrefs
	var nonce, payload []byte
	err := db.QueryRowContext(ctx, `SELECT nonce,payload FROM sms_library_rules WHERE owner=?`, owner).Scan(&nonce, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		r.AutoClean = true
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if box == nil {
		return r, ErrLibraryKey
	}
	raw, err := box.Open(nonce, payload, libraryRulesAAD(owner))
	if err != nil {
		return r, ErrLibraryKey
	}
	err = json.Unmarshal(raw, &r)
	if err != nil || !r.valid() {
		return r, ErrLibraryKey
	}
	return r, nil
}

func idNumber(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != raw {
		return 0, ErrLibraryInput
	}
	return n, nil
}

type libraryFilter struct {
	LibraryQuery
	since, before time.Time
	min, max      int64
	cursor        int64
}

func (q LibraryQuery) filter() (libraryFilter, error) {
	f := libraryFilter{LibraryQuery: q, max: 1 << 62}
	for _, v := range []string{q.Line, q.Keyword, q.Sender, q.Contact, q.Topic, q.Purpose} {
		if !validLibraryField(v, 256) {
			return f, ErrLibraryInput
		}
	}
	switch q.View {
	case "inbox", "all", "vault", "junk", "archive", "facts":
	default:
		return f, ErrLibraryInput
	}
	var err error
	if q.Cursor != "" {
		if f.cursor, err = idNumber(q.Cursor); err != nil {
			return f, err
		}
	}
	if q.Since != "" {
		if f.since, err = time.Parse(time.RFC3339Nano, q.Since); err != nil {
			return f, ErrLibraryInput
		}
	}
	if q.Before != "" {
		if f.before, err = time.Parse(time.RFC3339Nano, q.Before); err != nil || !f.before.After(f.since) {
			return f, ErrLibraryInput
		}
	}
	var ok bool
	if q.Min != "" {
		if f.min, ok = smsclass.Fen(q.Min); !ok {
			return f, ErrLibraryInput
		}
	}
	if q.Max != "" {
		if f.max, ok = smsclass.Fen(q.Max); !ok || f.max < f.min {
			return f, ErrLibraryInput
		}
	}
	f.Sender = librarySender(q.Sender)
	f.Contact = strings.ToLower(strings.TrimSpace(q.Contact))
	if f.Contact != "" && f.View == "archive" {
		return f, ErrLibraryInput
	}
	f.Keyword = strings.ToLower(strings.TrimSpace(q.Keyword))
	return f, nil
}
func (f libraryFilter) accept(row *LibraryRow, at, now time.Time, rules LibraryRules, manual string) bool {
	if at.Before(f.since) || !f.before.IsZero() && !at.Before(f.before) {
		return false
	}
	if f.Sender != "" && !strings.Contains(librarySender(row.Peer), f.Sender) {
		return false
	}
	if f.Keyword != "" {
		body := strings.ToLower(row.Content)
		for _, word := range strings.Fields(f.Keyword) {
			if !strings.Contains(body, word) {
				return false
			}
		}
	}
	d := smsclass.Extract(row.Content)
	if f.Topic != "" && !d.Has(f.Topic) || f.Purpose != "" && f.Purpose != d.Purpose {
		return false
	}
	if (f.Min != "" || f.Max != "") && !slices.ContainsFunc(d.Amounts, func(v int64) bool { return v >= f.min && v <= f.max }) {
		return false
	}
	row.Details = d
	row.Junk, row.Reason = rules.match(*row, manual)
	switch f.View {
	case "vault":
		if row.Direction != "incoming" || d.Code == "" || at.IsZero() || at.After(now.Add(30*time.Second)) || row.Junk {
			return false
		}
		end := at.Add(time.Duration(d.Lifetime) * time.Second)
		row.Expires = databaseTime(end)
		if !now.Before(end) {
			if rules.AutoClean {
				return false
			}
			row.Details.Code = ""
		}
		row.Content = ""
		row.Details.Items = nil
		row.Details.Amounts = nil
	case "inbox":
		if row.Junk {
			return false
		}
	case "junk":
		if !row.Junk {
			return false
		}
	case "facts":
		if len(d.Items) == 0 || row.Junk || row.Direction != "incoming" {
			return false
		}
	}
	if f.View != "vault" {
		row.Details.Code = ""
		if row.Direction == "incoming" {
			if key := d.Template(row.Content); key != "" {
				id := sha256.Sum256([]byte(key))
				row.Cluster = fmt.Sprintf("%x", id[:12])
			}
		}
	}
	return true
}

func archiveAAD(owner, line, at string, digest []byte) []byte {
	return []byte(fmt.Sprintf("sms-library/v1/archive/%q/%q/%q/%x", owner, line, at, digest))
}

// Page by immutable local ID, not a carrier timestamp. The upper bound on
// scanned records also applies to sparse matches and private archive reads.
func (s *Store) readLibrary(ctx context.Context, p auth.Principal, f libraryFilter, box LibraryBox) (LibraryResult, error) {
	now := time.Now().UTC()
	out := LibraryResult{Rows: []LibraryRow{}, Now: databaseTime(now)}
	prefs, err := readLibraryPrefs(ctx, s.database, p.UserID, box)
	if err != nil {
		return out, err
	}
	rules := prefs.LibraryRules
	out.Rules = &rules
	scope, args, _ := principalLineScope(ctx, "m.line_id")
	args = append([]any{p.UserID}, args...)
	sqlText := `SELECT m.id,m.line_id,COALESCE(CAST(m.timestamp AS TEXT),CAST(m.created_at AS TEXT),''),m.peer,m.type,m.content,COALESCE(l.label,'')
 FROM sms m LEFT JOIN sms_library_labels l ON l.message=m.id AND l.owner=?
 WHERE m.deleted_at IS NULL AND m.type IN (1,2) AND ` + scope
	if f.View == "archive" {
		if box == nil {
			return out, ErrLibraryKey
		}
		sqlText = `SELECT m.id,m.line_id,m.stamp,m.digest,m.nonce,m.payload
 FROM sms_library_archive m WHERE m.owner=? AND ` + scope
	} else if f.View == "vault" || f.View == "junk" || f.View == "facts" {
		sqlText += " AND m.type=1"
	}
	if f.Line != "" {
		sqlText += " AND m.line_id=?"
		args = append(args, f.Line)
	}
	if f.Contact != "" {
		// Search only this account's address book. EXISTS avoids duplicates
		// when a number is listed under more than one matching contact.
		sqlText += ` AND EXISTS (SELECT 1 FROM contact_phones cp
 JOIN contacts c ON c.id=cp.contact_id
 WHERE cp.canonical_e164=m.peer AND c.owner_user_id=? AND instr(lower(c.display_name),?)>0)`
		args = append(args, p.UserID, f.Contact)
	}
	if f.cursor > 0 {
		sqlText += " AND m.id<?"
		args = append(args, f.cursor)
	}
	sqlText += " ORDER BY m.id DESC LIMIT ?"
	args = append(args, libraryScan+1)
	rows, err := s.database.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	last := ""
	bytesRead := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if out.Scanned >= libraryScan || len(out.Rows) >= libraryPage || bytesRead >= 1<<20 {
			out.Next = last
			break
		}
		var row LibraryRow
		var id int64
		var label string
		if f.View == "archive" {
			var digest, nonce, payload []byte
			var line, at string
			if err := rows.Scan(&id, &line, &at, &digest, &nonce, &payload); err != nil {
				return out, err
			}
			raw, err := box.Open(nonce, payload, archiveAAD(p.UserID, line, at, digest))
			if err != nil || json.Unmarshal(raw, &row.LibraryRecord) != nil || row.Line != line || row.At != at {
				return out, ErrLibraryKey
			}
		} else {
			var kind int
			if err := rows.Scan(&id, &row.Line, &row.At, &row.Peer, &kind, &row.Content, &label); err != nil {
				return out, err
			}
			row.Direction = "incoming"
			if kind == 2 {
				row.Direction = "outgoing"
			}
		}
		row.ID = strconv.FormatInt(id, 10)
		last = row.ID
		out.Scanned++
		bytesRead += len(row.Content)
		at, _ := time.Parse(time.RFC3339Nano, row.At)
		if f.accept(&row, at, now, rules, label) {
			out.Rows = append(out.Rows, row)
		}
	}
	return out, rows.Err()
}
