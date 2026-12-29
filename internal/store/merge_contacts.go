// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MergeContacts keeps the first entry. Never perform this as a delete followed
// by an unrelated HTTP save. Both revisions and ownership must still match
// the preview, including for the entry that is about to disappear.
func (s *Store) MergeContacts(ctx context.Context, pair []ContactRevision) (Contact, error) {
	if len(pair) != 2 || pair[0].ID == pair[1].ID {
		return Contact{}, contactValidation("contacts", "pair")
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return Contact{}, err
	}
	defer tx.Rollback()
	var rows [2]Contact
	owner, scoped := contactOwnerScope(ctx)
	if !scoped || owner == "" {
		return Contact{}, ErrContactNotFound
	}
	for i, r := range pair {
		if id, e := validateContactID(r.ID); e != nil || id != r.ID || r.Revision <= 0 {
			return Contact{}, contactValidation("contacts", "revision")
		}
		row, e := contactByID(ctx, tx, r.ID)
		if e != nil {
			return Contact{}, e
		}
		if row.Revision != r.Revision {
			return Contact{}, ErrContactRevisionConflict
		}
		if row.PreferredLineID != "" && !principalCanAccessLine(ctx, row.PreferredLineID) {
			return Contact{}, contactValidation("preferred_line_id", "unknown")
		}
		rows[i] = row
	}
	keep, other := rows[0], rows[1]
	count := len(keep.Phones)
	known := make(map[string]bool, count)
	for _, phone := range keep.Phones {
		known[phone.CanonicalE164] = true
	}
	for _, phone := range other.Phones {
		if phone.CanonicalE164 == "" || !known[phone.CanonicalE164] {
			count++
		}
	}
	if count > MaxContactPhones {
		return Contact{}, contactValidation("phones", "too_many")
	}
	notes := strings.TrimSpace(keep.Notes)
	if other.Notes != "" && other.Notes != notes {
		notes = strings.TrimSpace(notes + "\n" + other.Notes)
	}
	if utf8.RuneCountInString(notes) > MaxContactNotesLength {
		return Contact{}, contactValidation("notes", "too_long")
	}
	if keep.Avatar == "" {
		keep.Avatar = other.Avatar
	}
	if keep.PreferredLineID == "" {
		keep.PreferredLineID = other.PreferredLineID
	}
	result, err := tx.ExecContext(ctx, `UPDATE contacts SET avatar=?,notes=?,preferred_line_id=?,is_favorite=?,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=? AND owner_user_id=? AND revision=?`, keep.Avatar, notes, keep.PreferredLineID, keep.Favorite || other.Favorite, keep.ID, owner, keep.Revision)
	if err != nil {
		return Contact{}, fmt.Errorf("merge contact: %w", err)
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return Contact{}, ErrContactRevisionConflict
	}
	// Preserve phone IDs and the account profile. There can be only one primary.
	// Editing a contact requires unique canonical numbers. Leave exact duplicates
	// attached to the source for the cascading delete, keeping the primary's labels.
	if _, err = tx.ExecContext(ctx, `UPDATE contact_phones SET contact_id=?,is_primary=0 WHERE contact_id=?
 AND canonical_e164 NOT IN (SELECT canonical_e164 FROM contact_phones WHERE contact_id=? AND canonical_e164<>'')`, keep.ID, other.ID, keep.ID); err != nil {
		return Contact{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE modemdeck_user_profile_contacts SET contact_id=?,updated_at=CURRENT_TIMESTAMP WHERE contact_id=?`, keep.ID, other.ID); err != nil {
		return Contact{}, err
	}
	result, err = tx.ExecContext(ctx, `DELETE FROM contacts WHERE id=? AND owner_user_id=? AND revision=?`, other.ID, owner, other.Revision)
	if err != nil {
		return Contact{}, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return Contact{}, ErrContactRevisionConflict
	}
	merged, err := contactByID(ctx, tx, keep.ID)
	if err != nil {
		return Contact{}, err
	}
	if err = tx.Commit(); err != nil {
		return Contact{}, err
	}
	return merged, nil
}
