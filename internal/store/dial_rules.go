// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type DialPrefix struct {
	Prefix string `json:"prefix"`
	LineID string `json:"line_id"`
}
type DialRulesInput struct {
	Action   string       `json:"action"`
	Revision *int64       `json:"revision,omitempty"`
	Prefixes []DialPrefix `json:"prefixes,omitempty"`
}
type DialRulesResult struct {
	Revision int64             `json:"revision"`
	Prefixes []DialPrefix      `json:"prefixes"`
	Contacts map[string]string `json:"contacts"`
}

var dialPrefix = regexp.MustCompile(`^([+][1-9][0-9]{0,14}|[0-9]{1,15})$`)

// Return only line preferences. This small projection works even when the
// matching contact hasn't been paged into the browser yet. A blank line for
// an existing rule requires review; a revoked grant must never fall through.
func (s *Store) DialRules(ctx context.Context, in DialRulesInput) (DialRulesResult, error) {
	var out DialRulesResult
	owner, ok := contactOwnerScope(ctx)
	if !ok {
		return out, ErrContactNotFound
	}
	edit := in.Action == "replace"
	if (!edit && (in.Action != "read" || in.Revision != nil || in.Prefixes != nil)) ||
		(edit && (in.Revision == nil || in.Prefixes == nil || len(in.Prefixes) > 64)) {
		return out, contactValidation("rules", "invalid")
	}
	tx, err := s.database.BeginTx(ctx, &sql.TxOptions{ReadOnly: !edit})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var saved string
	err = tx.QueryRowContext(ctx, "SELECT revision,prefixes FROM contact_dial_rules WHERE owner=?", owner).Scan(&out.Revision, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		saved = "[]"
	} else if err != nil {
		return out, err
	}
	if err = json.Unmarshal([]byte(saved), &out.Prefixes); err != nil {
		return out, err
	}
	if edit {
		if *in.Revision != out.Revision {
			return out, ErrContactRevisionConflict
		}
		seen := make(map[string]bool)
		for _, rule := range in.Prefixes {
			if !dialPrefix.MatchString(rule.Prefix) || seen[rule.Prefix] || rule.LineID == "" || len(rule.LineID) > 64 || strings.TrimSpace(rule.LineID) != rule.LineID || !principalCanAccessLine(ctx, rule.LineID) {
				return out, contactValidation("prefixes", "invalid")
			}
			seen[rule.Prefix] = true
		}
		raw, err := json.Marshal(in.Prefixes)
		if err != nil {
			return out, err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO contact_dial_rules(owner,revision,prefixes) VALUES (?,1,?)
   ON CONFLICT(owner) DO UPDATE SET revision=revision+1,prefixes=excluded.prefixes WHERE revision=?`, owner, string(raw), out.Revision)
		if err != nil {
			return out, err
		}
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			return out, ErrContactRevisionConflict
		}
		out.Revision++
		out.Prefixes = in.Prefixes
	}
	for i, r := range out.Prefixes {
		if !principalCanAccessLine(ctx, r.LineID) {
			out.Prefixes[i].LineID = ""
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.canonical_e164,c.preferred_line_id FROM contacts c JOIN contact_phones p ON c.id=p.contact_id
 WHERE c.owner_user_id=? AND c.preferred_line_id<>'' AND p.canonical_e164<>''`, owner)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Contacts = make(map[string]string)
	for rows.Next() {
		var number, line string
		if err := rows.Scan(&number, &line); err != nil {
			return out, err
		}
		old, found := out.Contacts[number]
		if !principalCanAccessLine(ctx, line) || (found && old != line) {
			line = ""
		}
		out.Contacts[number] = line
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	return out, nil
}
