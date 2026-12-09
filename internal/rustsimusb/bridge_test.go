package rustsimusb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recordingController struct{ binds int }

func (*recordingController) Scan(context.Context) (Scan, error) {
	return Scan{Devices: []Device{{State: "available"}}}, nil
}

func (r *recordingController) Bind(context.Context, Selection) (Device, error) {
	r.binds++
	return Device{}, ErrChanged
}

func TestBridgeOnlyExposesTheTwoTypedOperations(t *testing.T) {
	controller := &recordingController{}
	handler := bridgeHandler(controller)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/scan", "", 200},
		{http.MethodGet, "/bind", "", 405},
		{http.MethodPost, "/bind", `{"device_key":"x","port":"ttyACM1"}`, 400},
		{http.MethodPost, "/bind", `{"device_key":"x"}{}`, 400},
		{http.MethodPost, "/other", `{}`, 404},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if response.Code != tc.status {
			t.Fatalf("%s %s: %d", tc.method, tc.path, response.Code)
		}
	}
	if controller.binds != 0 {
		t.Fatal("invalid requests reached the physical binder")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/bind", strings.NewReader(`{"device_key":"x","generation":1}`)))
	if controller.binds != 1 || !strings.Contains(response.Body.String(), `"error":"changed"`) {
		t.Fatal("bridge did not preserve the binding conflict")
	}
}
