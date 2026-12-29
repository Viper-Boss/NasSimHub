// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestContactToolsMemberRoundtrip(t *testing.T) {
	_, _, alice, bob, first, foreign := advCrossUserHarness(t)
	const rules = "/api/v1/dial-rules"
	const contacts = "/api/v1/contacts"
	body := `{"action":"replace","revision":0,"prefixes":[{"prefix":"+1","line_id":"` + advLineAlpha + `"}]}`
	advRequireStatus(t, alice.send(http.MethodPost, rules, body), 200, "")
	advRequireStatus(t, alice.send(http.MethodPost, rules, body), 409, "")
	read := bob.send(http.MethodPost, rules, `{"action":"read"}`)
	advRequireStatus(t, read, 200, "")
	if strings.Contains(read.Body.String(), advLineAlpha) {
		t.Fatal("cross-account line rule")
	}
	merge := func(id string, status int) {
		t.Helper()
		pair := `{"action":"merge","contacts":[{"id":"` + first + `","revision":1},{"id":"` + id + `","revision":1}]}`
		advRequireStatus(t, alice.send(http.MethodPatch, contacts+"/batch", pair), status, "")
	}
	merge(foreign, 404)
	advRequireStatus(t, bob.get(contacts+"/"+foreign), 200, "")
	row := alice.send(http.MethodPost, contacts, `{"display_name":"second","phones":[{"label":"work","number":"+15555550123","primary":true}]}`)
	advRequireStatus(t, row, 201, "")
	var created contactResponse
	if err := json.Unmarshal(row.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	merge(created.Contact.ID, 200)
	advRequireStatus(t, alice.get(contacts+"/"+created.Contact.ID), 404, "")
	after := alice.get(contacts + "/" + first)
	advRequireStatus(t, after, 200, "")
	if !strings.Contains(after.Body.String(), "+15555550123") {
		t.Fatal("merge lost a number")
	}
}
