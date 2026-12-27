// SPDX-License-Identifier: AGPL-3.0-only
package store

import "context"

// Only an empty tag may inherit a detached line's appearance. A concurrent
// label edit wins. Historical rows and subscriptions stay with the old line.
func (s *Store) InheritAppearance(ctx context.Context, source, target string) error {
	if source == "" || target == "" || source == target {
		return ErrLineValidation
	}
	res, err := s.database.ExecContext(ctx, `UPDATE modemdeck_lines AS dst
 SET line_label=src.line_label, line_color=COALESCE(NULLIF(src.line_color,''),dst.line_color),
 updated_at=CURRENT_TIMESTAMP FROM modemdeck_lines AS src
 WHERE src.line_id=? AND dst.line_id=? AND dst.line_label=''`, source, target)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLineNotFound
	}
	return nil
}
