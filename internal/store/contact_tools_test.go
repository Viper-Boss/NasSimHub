// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"errors"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

func TestContactToolsAtomicMerge(t *testing.T) {
	s, db := newContactTestStore(t)
	const user = "sample"
	if _, e := db.Exec("INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES ('sample','sample','!','member')"); e != nil {
		t.Fatal(e)
	}
	ctx := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: user, Role: auth.RoleMember, AllowedLineIDs: []string{"line_demo"}})
	alien := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "another", Role: auth.RoleMember})
	makeOne := func(name, num string) Contact {
		c, e := s.CreateContact(ctx, ContactInput{DisplayName: name, Notes: name, Favorite: name == "Other", Phones: []ContactPhoneInput{{Label: "main", Number: num, Primary: true}}})
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	a, b := makeOne("Keep", "+12125550198"), makeOne("Other", "+12125550199")
	if _, e := db.Exec("INSERT INTO modemdeck_user_profile_contacts(user_id,contact_id) VALUES (?,?)", user, b.ID); e != nil {
		t.Fatal(e)
	}
	pair := []ContactRevision{{ID: a.ID, Revision: 1}, {ID: b.ID, Revision: 1}}
	if _, e := s.MergeContacts(alien, pair); !errors.Is(e, ErrContactNotFound) {
		t.Fatal(e)
	}
	pair[1].Revision = 2
	if _, e := s.MergeContacts(ctx, pair); !errors.Is(e, ErrContactRevisionConflict) {
		t.Fatal(e)
	}
	pair[1].Revision = 1
	if _, e := db.Exec("CREATE TRIGGER reject_delete BEFORE DELETE ON contacts BEGIN SELECT RAISE(ABORT,'blocked'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.MergeContacts(ctx, pair); e == nil {
		t.Fatal("partial merge accepted")
	}
	for _, item := range pair {
		c, e := s.Contact(ctx, item.ID)
		if e != nil || c.Revision != 1 || len(c.Phones) != 1 || !c.Phones[0].Primary {
			t.Fatal("merge not rolled back")
		}
	}
	if _, e := db.Exec("DROP TRIGGER reject_delete"); e != nil {
		t.Fatal(e)
	}
	merged, e := s.MergeContacts(ctx, pair)
	if e != nil || merged.ID != a.ID || merged.Revision != 2 || !merged.Favorite || merged.Notes != "Keep\nOther" || len(merged.Phones) != 2 || merged.Phones[1].Primary || merged.Phones[1].ID != b.Phones[0].ID {
		t.Fatal("merge", e)
	}
	var profile string
	if e = db.QueryRow("SELECT contact_id FROM modemdeck_user_profile_contacts WHERE user_id=?", user).Scan(&profile); e != nil || profile != a.ID {
		t.Fatal("profile lost", e)
	}
	if _, e = s.Contact(ctx, b.ID); !errors.Is(e, ErrContactNotFound) {
		t.Fatal("source retained", e)
	}
	same := makeOne("Another", "+1 212 555 0198")
	again, e := s.MergeContacts(ctx, []ContactRevision{{ID: a.ID, Revision: 2}, {ID: same.ID, Revision: 1}})
	if e != nil || len(again.Phones) != 2 || again.Phones[0].ID != a.Phones[0].ID {
		t.Fatal("duplicate number was not removed", e)
	}
}

func TestContactToolsRules(t *testing.T) {
	s, db := newContactTestStore(t)
	if _, e := db.Exec("INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES ('sample','sample','!','member'); INSERT INTO modemdeck_lines(line_id) VALUES ('line_demo')"); e != nil {
		t.Fatal(e)
	}
	p := auth.Principal{UserID: "sample", Role: auth.RoleMember, AllowedLineIDs: []string{"line_demo"}}
	ctx := auth.ContextWithPrincipal(t.Context(), p)
	if _, e := s.CreateContact(ctx, ContactInput{DisplayName: "Sample", PreferredLineID: "line_demo", Phones: []ContactPhoneInput{{Label: "main", Number: "+12125550198", Primary: true}}}); e != nil {
		t.Fatal(e)
	}
	rev := int64(0)
	q := DialRulesInput{Action: "replace", Revision: &rev, Prefixes: []DialPrefix{{Prefix: "+1", LineID: "line_demo"}}}
	for _, bad := range []DialPrefix{{Prefix: "+1", LineID: "line_demo"}, {Prefix: "*", LineID: "line_demo"}, {Prefix: "900", LineID: "Q"}} {
		test := q
		test.Prefixes = append(test.Prefixes, bad)
		if _, e := s.DialRules(ctx, test); !errors.Is(e, ErrContactValidation) {
			t.Fatal(e)
		}
	}
	data, e := s.DialRules(ctx, q)
	if e != nil || data.Revision != 1 || data.Contacts["+12125550198"] != "line_demo" {
		t.Fatal(e)
	}
	if _, e = s.DialRules(ctx, q); !errors.Is(e, ErrContactRevisionConflict) {
		t.Fatal(e)
	}
	p.AllowedLineIDs = nil
	read := DialRulesInput{Action: "read"}
	data, e = s.DialRules(auth.ContextWithPrincipal(t.Context(), p), read)
	if e != nil || len(data.Prefixes) != 1 || data.Prefixes[0].LineID != "" || data.Contacts["+12125550198"] != "" {
		t.Fatal("revocation", e)
	}
	p.UserID = "another"
	data, e = s.DialRules(auth.ContextWithPrincipal(t.Context(), p), read)
	if e != nil || len(data.Prefixes) != 0 || len(data.Contacts) != 0 {
		t.Fatal("account isolation", e)
	}
}
