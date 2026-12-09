package rustsimusb

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type simulatedStick struct {
	key            ed25519.PrivateKey
	owner          *string
	gen            uint32
	bindings       int
	dropAck        bool
	telemetry      string
	alterTelemetry bool
}

func TestSignedTelemetryIsLiveOnlyAndRejectsAlteration(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	stick := &simulatedStick{key: key, telemetry: `{"schema":1,"firmware_epoch":139,"system":{"temperature_c":0},"wifi":{"connected":true,"ipv4":"192.0.2.8"},"sms_storage":{}}`}
	plugged := true
	s := fakeService(t, stick, &plugged)
	scan, err := s.Scan(t.Context())
	if err != nil || len(scan.Devices) != 1 || scan.Devices[0].Telemetry != nil {
		t.Fatalf("unbound scan: %+v, %v", scan, err)
	}
	if _, err := s.Bind(t.Context(), Selection{DeviceKey: scan.Devices[0].DeviceKey}); err != nil {
		t.Fatal(err)
	}
	scan, err = s.Scan(t.Context())
	if err != nil || len(scan.Devices) != 1 || scan.Devices[0].State != "bound" || scan.Devices[0].Telemetry == nil ||
		*scan.Devices[0].Telemetry.System.Temperature != 0 || scan.Devices[0].Telemetry.System.MemoryTotal != nil {
		t.Fatalf("signed reading: %+v, %v", scan, err)
	}
	stick.alterTelemetry = true
	scan, err = s.Scan(t.Context())
	if err != nil || scan.Devices[0].State != "unverified" || scan.Devices[0].Telemetry != nil {
		t.Fatalf("altered reading: %+v, %v", scan, err)
	}
	plugged = false
	scan, err = s.Scan(t.Context())
	if err != nil || scan.Devices[0].State != "offline" || scan.Devices[0].Telemetry != nil {
		t.Fatalf("offline reading: %+v, %v", scan, err)
	}
}

type simulatedPort struct {
	stick *simulatedStick
	bytes.Buffer
}

func (*simulatedPort) Close() error                       { return nil }
func (*simulatedPort) ResetInputBuffer() error            { return nil }
func (*simulatedPort) SetReadTimeout(time.Duration) error { return nil }

func (l *simulatedPort) Write(data []byte) (int, error) {
	var response any
	line := strings.TrimSpace(string(data))
	switch line {
	case "RSHUSB1 IDENTIFY":
		response = deviceInfo{OK: true, Protocol: 1, Product: "RustSimHub", Role: "local-administrator"}
	case "RSHUSB1 DEVICE_INFO":
		response = details{OK: true, Board: "UFI003", Sectors: 7800000}
	default:
		body, ok := strings.CutPrefix(line, "RSHUSB1 NAS ")
		if !ok {
			return 0, io.ErrUnexpectedEOF
		}
		response = l.stick.request(body)
		if l.stick.dropAck && strings.Contains(body, `"op":"bind"`) {
			l.stick.dropAck = false
			return len(data), nil
		}
	}
	return len(data), json.NewEncoder(&l.Buffer).Encode(response)
}

func (s *simulatedStick) request(body string) frame {
	var input request
	if json.Unmarshal([]byte(body), &input) != nil {
		return frame{Error: "invalid_request"}
	}
	device := s.key.Public().(ed25519.PublicKey)
	reply := deviceReply{Protocol: 1, DeviceKey: hex.EncodeToString(device), Generation: s.gen, NASKey: s.owner}
	if input.Op == "info" {
		return frame{OK: true, Reply: &reply}
	}
	if input.Proof == nil || input.Proof.DeviceKey != reply.DeviceKey || input.Proof.Generation != s.gen {
		return frame{Error: "binding_changed"}
	}
	p := input.Proof
	nas, nonce := hexBytes(p.NASKey), hexBytes(p.Nonce)
	code := byte(2)
	if input.Op == "bind" {
		code = 1
	}
	if input.Op == "telemetry" {
		if s.telemetry == "" {
			return frame{Error: "invalid_request"}
		}
		code = 3
	}
	if !ed25519.Verify(nas, transcript(code, device, s.gen, nas, nonce, ""), hexBytes(p.Signature)) {
		return frame{Error: "proof_rejected"}
	}
	if code == 1 {
		s.gen++
		s.bindings++
		s.owner = &p.NASKey
	} else if s.owner == nil || *s.owner != p.NASKey {
		return frame{Error: "proof_rejected"}
	} else {
		reply.Status = "absent"
	}
	reply.Generation, reply.NASKey = s.gen, s.owner
	payload := reply.Status
	if code == 3 {
		reply.Telemetry = s.telemetry
		payload += "\x00" + reply.Telemetry
	}
	reply.Signature = hex.EncodeToString(ed25519.Sign(s.key, transcript(code+0x80, device, s.gen, nas, nonce, payload)))
	if code == 3 && s.alterTelemetry {
		reply.Telemetry += " "
	}
	return frame{OK: true, Reply: &reply}
}

func fakeService(t *testing.T, stick *simulatedStick, plugged *bool) *Service {
	t.Helper()
	s := New(t.TempDir())
	s.list = func() ([]string, error) {
		if *plugged {
			return []string{"port"}, nil
		}
		return nil, nil
	}
	s.open = func(string) (port, error) { return &simulatedPort{stick: stick}, nil }
	return s
}

func TestPhysicalBindingSurvivesLossAndChangeOfNAS(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	stick := &simulatedStick{key: key, dropAck: true}
	plugged := true
	first, second := fakeService(t, stick, &plugged), fakeService(t, stick, &plugged)
	ctx := t.Context()
	scan, err := first.Scan(ctx)
	if err != nil || len(scan.Devices) != 1 || scan.Devices[0].State != "available" {
		t.Fatalf("scan %+v %v", scan, err)
	}
	id := scan.Devices[0].DeviceKey
	if _, err := first.Bind(ctx, Selection{DeviceKey: id}); err == nil || stick.bindings != 1 {
		t.Fatalf("lost receipt result %v after %d changes", err, stick.bindings)
	}
	scan, err = first.Scan(ctx)
	if err != nil || scan.Devices[0].State != "bound" || scan.Devices[0].LineStatus != "absent" || stick.bindings != 1 {
		t.Fatalf("read after lost receipt %+v %v", scan, err)
	}
	if _, err := second.Bind(ctx, Selection{DeviceKey: id, Generation: 1}); !errors.Is(err, ErrChanged) {
		t.Fatalf("implicit replacement %v", err)
	}
	bound, err := second.Bind(ctx, Selection{DeviceKey: id, Generation: 1, Replace: true})
	if err != nil || bound.State != "bound" || bound.Generation != 2 {
		t.Fatalf("replacement %+v %v", bound, err)
	}
	if _, err := first.Bind(ctx, Selection{DeviceKey: id, Generation: 1, Replace: true}); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale replacement %v", err)
	}
	scan, err = first.Scan(ctx)
	if err != nil || scan.Devices[0].State != "owned_elsewhere" {
		t.Fatalf("old NAS still active %+v %v", scan, err)
	}
	plugged = false
	reopened := New(filepath.Dir(filepath.Dir(second.path)))
	reopened.list, reopened.open = second.list, second.open
	scan, err = reopened.Scan(ctx)
	if err != nil || scan.Devices[0].State != "offline" || scan.Devices[0].LineStatus != "" {
		t.Fatalf("disconnected %+v %v", scan, err)
	}
}
