// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

// A correction changes only the owner's grouping. It is deliberately scoped
// to an exact SIM line, sender and claimed signature, never the sender alone.
type SMSBrand struct {
	Line   string `json:"line_id"`
	Peer   string `json:"peer"`
	Source string `json:"source"`
	Label  string `json:"label"` // Empty means opt this claim out of grouping.
}

type BrandEdit struct {
	ID    string `json:"id"`
	Mode  string `json:"mode"`
	Label string `json:"label"`
}

// Preserve the encrypted v1 rules format. Ordinary spam-rule reads and
// updates never expose or overwrite previously saved brand corrections.
type libraryPrefs struct {
	LibraryRules
	Brands []SMSBrand `json:"brands,omitempty"`
}

func (s *Store) libraryPreferences(ctx context.Context, p auth.Principal, req LibraryRequest, box LibraryBox) (LibraryResult, error) {
	var out LibraryResult
	if len(req.IDs)+len(req.Records) > 0 || req.Query != (LibraryQuery{}) ||
		(req.Action == "rules") != (req.Rules != nil) || (req.Action == "brand") != (req.Correction != nil) ||
		req.Rules != nil && !req.Rules.valid() {
		return out, ErrLibraryInput
	}
	if req.Action != "brands" && box == nil {
		return out, ErrLibraryKey
	}
	tx, err := s.database.BeginTx(ctx, &sql.TxOptions{ReadOnly: req.Action == "brands"})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	prefs, err := readLibraryPrefs(ctx, tx, p.UserID, box)
	if err != nil {
		return out, err
	}
	if req.Rules != nil {
		prefs.LibraryRules = *req.Rules
		out.Rules = req.Rules
	}
	if edit := req.Correction; edit != nil {
		id, err := idNumber(edit.ID)
		if err != nil {
			return out, err
		}
		var b SMSBrand
		var text string
		scope, values, _ := principalLineScope(ctx, "line_id")
		err = tx.QueryRowContext(ctx, "SELECT line_id,peer,content FROM sms WHERE id=? AND deleted_at IS NULL AND type=1 AND "+scope, append([]any{id}, values...)...).Scan(&b.Line, &b.Peer, &text)
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrLibraryInput
		}
		if err != nil {
			return out, err
		}
		b.Source = smsclass.Extract(text).Platform
		b.Label = strings.TrimSpace(edit.Label)
		if !validLibraryField(b.Source, 128) || !validLibraryField(b.Peer, 256) || b.Peer == "" ||
			!validLibraryField(edit.Label, 128) || utf8.RuneCountInString(b.Label) > 32 || strings.IndexFunc(b.Label, func(r rune) bool { return unicode.Is(unicode.Cf, r) }) >= 0 {
			return out, ErrLibraryInput
		}
		switch edit.Mode {
		case "set":
			if b.Label == "" {
				return out, ErrLibraryInput
			}
		case "exclude", "reset":
			if edit.Label != "" {
				return out, ErrLibraryInput
			}
		default:
			return out, ErrLibraryInput
		}
		prefs.Brands = slices.DeleteFunc(prefs.Brands, func(x SMSBrand) bool { return x.Line == b.Line && x.Peer == b.Peer && x.Source == b.Source })
		if edit.Mode != "reset" {
			if len(prefs.Brands) >= 512 {
				return out, ErrLibraryInput
			}
			prefs.Brands = append(prefs.Brands, b)
		}
	}
	if req.Action != "brands" {
		raw, err := json.Marshal(prefs)
		if err != nil {
			return out, err
		}
		nonce, payload, err := box.Seal(raw, libraryRulesAAD(p.UserID))
		if err != nil {
			return out, ErrLibraryKey
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sms_library_rules(owner,nonce,payload) VALUES(?,?,?) ON CONFLICT(owner) DO UPDATE SET nonce=excluded.nonce,payload=excluded.payload`, p.UserID, nonce, payload)
		if err != nil {
			return out, err
		}
	}
	if req.Action != "rules" {
		for _, b := range prefs.Brands {
			if p.CanAccessLine(b.Line) {
				out.Brands = append(out.Brands, b)
			}
		}
	}
	return out, tx.Commit()
}
