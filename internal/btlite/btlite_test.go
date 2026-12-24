// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeDHT is one ordinary node holding peers and mutable items for the tests.
type fakeDHT struct {
	conn  net.PacketConn
	mu    sync.Mutex
	peers map[string][]any
	items map[string]dict
	puts  int
}

func newFakeDHT(t *testing.T) *fakeDHT {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDHT{conn: conn, peers: map[string][]any{}, items: map[string]dict{}}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			value, err := Decode(buffer[:n])
			if err != nil {
				continue
			}
			method, _ := field[string](value, "q")
			args, _ := field[dict](value, "a")
			body := dict{"id": bytes.Repeat([]byte{7}, 20), "token": "secret"}
			f.mu.Lock()
			switch method {
			case "get_peers":
				hash := args["info_hash"].(string)
				if len(f.peers[hash]) > 0 {
					body["values"] = f.peers[hash]
				}
			case "announce_peer":
				if args["token"] == "secret" {
					address := from.(*net.UDPAddr).AddrPort().Addr().As4()
					entry := binary.BigEndian.AppendUint16(address[:], uint16(args["port"].(int64)))
					hash := args["info_hash"].(string)
					f.peers[hash] = append(f.peers[hash], string(entry))
				}
			case "get":
				for k, v := range f.items[args["target"].(string)] {
					body[k] = v
				}
			case "put":
				f.puts++
				target := sha1.Sum([]byte(args["k"].(string) + args["salt"].(string)))
				f.items[string(target[:])] = dict{"k": args["k"], "seq": args["seq"], "sig": args["sig"], "v": args["v"]}
			}
			f.mu.Unlock()
			_, _ = conn.WriteTo(Encode(dict{"t": value.(dict)["t"], "y": "r", "r": body}), from)
		}
	}()
	return f
}

func (f *fakeDHT) stored() int { f.mu.Lock(); defer f.mu.Unlock(); return f.puts }

