// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"testing"
)

func TestInheritAppearancePreservesIdentity(t *testing.T) {
	s := newHardwareTestStore(t)
	ctx := context.Background()
	if _, err := s.database.ExecContext(ctx, `INSERT INTO modemdeck_lines(line_id,line_label,line_color,phone_number) VALUES ('line_a','alpha','violet','101'),('line_b','','','102')`); err != nil {
		t.Fatal(err)
	}
	if err := s.InheritAppearance(ctx, "line_a", "line_b"); err != nil {
		t.Fatal(err)
	}
	if err := s.InheritAppearance(ctx, "line_a", "line_b"); err == nil {
		t.Fatal("overwrote existing label")
	}
	var n int
	if err := s.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM modemdeck_lines WHERE line_label='alpha' AND line_color='violet' AND (line_id='line_a' AND phone_number='101' OR line_id='line_b' AND phone_number='102')`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
