package nassimhubnode

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"math/big"
	"testing"
	"time"
)

func TestRenewalLeafChecksBeforeStorage(t *testing.T) {
	key, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	const name = "test.node.nassimhub.local"
	issue := func(usage x509.ExtKeyUsage) *x509.Certificate {
		t.Helper()
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(1),
			DNSNames:     []string{name},
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(time.Hour),
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key, priv)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	leaf := issue(x509.ExtKeyUsageServerAuth)
	chain := []*x509.Certificate{leaf}
	if err := verifyRenewalLeaf(chain, name, now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label string
		chain []*x509.Certificate
		host  string
		at    time.Time
	}{
		{"empty", nil, name, now},
		{"extra certificate", []*x509.Certificate{leaf, leaf}, name, now},
		{"wrong host", chain, "other.node.nassimhub.local", now},
		{"expired", chain, name, now.Add(2 * time.Hour)},
		{"premature", chain, name, now.Add(-2 * time.Hour)},
		{"client only", []*x509.Certificate{issue(x509.ExtKeyUsageClientAuth)}, name, now},
	} {
		if verifyRenewalLeaf(tc.chain, tc.host, tc.at) == nil {
			t.Errorf("accepted %s", tc.label)
		}
	}
}