func testClient(t *testing.T, f *fakeDHT) *Client {
	t.Helper()
	c, err := New(Options{Local: true, Bootstrap: []string{f.conn.LocalAddr().String()}, UploadBytes: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func sample(t *testing.T, size int) ([]byte, *Info) {
	t.Helper()
	data := make([]byte, size)
	_, _ = rand.Read(data)
	info, err := Build("package.bin", int64(size), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return data, info
}

func target(t *testing.T) *os.File {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "part"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func TestDownloadFoundThroughDHTAndPassedOn(t *testing.T) {
	f := newFakeDHT(t)
	data, info := sample(t, 5*PieceLength+12345)
	seed := testClient(t, f)
	seed.Seed(info, bytes.NewReader(data))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for ready := false; !ready; time.Sleep(10 * time.Millisecond) {
		hash := info.Hash()
		f.mu.Lock()
		ready = len(f.peers[string(hash[:])]) > 0
		f.mu.Unlock()
	}
	first, last := testClient(t, f), int64(0)
	file := target(t)
	if err := first.Download(ctx, info.Hash(), info.Length, file, nil, func(done, total int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file.Name())
	if !bytes.Equal(got, data) || last != info.Length {
		t.Fatalf("download differs, progress %d", last)
	}
	// The original source leaves. The first downloader keeps the package alive.
	seed.Close()
	first.Seed(info, file)
	second := target(t)
	hint := netip.MustParseAddrPort("127.0.0.1:" + itoa(first.Port()))
	if err := testClient(t, f).Download(ctx, info.Hash(), info.Length, second, []netip.AddrPort{hint}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ = os.ReadFile(second.Name()); !bytes.Equal(got, data) {
		t.Fatal("second download differs")
	}
	if _, uploaded := first.Stats(); uploaded < info.Length {
		t.Fatal("nothing was shared")
	}
}

func itoa(n int) string { return string(Encode(n)[1 : len(Encode(n))-1]) }

func TestCorruptPeerIsDroppedAndHonestPeerFinishes(t *testing.T) {
	f := newFakeDHT(t)
	data, info := sample(t, 3*PieceLength)
	bad := append([]byte(nil), data...)
	for i := 0; i < len(bad); i += 1000 {
		bad[i] ^= 1
	}
	liar, honest := testClient(t, f), testClient(t, f)
	liar.Seed(info, bytes.NewReader(bad))
	honest.Seed(info, bytes.NewReader(data))
	hints := []netip.AddrPort{}
	for _, c := range []*Client{liar, honest} {
		hints = append(hints, netip.MustParseAddrPort("127.0.0.1:"+itoa(c.Port())))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	file := target(t)
	if err := testClient(t, f).Download(ctx, info.Hash(), info.Length, file, hints, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file.Name()); !bytes.Equal(got, data) {
		t.Fatal("corrupt data was accepted")
	}
}

func TestDownloadRejectsAnotherLength(t *testing.T) {
	f := newFakeDHT(t)
	data, info := sample(t, PieceLength)
	seed := testClient(t, f)
	seed.Seed(info, bytes.NewReader(data))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	hint := netip.MustParseAddrPort("127.0.0.1:" + itoa(seed.Port()))
	if err := testClient(t, f).Download(ctx, info.Hash(), info.Length+1, target(t), []netip.AddrPort{hint}, nil); err != errTorrent {
		t.Fatalf("got %v", err)
	}
}

func signedItem(t *testing.T, seed byte, salt string, seq int64, value any) *Item {
	t.Helper()
	private := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, 32))
	item := &Item{Key: [32]byte(private.Public().(ed25519.PublicKey)), Salt: salt, Seq: seq, Value: Encode(value)}
	item.Sig = [64]byte(ed25519.Sign(private, item.signed()))
	return item
}

func TestSignedFeedIsKeptAliveAndForgeriesAreIgnored(t *testing.T) {
	f := newFakeDHT(t)
	c := testClient(t, f)
	item := signedItem(t, 1, "product/stable", 5, dict{"t": "v1"})
	if got, err := c.Feed(t.Context(), item.Key, item.Salt, item); err != nil || got.Seq != 5 || f.stored() != 1 {
		t.Fatal(got, err)
	}
	got, err := testClient(t, f).Feed(t.Context(), item.Key, item.Salt, nil)
	if err != nil || got == nil || !bytes.Equal(got.Value, item.Value) || f.stored() != 2 {
		t.Fatal(got, err)
	}
	newer := *item
	newer.Seq = 9 // the signature covers the sequence number
	hash := itemTarget(item.Key, item.Salt)
	f.mu.Lock()
	f.items[string(hash[:])]["seq"] = newer.Seq
	f.mu.Unlock()
	if got, err = testClient(t, f).Feed(t.Context(), item.Key, item.Salt, nil); err != nil || got != nil {
		t.Fatal("forged item accepted", got, err)
	}
	if got, _ = testClient(t, f).Feed(t.Context(), item.Key, item.Salt, item); got.Seq != 5 {
		t.Fatal("forged item replaced the held one")
	}
}

func TestItemMatchesPublishedVector(t *testing.T) {
	// BEP 44, test 2 (mutable with salt).
	key := [32]byte(fromHex("77ff84905a91936367c01360803104f92432fcd904a43511876df5cdf3e7e548"))
	item := &Item{Key: key, Salt: "foobar", Seq: 1, Value: []byte("12:Hello World!"), Sig: [64]byte(fromHex(
		"6834284b6b24c3204eb2fea824d82f88883a3d95e8b4a21b8c0ded553d17d17ddf9a8a7104b1258f30bed3787e6cb896fca78c58f8e03b5f18f14951a87d9a08"))}
	if !item.Verify() {
		t.Fatal("published signature rejected")
	}
	if hash := itemTarget(key, "foobar"); !bytes.Equal(hash[:], fromHex("411eba73b6f087ca51a3795d9c8c938d365e32c1")) {
		t.Fatalf("%x", hash)
	}
}

func fromHex(text string) []byte {
	out := make([]byte, len(text)/2)
	for i := range out {
		for _, c := range []byte(text[2*i : 2*i+2]) {
			out[i] = out[i]<<4 | (c&15 + c>>6*9)
		}
	}
	return out
}

func TestMalformedInput(t *testing.T) {
	for _, bad := range []string{"", "i1", "i01e", "i-0e", "5:abc", "-1:", "l", "d1:a", "di1ei2ee", "d1:ai1e1:ai2ee", "i1ei2e", "99999999999999999999:a"} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := Decode(bytes.Repeat([]byte("l"), 100000)); err == nil {
		t.Fatal("unbounded nesting")
	}
	_, info := sample(t, PieceLength+1)
	if _, err := parseInfo(info.Raw, info.Hash()); err != nil {
		t.Fatal(err)
	}
	for _, change := range []dict{{"name": "../x"}, {"piece length": int64(1)}, {"length": int64(9)}, {"private": int64(1)}} {
		value, _ := Decode(info.Raw)
		for k, v := range change {
			value.(dict)[k] = v
		}
		raw := Encode(value)
		if _, err := parseInfo(raw, sha1.Sum(raw)); err == nil {
			t.Fatal("accepted", change)
		}
	}
	for _, address := range []string{"10.0.0.1:6881", "127.0.0.1:6881", "169.254.1.1:6881", "100.64.0.1:6881", "198.18.0.1:6881", "224.0.0.1:6881", "0.1.2.3:6881", "8.8.8.8:0", "8.8.8.8:53", "[2001:db8::1]:6881"} {
		if usable(netip.MustParseAddrPort(address), false) {
			t.Fatal(address)
		}
	}
	if !usable(netip.MustParseAddrPort("8.8.8.8:6881"), false) {
		t.Fatal("public peer refused")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte("d1:ali1e2:abee"))
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := Decode(data)
		if err != nil {
			return
		}
		again, err := Decode(Encode(value))
		if err != nil || !bytes.Equal(Encode(again), Encode(value)) {
			t.Fatal("not stable")
		}
	})
}

func TestMetadataPieceNumberCannotWrapAroundItsLimit(t *testing.T) {
	s := &session{torrent: &torrent{}, infoSize: 2 * blockSize}
	for _, part := range []int64{-1, maxInfo / blockSize, 1 << 50, 1<<50 + 1, 1<<63 - 1} {
		body := append(Encode(dict{"msg_type": int64(1), "piece": part}), "data"...)
		if _, err := s.extended(metadataID, body); err == nil || len(s.infoPart) != 0 {
			t.Fatalf("piece %d was accepted", part)
		}
	}
}
