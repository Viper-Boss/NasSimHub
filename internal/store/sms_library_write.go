// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// Restores go into the owner's read-only archive, never the shared modem
// inbox. Imported texts cannot trigger notifications, forwarding, SIM plan
// parsing, read acknowledgements, delivery reports or verification codes.
func (s *Store) MessageLibrary(ctx context.Context, req LibraryRequest, box LibraryBox) (LibraryResult, error) {
	var empty LibraryResult
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || req.Query.Line != "" && !p.CanAccessLine(req.Query.Line) {
		return empty, ErrLibraryInput
	}
	switch req.Action {
	case "search":
		if len(req.IDs)+len(req.Records) > 0 || req.Rules != nil {
			return empty, ErrLibraryInput
		}
		f, err := req.Query.filter()
		if err != nil {
			return empty, err
		}
		return s.readLibrary(ctx, p, f, box)
	case "rules":
		if req.Rules == nil || !req.Rules.valid() || len(req.IDs)+len(req.Records) > 0 {
			return empty, ErrLibraryInput
		}
		if box == nil {
			return empty, ErrLibraryKey
		}
		raw, err := json.Marshal(req.Rules)
		if err != nil {
			return empty, err
		}
		nonce, payload, err := box.Seal(raw, libraryRulesAAD(p.UserID))
		if err != nil {
			return empty, ErrLibraryKey
		}
		_, err = s.database.ExecContext(ctx, `INSERT INTO sms_library_rules(owner,nonce,payload) VALUES(?,?,?) ON CONFLICT(owner) DO UPDATE SET nonce=excluded.nonce,payload=excluded.payload`, p.UserID, nonce, payload)
		return LibraryResult{Rules: req.Rules}, err
	case "junk", "keep", "auto", "archive", "purge":
		if req.Rules != nil || len(req.IDs) == 0 || len(req.IDs) > libraryBatch || len(req.Records) > 0 {
			return empty, ErrLibraryInput
		}
	case "restore":
		if req.Rules != nil || len(req.IDs) > 0 || len(req.Records) == 0 || len(req.Records) > libraryBatch {
			return empty, ErrLibraryInput
		}
	default:
		return empty, ErrLibraryInput
	}
	if (req.Action == "archive" || req.Action == "restore") && box == nil {
		return empty, ErrLibraryKey
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	out := LibraryResult{}
	seen := make(map[int64]bool)
	scope, values, _ := principalLineScope(ctx, "line_id")
	for _, raw := range req.IDs {
		id, err := idNumber(raw)
		if err != nil || seen[id] {
			return empty, ErrLibraryInput
		}
		seen[id] = true
		if req.Action == "purge" {
			result, err := tx.ExecContext(ctx, `DELETE FROM sms_library_archive WHERE owner=? AND id=? AND `+scope, append([]any{p.UserID, id}, values...)...)
			if err != nil {
				return empty, err
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return empty, ErrLibraryInput
			}
			out.Count++
			continue
		}
		var r LibraryRecord
		var kind int
		err = tx.QueryRowContext(ctx, `SELECT line_id,peer,type,content,COALESCE(CAST(timestamp AS TEXT),CAST(created_at AS TEXT),'') FROM sms WHERE id=? AND deleted_at IS NULL AND `+scope, append([]any{id}, values...)...).Scan(&r.Line, &r.Peer, &kind, &r.Content, &r.At)
		if errors.Is(err, sql.ErrNoRows) {
			return empty, ErrLibraryInput
		}
		if err != nil {
			return empty, err
		}
		if kind != 1 && kind != 2 {
			return empty, ErrLibraryInput
		}
		if req.Action == "archive" {
			r.Direction = "incoming"
			if kind == 2 {
				r.Direction = "outgoing"
			}
			req.Records = append(req.Records, r)
			continue
		}
		if kind != 1 {
			return empty, ErrLibraryInput
		}
		if req.Action == "auto" {
			_, err = tx.ExecContext(ctx, `DELETE FROM sms_library_labels WHERE owner=? AND message=?`, p.UserID, id)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO sms_library_labels(owner,message,label) VALUES(?,?,?) ON CONFLICT(owner,message) DO UPDATE SET label=excluded.label`, p.UserID, id, req.Action)
		}
		if err != nil {
			return empty, err
		}
		out.Count++
	}
	for _, r := range req.Records {
		if !p.CanAccessLine(r.Line) || !validLibraryField(r.Peer, 256) || strings.TrimSpace(r.Peer) == "" ||
			!utf8.ValidString(r.Content) || strings.ContainsRune(r.Content, 0) || len(r.Content) > 65536 ||
			(r.Direction != "incoming" && r.Direction != "outgoing") {
			return empty, ErrLibraryInput
		}
		at, err := time.Parse(time.RFC3339Nano, r.At)
		if err != nil || at.Year() < 1970 || at.Year() > 9998 {
			return empty, ErrLibraryInput
		}
		r.At = databaseTime(at)
		data, err := json.Marshal(r)
		if err != nil {
			return empty, err
		}
		digest := sha256.Sum256(data)
		nonce, payload, err := box.Seal(data, archiveAAD(p.UserID, r.Line, r.At, digest[:]))
		if err != nil {
			return empty, ErrLibraryKey
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO sms_library_archive(owner,line_id,stamp,digest,nonce,payload)
 VALUES(?,?,?,?,?,?) ON CONFLICT(owner,line_id,digest) DO NOTHING`, p.UserID, r.Line, r.At, digest[:], nonce, payload)
		if err != nil {
			return empty, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return empty, err
		}
		out.Count += int(count)
		if count == 0 {
			out.Duplicates++
		}
	}
	if err := tx.Commit(); err != nil {
		return empty, err
	}
	return out, nil
}
