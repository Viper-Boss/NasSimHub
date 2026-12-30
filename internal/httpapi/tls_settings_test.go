package httpapi

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/tlsmanager"
)

type fakeTLSSettings struct {
	status            TLSSettingsStatus
	certificatePEM    []byte
	privateKeyPEM     []byte
	installError      error
	automaticError    error
	automaticSelected bool
	automaticCAPEM    []byte
	automaticCAError  error
}

func (settings *fakeTLSSettings) Status() TLSSettingsStatus {
	return settings.status
}

func (settings *fakeTLSSettings) InstallUser(
	certificatePEM, privateKeyPEM []byte,
) (TLSSettingsStatus, error) {
	settings.certificatePEM = append([]byte(nil), certificatePEM...)
	settings.privateKeyPEM = append([]byte(nil), privateKeyPEM...)
	return settings.status, settings.installError
}

func (settings *fakeTLSSettings) UseAutomatic() (TLSSettingsStatus, error) {
	settings.automaticSelected = true
	return settings.status, settings.automaticError
}

func (settings *fakeTLSSettings) AutomaticCAPEM() ([]byte, error) {
	return append([]byte(nil), settings.automaticCAPEM...), settings.automaticCAError
}

func TestTLSSettingsReturnsCertificateMetadata(t *testing.T) {
	t.Parallel()

	settings := &fakeTLSSettings{status: testTLSStatus()}
	api := newTLSSettingsAPI(t, settings)
	response := httptest.NewRecorder()
	api.ServeHTTP(
		response,
		httptest.NewRequest(http.MethodGet, "/api/v1/settings/tls", nil),
	)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}
	var envelope tlsSettingsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !reflect.DeepEqual(envelope.TLS, settings.status) {
		t.Fatalf("status = %+v; want %+v", envelope.TLS, settings.status)
	}
	if strings.Contains(response.Body.String(), "PRIVATE KEY") {
		t.Fatal("response exposed private key material")
	}
}

