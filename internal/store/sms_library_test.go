// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"bytes"
	"context"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"testing"
	"time"
)

func libraryFixture(t *testing.T) (*Store, context.Context, *secretbox.Box) {
	t.Helper()
	s := newHardwareTestStore(t)
	ctx := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "member-a", AllowedLineIDs: []string{"red"}})
	if _, err := s.database.ExecContext(ctx, `INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES('member-a','first','!','member'),('member-b','second','!','member')`); err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range []struct{ peer, line, text string }{
		{"101", "red", "【海岸银行】本次消费￥125.30，账户余额500元"},
		{"101", "red", "【海岸银行】登录验证码 246881，5分钟内有效。"},
		{"101", "red", "【海岸银行】登录验证码 929292，30秒内有效。"},
		{"101", "blue", "【海岸银行】登录验证码 512512，5分钟内有效。"},
		{"102", "red", "【展会】领取100元优惠券，限时领礼物，退订回T"},
		{"103", "red", "【展会】领取300元优惠券，限时领礼物，退订回T"},
		{"104", "red", "【物流】取件码3-4-123"},
	} {
		age := time.Second
		if i == 2 {
			age = time.Hour
		}
		if _, err := s.database.ExecContext(ctx, `INSERT INTO sms(line_id,peer,content,type,timestamp) VALUES(?,?,?,1,?)`, x.line, x.peer, x.text, databaseTime(time.Now().Add(-age))); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, box
}
func TestLibraryQueries(t *testing.T) {
	s, ctx, box := libraryFixture(t)
	run := func(q LibraryQuery) []LibraryRow {
		t.Helper()
		out, err := s.MessageLibrary(ctx, LibraryRequest{Action: "search", Query: q}, box)
		if err != nil {
			t.Fatal(err)
		}
		return out.Rows
	}
	if rows := run(LibraryQuery{View: "all", Line: "red", Keyword: "海岸 消费", Sender: "101", Topic: "bank", Min: "125.3", Max: "125.30", Since: databaseTime(time.Now().Add(-time.Minute))}); len(rows) != 1 || rows[0].ID != "1" {
		t.Fatal(rows)
	}
	if rows := run(LibraryQuery{View: "all", Min: "126", Max: "200", Topic: "bank"}); len(rows) != 0 {
		t.Fatal(rows)
	}
	if rows := run(LibraryQuery{View: "facts"}); len(rows) != 1 || rows[0].Details.Items[0].Kind != "pickup" {
		t.Fatal(rows)
	}
	if rows := run(LibraryQuery{View: "vault", Purpose: "login"}); len(rows) != 1 || rows[0].Content != "" || rows[0].Details.Code != "246881" {
		t.Fatal(rows)
	}
	if _, err := s.MessageLibrary(ctx, LibraryRequest{Action: "rules", Rules: &LibraryRules{Allow: []string{"102"}, Block: []string{"102"}, Keywords: []string{"登录", "展会"}}}, box); err != nil {
		t.Fatal(err)
	}
	if rows := run(LibraryQuery{View: "vault"}); len(rows) != 2 || rows[0].Details.Code != "" || rows[0].Content != "" {
		t.Fatal(rows)
	}
	if rows := run(LibraryQuery{View: "junk"}); len(rows) != 1 || rows[0].ID != "6" {
		t.Fatal(rows)
	}
	if rows := run(LibraryQuery{View: "all"}); len(rows) != 6 || rows[1].Cluster == "" || rows[1].Cluster != rows[2].Cluster {
		t.Fatal(rows)
	}
	if _, err := s.MessageLibrary(ctx, LibraryRequest{Action: "keep", IDs: []string{"6"}}, box); err != nil {
		t.Fatal(err)
	}
	if rows := run(LibraryQuery{View: "junk"}); len(rows) != 0 {
		t.Fatal(rows)
	}
	if _, err := s.MessageLibrary(ctx, LibraryRequest{Action: "auto", IDs: []string{"6"}}, box); err != nil {
		t.Fatal(err)
	}
	if rows := run(LibraryQuery{View: "junk"}); len(rows) != 1 {
		t.Fatal(rows)
	}
	for _, q := range []LibraryQuery{{View: "all", Line: "blue"}, {View: "all", Cursor: "010"}, {View: "all", Since: "?"}, {View: "all", Min: "1.001"}} {
		if _, err := s.MessageLibrary(ctx, LibraryRequest{Action: "search", Query: q}, box); !errors.Is(err, ErrLibraryInput) {
			t.Fatal(err)
		}
	}
	if _, err := s.database.ExecContext(ctx, `WITH RECURSIVE seq(i) AS(SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<501) INSERT INTO sms(line_id,peer,content,type) SELECT 'red','102','other',1 FROM seq`); err != nil {
		t.Fatal(err)
	}
	q := LibraryRequest{Action: "search", Query: LibraryQuery{View: "all", Keyword: "海岸"}}
	a, err := s.MessageLibrary(ctx, q, box)
	if err != nil || a.Next == "" || len(a.Rows) != 0 || a.Scanned != 500 {
		t.Fatal(a, err)
	}
	q.Query.Cursor = a.Next
	a, err = s.MessageLibrary(ctx, q, box)
	if err != nil || len(a.Rows) != 3 || a.Next != "" {
		t.Fatal(a, err)
	}
}
func TestArchiveCannotForgeIngestion(t *testing.T) {
	s, ctx, box := libraryFixture(t)
	load := LibraryRequest{Action: "search", Query: LibraryQuery{View: "archive"}}
	if _, err := s.MessageLibrary(ctx, LibraryRequest{Action: "archive", IDs: []string{"1", "4"}}, box); !errors.Is(err, ErrLibraryInput) {
		t.Fatal(err)
	}
	if a, err := s.MessageLibrary(ctx, load, box); err != nil || len(a.Rows) != 0 {
		t.Fatal("partial archive")
	}
	if a, err := s.MessageLibrary(ctx, LibraryRequest{Action: "archive", IDs: []string{"1", "2"}}, box); err != nil || a.Count != 2 {
		t.Fatal(a, err)
	}
	a, err := s.MessageLibrary(ctx, load, box)
	if err != nil || len(a.Rows) != 2 {
		t.Fatal(a, err)
	}
	r := a.Rows[0].LibraryRecord
	if r.Direction != "incoming" || r.Line != "red" || r.Peer != "101" {
		t.Fatal(r)
	}
	var payload []byte
	if err := s.database.QueryRowContext(ctx, `SELECT payload FROM sms_library_archive WHERE id=?`, a.Rows[0].ID).Scan(&payload); err != nil || bytes.Contains(payload, []byte("246881")) {
		t.Fatal(err)
	}
	if _, err := s.database.ExecContext(ctx, `DELETE FROM sms WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	fresh := r
	fresh.Content = "【示例】登录验证码1234"
	cmd := LibraryRequest{Action: "restore", Records: []LibraryRecord{r, fresh, fresh}}
	if a, err := s.MessageLibrary(ctx, cmd, box); err != nil || a.Count != 1 || a.Duplicates != 2 {
		t.Fatal(a, err)
	}
	if a, err := s.MessageLibrary(ctx, cmd, box); err != nil || a.Count != 0 || a.Duplicates != 3 {
		t.Fatal(a, err)
	}
	if a, err := s.MessageLibrary(ctx, LibraryRequest{Action: "search", Query: LibraryQuery{View: "vault"}}, box); err != nil || len(a.Rows) != 0 {
		t.Fatal("import appeared as an OTP")
	}
	for _, actor := range []auth.Principal{{UserID: "member-a", AllowedLineIDs: []string{"blue"}}, {UserID: "member-b", AllowedLineIDs: []string{"red"}}} {
		other := auth.ContextWithPrincipal(ctx, actor)
		if rows, err := s.MessageLibrary(other, load, box); err != nil || len(rows.Rows) != 0 {
			t.Fatal("cross-scope archive")
		}
		if _, err := s.MessageLibrary(other, LibraryRequest{Action: "purge", IDs: []string{a.Rows[0].ID}}, box); !errors.Is(err, ErrLibraryInput) {
			t.Fatal(err)
		}
	}
	if _, err := s.database.ExecContext(ctx, `UPDATE sms_library_archive SET payload=zeroblob(length(payload)) WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MessageLibrary(ctx, load, box); !errors.Is(err, ErrLibraryKey) {
		t.Fatal(err)
	}
}
