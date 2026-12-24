package rustsimlan

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpgradeRequiresPinnedDeviceAndSignedFileFormat(t *testing.T) {
	for _, p := range [][]byte{nil, []byte("RSHAPP01"), make([]byte, 100), append([]byte("RSHAPP01"), make([]byte, 100)...)} {
		if _, e := new(UploadSession).Send(context.Background(), UploadBinding{Caller: "caller", Line: 1, Installed: 1}, Target{}, "", "", nil, p, "", nil); e != ErrInvalid {
			t.Fatal(e)
		}
	}
	a, _ := OwnerKey(make([]byte, 32), " Admin ", "demoPassword!")
	b, _ := OwnerKey(make([]byte, 32), "admin", "demoPassword!")
	if len(a) != 64 || !bytes.Equal(a, b) {
		t.Fatal("login normalization")
	}
}

func TestPinnedUpdateAuthority(t *testing.T) {
	c := client{authority: "10.0.0.1:8443", target: Target{Origin: "https://10.0.0.1:8443"}}
	c.updateAuthority([]string{"rustsimhub-x.local:80", "rustsimhub-x.local.other", "rustsimhub-x.local/path"})
	if c.authority != "10.0.0.1:8443" {
		t.Fatal("invalid host accepted")
	}
	c.updateAuthority([]string{"rustsimhub-0123.local"})
	if c.authority != "rustsimhub-0123.local:8443" || c.target.Origin != "https://10.0.0.1:8443" {
		t.Fatal("changed dial address")
	}
}

func TestTransferUncertainAfterSubmission(t *testing.T) {
	for _, tc := range []struct {
		status int
		submit bool
		want   UpdateError
	}{
		{http.StatusTooManyRequests, true, "busy"},
		{http.StatusServiceUnavailable, false, "busy"},
		{http.StatusServiceUnavailable, true, "transfer"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Header.Get("X-RustSimHub-Update-Request") != "") != tc.submit {
				t.Error("incorrect request binding")
			}
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(tc.status)
		}))
		tr := &http.Transport{}
		c := client{target: Target{Origin: srv.URL}, transport: tr}
		var manifest string
		if tc.submit {
			manifest = strings.Repeat("a", 64)
		}
		_, err := c.transfer(t.Context(), "test", []byte("body"), manifest)
		tr.CloseIdleConnections()
		srv.Close()
		if err != tc.want {
			t.Errorf("status=%d submitted=%v wanted=%s got=%v", tc.status, tc.submit, tc.want, err)
		}
	}
}
