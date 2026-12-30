// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

func TestLibraryCombinationAndPrivateContact(t *testing.T) {
	s, ctx, box := libraryFixture(t)
	_, err := s.database.ExecContext(ctx, `INSERT INTO contacts(id,owner_user_id,display_name) VALUES ('a','member-a','海岸银行客服'),('b','member-b','私人备注');
 INSERT INTO contact_phones(id,contact_id,canonical_e164) VALUES('p1','a','101'),('p2','b','101');`)
	if err != nil {
		t.Fatal(err)
	}
	q := LibraryQuery{View: "all", Line: "red", Sender: "01", Contact: "银行客服", Topic: "code", Since: databaseTime(time.Now().Add(-time.Minute)), Before: databaseTime(time.Now().Add(time.Minute))}
	get := func(want string) {
		t.Helper()
		out, err := s.MessageLibrary(ctx, LibraryRequest{Action: "search", Query: q}, box)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(out.Rows) > 0 || want != "" && (len(out.Rows) != 1 || out.Rows[0].ID != want) {
			t.Fatal("incorrect intersection", len(out.Rows))
		}
	}
	get("2")
	q.Contact = "私人备注"
	get("")
	q.Contact = "%"
	get("")
	q.Contact = "海岸"
	q.Sender = "102"
	get("")
	q.Sender = "101"
	q.Topic = "purchase"
	get("1")
}

func TestLibraryBrandEditsNeverCrossUserLineOrChangeSMS(t *testing.T) {
	s, ctx, box := libraryFixture(t)
	others := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "member-b", AllowedLineIDs: []string{"red"}})
	revoked := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "member-a", AllowedLineIDs: []string{"blue"}})
	apply := func(edit BrandEdit, invalid bool) {
		t.Helper()
		_, err := s.MessageLibrary(ctx, LibraryRequest{Action: "brand", Correction: &edit}, box)
		if invalid && !errors.Is(err, ErrLibraryInput) || !invalid && err != nil {
			t.Fatal(err)
		}
	}
	check := func(viewer context.Context, want string) {
		t.Helper()
		out, err := s.MessageLibrary(viewer, LibraryRequest{Action: "brands"}, box)
		if err != nil {
			t.Fatal(err)
		}
		if (want == "none" && len(out.Brands) != 0) || (want != "none" && (len(out.Brands) != 1 || out.Brands[0] != (SMSBrand{Line: "red", Peer: "101", Source: "海岸银行", Label: want}))) {
			t.Fatal("wrong brand scope")
		}
	}
	apply(BrandEdit{ID: "1", Mode: "set", Label: " 海岸信用卡 "}, false)
	check(ctx, "海岸信用卡")
	check(others, "none")
	check(revoked, "none")
	_, err := s.MessageLibrary(ctx, LibraryRequest{Action: "rules", Rules: &LibraryRules{Allow: []string{"101"}}}, box)
	if err != nil {
		t.Fatal(err)
	}
	check(ctx, "海岸信用卡")
	var payload []byte
	if err = s.database.QueryRowContext(ctx, "SELECT payload FROM sms_library_rules WHERE owner='member-a'").Scan(&payload); err != nil || bytes.Contains(payload, []byte("海岸")) {
		t.Fatal("unencrypted preference")
	}
	apply(BrandEdit{ID: "4", Mode: "set", Label: "forbidden"}, true)
	apply(BrandEdit{ID: "1", Mode: "set", Label: "\u202e"}, true)
	apply(BrandEdit{ID: "1", Mode: "set", Label: " "}, true)
	apply(BrandEdit{ID: "1", Mode: "other"}, true)
	check(ctx, "海岸信用卡")
	apply(BrandEdit{ID: "2", Mode: "exclude"}, false)
	check(ctx, "")
	apply(BrandEdit{ID: "1", Mode: "reset"}, false)
	check(ctx, "none")
	out, err := s.MessageLibrary(ctx, LibraryRequest{Action: "search", Query: LibraryQuery{View: "all", Topic: "purchase"}}, box)
	if err != nil || len(out.Rows) != 1 || out.Rows[0].Peer != "101" || out.Rows[0].Content != "【海岸银行】本次消费￥125.30，账户余额500元" || out.Rows[0].Reason != "allow" {
		t.Fatal("original message or spam rules changed")
	}
}