func TestTLSSettingsInstallsUserCertificate(t *testing.T) {
	t.Parallel()

	settings := &fakeTLSSettings{status: testTLSStatus()}
	api := newTLSSettingsAPI(t, settings)
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("synthetic test input")})
	payload, err := json.Marshal(map[string]string{
		"operation":       "install_user",
		"certificate_pem": "-----BEGIN CERTIFICATE-----\ncertificate\n-----END CERTIFICATE-----",
		"private_key_pem": string(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.NewReader(payload)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/settings/tls", body)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	api.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}
	if !bytes.Contains(settings.certificatePEM, []byte("certificate")) ||
		!bytes.Equal(bytes.TrimSpace(settings.privateKeyPEM), bytes.TrimSpace(key)) {
		t.Fatal("certificate or key did not reach the installer intact")
	}
	if strings.Contains(response.Body.String(), "PRIVATE KEY") ||
		strings.Contains(response.Body.String(), strings.Split(string(key), "\n")[1]) {
		t.Fatal("response exposed private key material")
	}
}

func TestTLSSettingsSelectsAutomaticCertificate(t *testing.T) {
	t.Parallel()

	settings := &fakeTLSSettings{status: testTLSStatus()}
	api := newTLSSettingsAPI(t, settings)
	request := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/settings/tls",
		bytes.NewBufferString(`{"operation":"use_automatic"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	api.ServeHTTP(response, request)

	if response.Code != http.StatusOK || !settings.automaticSelected {
		t.Fatalf(
			"status = %d, selected = %t; body = %s",
			response.Code,
			settings.automaticSelected,
			response.Body.String(),
		)
	}
}

func TestTLSSettingsRejectsInvalidInputWithoutEchoingIt(t *testing.T) {
	t.Parallel()

	settings := &fakeTLSSettings{
		status:       testTLSStatus(),
		installError: fmtError(ErrTLSSettingsInvalidInput),
	}
	api := newTLSSettingsAPI(t, settings)
	request := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/settings/tls",
		bytes.NewBufferString(`{
			"operation":"install_user",
			"certificate_pem":"invalid certificate",
			"private_key_pem":"private secret"
		}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	api.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"code":"invalid_tls_certificate"`) ||
		strings.Contains(response.Body.String(), "private secret") {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestTLSSettingsValidatesOperationAndFields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		body  string
		field string
	}{
		{name: "unknown operation", body: `{"operation":"rotate"}`, field: "operation"},
		{
			name:  "missing certificate",
			body:  `{"operation":"install_user","private_key_pem":"key"}`,
			field: "certificate_pem",
		},
		{
			name:  "missing key",
			body:  `{"operation":"install_user","certificate_pem":"certificate"}`,
			field: "private_key_pem",
		},
		{
			name: "automatic with certificate",
			body: `{"operation":"use_automatic","certificate_pem":"certificate"}`,
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			api := newTLSSettingsAPI(t, &fakeTLSSettings{status: testTLSStatus()})
			request := httptest.NewRequest(
				http.MethodPut,
				"/api/v1/settings/tls",
				bytes.NewBufferString(test.body),
			)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			api.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
			}
			if test.field != "" &&
				!strings.Contains(response.Body.String(), `"field":"`+test.field+`"`) {
				t.Fatalf("body = %s", response.Body.String())
			}
		})
	}
}

func TestTLSSettingsUnavailableAndMethodBoundary(t *testing.T) {
	t.Parallel()

	api := newTLSSettingsAPI(t, nil)
	unavailable := httptest.NewRecorder()
	api.ServeHTTP(
		unavailable,
		httptest.NewRequest(http.MethodGet, "/api/v1/settings/tls", nil),
	)
	if unavailable.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d", unavailable.Code)
	}

	api = newTLSSettingsAPI(t, &fakeTLSSettings{status: testTLSStatus()})
	method := httptest.NewRecorder()
	api.ServeHTTP(
		method,
		httptest.NewRequest(http.MethodDelete, "/api/v1/settings/tls", nil),
	)
	if method.Code != http.StatusMethodNotAllowed ||
		method.Header().Get("Allow") != "GET, PUT" {
		t.Fatalf(
			"method status = %d, Allow = %q",
			method.Code,
			method.Header().Get("Allow"),
		)
	}
}

func TestTLSSettingsDownloadsAutomaticCertificateAuthority(t *testing.T) {
	t.Parallel()

	manager, err := tlsmanager.Open(tlsmanager.Config{Directory: t.TempDir(), Hosts: []string{"localhost"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := manager.AutomaticCAPEM()
	if err != nil {
		t.Fatal(err)
	}
	certificate := string(raw)
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("non-key sentinel")})
	for _, mixed := range []string{"PRIVATE" + certificate, certificate + string(key), certificate + certificate, strings.Replace(certificate, "-----\n", "-----\nSecret: PRIVATE\n\n", 1)} {
		a := newTLSSettingsAPI(t, &fakeTLSSettings{status: testTLSStatus(), automaticCAPEM: []byte(mixed)})
		rr := httptest.NewRecorder()
		a.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/settings/tls/ca", nil))
		if rr.Code != 503 || strings.Contains(rr.Body.String(), "PRIVATE") || rr.Header().Get("Content-Disposition") != "" {
			t.Fatal("mixed CA was not rejected", rr.Code)
		}
	}
	settings := &fakeTLSSettings{
		status:         testTLSStatus(),
		automaticCAPEM: []byte(certificate),
	}
	api := newTLSSettingsAPI(t, settings)
	response := httptest.NewRecorder()
	api.ServeHTTP(
		response,
		httptest.NewRequest(http.MethodGet, "/api/v1/settings/tls/ca", nil),
	)

	if response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "application/x-pem-file" ||
		response.Header().Get("Content-Disposition") !=
			`attachment; filename="modemdeck-local-ca.pem"` ||
		response.Body.String() != certificate {
		t.Fatalf(
			"status = %d, headers = %v, body = %q",
			response.Code,
			response.Header(),
			response.Body.String(),
		)
	}
}

func newTLSSettingsAPI(t *testing.T, settings TLSSettingsService) *API {
	t.Helper()
	api, err := New(&fakeRepository{}, Options{
		TLSSettings:               settings,
		disableAuthentication:     true,
		disableLicenseEnforcement: true,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return api
}

func testTLSStatus() TLSSettingsStatus {
	return TLSSettingsStatus{
		Mode:                "user",
		Subject:             "CN=modemdeck.example",
		Issuer:              "CN=Example CA",
		DNSNames:            []string{"modemdeck.example"},
		IPAddresses:         []string{"192.0.2.10"},
		NotBefore:           "2026-07-24T00:00:00Z",
		NotAfter:            "2027-07-24T00:00:00Z",
		FingerprintSHA256:   "AA:BB:CC",
		Expired:             false,
		RenewsAutomatically: false,
	}
}

func fmtError(target error) error {
	return errors.Join(errors.New("invalid certificate"), target)
}
