// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

type stickRoundTrip func(*http.Request) (*http.Response, error)

func (f stickRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestStickCatalogOnlyApprovedStableAssets(t *testing.T) {
	data := append([]byte("RSHAPP01"), make([]byte, 90)...)
	good := stickAsset{ID: 123, Name: "stick-arm64.rshapp", Size: int64(len(data)), State: "uploaded", Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	stable := stickRelease{Tag: "v1.0.1", Assets: []stickAsset{good}}
	preview, draft, beta := stable, stable, stable
	preview.Preview = true
	draft.Draft = true
	beta.Tag = "app-200-preview"
	for _, bad := range []stickAsset{
		{124, "bad.exe", good.Size, "uploaded", good.Digest},
		{125, "../bad.rshapp", good.Size, "uploaded", good.Digest},
		{126, good.Name, 100 << 20, "uploaded", good.Digest},
		{127, good.Name, good.Size, "uploaded", ""},
		{128, good.Name, good.Size, "new", good.Digest},
	} {
		stable.Assets = append(stable.Assets, bad)
	}
	raw, e := json.Marshal([]stickRelease{preview, draft, beta, stable})
	if e != nil {
		t.Fatal(e)
	}
	binary := data
	pulls := 0
	client := &http.Client{CheckRedirect: stickRedirect, Transport: stickRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-ModemDeck-CSRF") != "" {
			t.Fatal("credential leak")
		}
		body := raw
		switch r.URL.String() {
		case stickReleaseAPI + "?per_page=30":
		case stickReleaseAPI + "/assets/123":
			pulls++
			body = binary
		default:
			t.Fatal("unapproved request")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), ContentLength: -1}, nil
	})}
	list, _, e := stickCatalog(t.Context(), client, "")
	if e != nil || len(list) != 1 || pulls != 0 {
		t.Fatal("catalog filtering", e)
	}
	ctx := context.Background()
	if _, _, e = stickCatalog(ctx, client, "https://example.invalid/"); e == nil || pulls != 0 {
		t.Fatal("unknown key")
	}
	if _, pkg, e := stickCatalog(ctx, client, list[0].Key); e != nil || !bytes.Equal(pkg, data) {
		t.Fatal("valid application", e)
	}
	for _, binary = range [][]byte{data[:7], append(bytes.Clone(data), 1), append(bytes.Clone(data[:len(data)-1]), 1), make([]byte, len(data))} {
		if _, _, e = stickCatalog(ctx, client, list[0].Key); e == nil {
			t.Fatal("invalid download")
		}
	}
}

func TestStickReleaseRedirectBoundary(t *testing.T) {
	req := func(url string) *http.Request {
		r, e := http.NewRequest("GET", url, nil)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	source := req(stickReleaseAPI + "/assets/123")
	cdn := req("https://release-assets.githubusercontent.com/asset")
	if stickRedirect(cdn, []*http.Request{source}) == nil {
		t.Fatal("catalog redirect")
	}
	source.Header.Set("Accept", "application/octet-stream")
	if stickRedirect(cdn, []*http.Request{source}) != nil || stickRedirect(cdn, []*http.Request{source, cdn}) == nil {
		t.Fatal("hop count")
	}
	for _, url := range []string{"https://release-assets.githubusercontent.com.example.invalid/x", "https://objects.githubusercontent.com:8443/x", "http://objects.githubusercontent.com/x", "https://user@objects.githubusercontent.com/x", "https://localhost/"} {
		if stickRedirect(req(url), []*http.Request{source}) == nil {
			t.Fatal("unexpected redirect")
		}
	}
}
