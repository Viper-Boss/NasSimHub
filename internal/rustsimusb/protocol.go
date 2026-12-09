package rustsimusb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"time"
)

const domain = "RustSimHub.UsbNas.v1\x00"
const maxReply = 4096

type port interface {
	io.ReadWriteCloser
	SetReadTimeout(time.Duration) error
	ResetInputBuffer() error
}

type boundedReader struct {
	port     port
	deadline time.Time
}

func (r *boundedReader) Read(buffer []byte) (int, error) {
	remaining := time.Until(r.deadline)
	if remaining <= 0 {
		return 0, ErrUnreachable
	}
	if err := r.port.SetReadTimeout(remaining); err != nil {
		return 0, err
	}
	n, err := r.port.Read(buffer)
	if n == 0 && err == nil {
		return 0, ErrUnreachable
	}
	return n, err
}

type deviceInfo struct {
	OK       bool   `json:"ok"`
	Protocol int    `json:"protocol"`
	Product  string `json:"product"`
	Role     string `json:"role"`
}

type details struct {
	OK      bool   `json:"ok"`
	Board   string `json:"board"`
	Sectors uint64 `json:"sectors"`
}

type deviceReply struct {
	Protocol   int     `json:"protocol"`
	DeviceKey  string  `json:"device_key"`
	Generation uint32  `json:"generation"`
	NASKey     *string `json:"nas_key"`
	Status     string  `json:"status"`
	Signature  string  `json:"signature"`
	Telemetry  string  `json:"telemetry"`
}

type frame struct {
	OK    bool         `json:"ok"`
	Error string       `json:"error"`
	Reply *deviceReply `json:"reply"`
}

type proof struct {
	DeviceKey  string `json:"device_key"`
	Generation uint32 `json:"generation"`
	NASKey     string `json:"nas_key"`
	Nonce      string `json:"nonce"`
	Signature  string `json:"signature"`
}

type request struct {
	Op    string `json:"op"`
	Proof *proof `json:"proof,omitempty"`
}

func validHex(value string, size int) bool {
	if len(value) != 2*size {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
			return false
		}
	}
	return true
}

func hexBytes(value string) []byte {
	data, _ := hex.DecodeString(value)
	return data
}

func transcript(operation byte, device []byte, generation uint32, nas, nonce []byte, status string) []byte {
	payload := append([]byte(domain), operation)
	payload = append(payload, device...)
	payload = binary.BigEndian.AppendUint32(payload, generation)
	payload = append(payload, nas...)
	payload = append(payload, nonce...)
	return append(payload, status...)
}

type link struct {
	port   port
	wire   *boundedReader
	reader *bufio.Reader
}

func openLink(open func(string) (port, error), path string) (*link, error) {
	p, err := open(path)
	if err != nil {
		return nil, err
	}
	if err := p.ResetInputBuffer(); err != nil {
		_ = p.Close()
		return nil, err
	}
	wire := &boundedReader{port: p}
	return &link{port: p, wire: wire, reader: bufio.NewReaderSize(wire, maxReply)}, nil
}

func (l *link) exchange(ctx context.Context, command string, output any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.wire.deadline = time.Now().Add(2 * time.Second)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(l.wire.deadline) {
		l.wire.deadline = deadline
	}
	bytesSent, err := l.port.Write([]byte(command + "\n"))
	if err != nil || bytesSent != len(command)+1 {
		return ErrUnreachable
	}
	line, err := l.reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return ErrProof
	}
	return ctx.Err()
}

func (l *link) info(ctx context.Context) (deviceReply, error) {
	var info deviceInfo
	if err := l.exchange(ctx, "RSHUSB1 IDENTIFY", &info); err != nil {
		return deviceReply{}, err
	}
	if !info.OK || info.Protocol != 1 || info.Product != "RustSimHub" {
		return deviceReply{}, ErrUnreachable
	}
	return l.request(ctx, request{Op: "info"})
}

func (l *link) request(ctx context.Context, input request) (deviceReply, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return deviceReply{}, err
	}
	var frame frame
	if err := l.exchange(ctx, "RSHUSB1 NAS "+string(data), &frame); err != nil {
		return deviceReply{}, err
	}
	if !frame.OK {
		switch frame.Error {
		case "binding_changed":
			return deviceReply{}, ErrChanged
		case "invalid_request":
			return deviceReply{}, ErrUnsupported
		case "proof_rejected":
			return deviceReply{}, ErrProof
		default:
			return deviceReply{}, ErrUnreachable
		}
	}
	if frame.Reply == nil || frame.Reply.Protocol != 1 || !validHex(frame.Reply.DeviceKey, ed25519.PublicKeySize) ||
		(frame.Reply.Generation == 0) != (frame.Reply.NASKey == nil) ||
		(frame.Reply.NASKey != nil && !validHex(*frame.Reply.NASKey, ed25519.PublicKeySize)) {
		return deviceReply{}, ErrProof
	}
	return *frame.Reply, nil
}

func (l *link) authenticate(ctx context.Context, info deviceReply, key ed25519.PrivateKey, bind bool) (deviceReply, error) {
	op, code := "verify", byte(2)
	if bind {
		op, code = "bind", 1
	}
	return l.authenticateOperation(ctx, info, key, op, code)
}

func (l *link) authenticateOperation(ctx context.Context, info deviceReply, key ed25519.PrivateKey, op string, code byte) (deviceReply, error) {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return deviceReply{}, err
	}
	bind := code == 1
	device := hexBytes(info.DeviceKey)
	nas := key.Public().(ed25519.PublicKey)
	nasKey := hex.EncodeToString(nas)
	message := transcript(code, device, info.Generation, nas, nonce[:], "")
	reply, err := l.request(ctx, request{Op: op, Proof: &proof{
		DeviceKey: info.DeviceKey, Generation: info.Generation, NASKey: nasKey,
		Nonce: hex.EncodeToString(nonce[:]), Signature: hex.EncodeToString(ed25519.Sign(key, message)),
	}})
	if err != nil {
		return deviceReply{}, err
	}
	expected := info.Generation
	if bind && (info.NASKey == nil || *info.NASKey != nasKey) {
		if expected == ^uint32(0) {
			return deviceReply{}, ErrChanged
		}
		expected++
	}
	payload := reply.Status
	if code == 3 {
		if reply.Telemetry == "" || len(reply.Telemetry) > 2048 {
			return deviceReply{}, ErrProof
		}
		payload += "\x00" + reply.Telemetry
	} else if reply.Telemetry != "" {
		return deviceReply{}, ErrProof
	}
	if reply.DeviceKey != info.DeviceKey || reply.Generation != expected ||
		reply.NASKey == nil || *reply.NASKey != nasKey || !validHex(reply.Signature, ed25519.SignatureSize) ||
		!ed25519.Verify(device, transcript(code+0x80, device, expected, nas, nonce[:], payload), hexBytes(reply.Signature)) {
		return deviceReply{}, ErrProof
	}
	if bind && reply.Status != "" || !bind && !validStatus(reply.Status) {
		return deviceReply{}, ErrProof
	}
	return reply, nil
}

func validStatus(status string) bool {
	switch status {
	case "ready", "absent", "locked", "observing", "unavailable":
		return true
	default:
		return false
	}
}

var (
	ErrBusy        = errors.New("USB binding is busy")
	ErrUnreachable = errors.New("RustSimHub USB device is unreachable")
	ErrUnsupported = errors.New("RustSimHub firmware does not support USB binding")
	ErrChanged     = errors.New("RustSimHub USB binding changed")
	ErrProof       = errors.New("RustSimHub USB identity could not be verified")
)
