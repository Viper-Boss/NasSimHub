// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G505 -- BitTorrent v1 piece hashes
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const (
	protocolName = "\x13BitTorrent protocol"
	pipeline     = 16
	peerIdle     = 40 * time.Second
	metadataID   = 1
	maxMessage   = blockSize + 1024
)

const (
	msgChoke = iota
	msgUnchoke
	msgInterested
	msgNotInterested
	msgHave
	msgBitfield
	msgRequest
	msgPiece
	msgCancel
	msgExtended = 20
)

var (
	errPeer    = errors.New("peer protocol error")
	errCorrupt = errors.New("peer sent a corrupt piece")
	errUseless = errors.New("peer has nothing to offer")
)

// outgoing is an encoded message, or a block that is read only when its turn
// comes, so that queued requests cost no memory.
type outgoing struct {
	message            []byte
	index, begin, size int
}

type session struct {
	client   *Client
	torrent  *torrent
	conn     net.Conn
	reader   *bufio.Reader
	out      chan outgoing
	gone     chan struct{}
	closing  sync.Once
	have     []bool
	unchoked bool
	theirID  byte
	infoSize int64
	infoPart map[int][]byte

	piece     int
	data      []byte
	received  map[int]bool
	requested int
	inflight  int
}

func handshake(hash, id Hash) []byte {
	out := append([]byte(protocolName), make([]byte, 8)...)
	out[20+5] |= 0x10 // extension protocol
	return append(append(out, hash[:]...), id[:]...)
}

func readHandshake(r io.Reader) (hash, id Hash, extended bool, err error) {
	var b [68]byte
	if _, err = io.ReadFull(r, b[:]); err != nil {
		return
	}
	if string(b[:20]) != protocolName {
		err = errPeer
		return
	}
	return Hash(b[28:48]), Hash(b[48:68]), b[25]&0x10 != 0, nil
}

func (s *session) stop() {
	s.closing.Do(func() { close(s.gone); _ = s.conn.Close() })
}

// send never blocks the reader: a peer that does not drain its own requests is dropped.
func (s *session) send(kind byte, payload []byte) error {
	message := make([]byte, 5, 5+len(payload))
	binary.BigEndian.PutUint32(message, uint32(1+len(payload)))
	message[4] = kind
	return s.queue(outgoing{message: append(message, payload...)})
}

func (s *session) queue(o outgoing) error {
	select {
	case s.out <- o:
		return nil
	case <-s.gone:
	default:
		s.stop()
	}
	return errPeer
}

func (s *session) write() {
	defer s.stop()
	keep := time.NewTicker(90 * time.Second)
	defer keep.Stop()
	for {
		var message []byte
		select {
		case next := <-s.out:
			message = next.message
			if message == nil {
				if !s.client.throttle(next.size, s.gone) {
					return
				}
				data, ok := s.torrent.read(next.index, next.begin, next.size)
				if !ok {
					return
				}
				message = make([]byte, 13, 13+len(data))
				binary.BigEndian.PutUint32(message, uint32(9+len(data)))
				message[4] = msgPiece
				binary.BigEndian.PutUint32(message[5:], uint32(next.index))
				binary.BigEndian.PutUint32(message[9:], uint32(next.begin))
				message = append(message, data...)
			}
		case <-keep.C:
			message = make([]byte, 4)
		case <-s.gone:
			return
		}
		_ = s.conn.SetWriteDeadline(time.Now().Add(peerIdle))
		if _, err := s.conn.Write(message); err != nil {
			return
		}
	}
}

// run drives one connection in both directions until it stops being useful.
func (s *session) run(ctx context.Context, extended bool) error {
	defer s.stop()
	defer func() { s.torrent.release(s.piece); s.piece = -1 }()
	stop := context.AfterFunc(ctx, s.stop)
	defer stop()
	go s.write()
	if extended {
		hello := dict{"m": dict{"ut_metadata": int64(metadataID)}, "reqq": int64(200), "v": "NasSimHub"}
		if info := s.torrent.metadata(); info != nil {
			hello["metadata_size"] = int64(len(info.Raw))
		}
		if err := s.send(msgExtended, append([]byte{0}, Encode(hello)...)); err != nil {
			return err
		}
	} else if s.torrent.metadata() == nil {
		return errUseless
	}
	if field := s.torrent.bitfield(); field != nil {
		if err := s.send(msgBitfield, field); err != nil {
			return err
		}
	}
	if err := s.send(msgUnchoke, nil); err != nil {
		return err
	}
	if err := s.send(msgInterested, nil); err != nil {
		return err
	}
	idle := time.Now()
	var header [4]byte
	for {
		complete := s.torrent.complete()
		if complete && s.seeder() || time.Since(idle) > 2*peerIdle {
			return errUseless
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(3 * peerIdle))
		if !complete {
			_ = s.conn.SetReadDeadline(time.Now().Add(peerIdle))
		}
		if _, err := io.ReadFull(s.reader, header[:]); err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(header[:])
		if size == 0 {
			continue
		}
		if size > maxMessage {
			return errPeer
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(s.reader, body); err != nil {
			return err
		}
		useful, err := s.handle(body[0], body[1:])
		if err != nil {
			return err
		}
		if useful {
			idle = time.Now()
		}
		if err := s.ask(); err != nil {
			return err
		}
	}
}

func (s *session) handle(kind byte, body []byte) (bool, error) {
	info := s.torrent.metadata()
	switch kind {
	case msgChoke:
		s.unchoked = false
		s.torrent.release(s.piece)
		s.piece, s.inflight = -1, 0
	case msgUnchoke:
		s.unchoked = true
	case msgHave:
		if len(body) != 4 {
			return false, errPeer
		}
		if index := binary.BigEndian.Uint32(body); index < MaxLength/PieceLength {
			s.mark(int(index))
		} else {
			return false, errPeer
		}
	case msgBitfield:
		if len(body) > MaxLength/PieceLength/8+1 {
			return false, errPeer
		}
		for i := range len(body) * 8 {
			if body[i/8]&(0x80>>(i%8)) != 0 {
				s.mark(i)
			}
		}
	case msgRequest:
		if len(body) != 12 || info == nil {
			return false, errPeer
		}
		index, begin, size := binary.BigEndian.Uint32(body), binary.BigEndian.Uint32(body[4:]), binary.BigEndian.Uint32(body[8:])
		if size == 0 || size > blockSize || begin > PieceLength {
			return false, errPeer
		}
		if !s.torrent.holds(int(index), int(begin), int(size)) {
			return false, errPeer
		}
		return true, s.queue(outgoing{index: int(index), begin: int(begin), size: int(size)})
	case msgPiece:
		if len(body) < 9 {
			return false, errPeer
		}
		return s.block(int(binary.BigEndian.Uint32(body)), int(binary.BigEndian.Uint32(body[4:])), body[8:])
	case msgExtended:
		if len(body) == 0 {
			return false, errPeer
		}
		return s.extended(body[0], body[1:])
	}
	return false, nil
}

// seeder reports that the other side has every piece too.
func (s *session) seeder() bool {
	info := s.torrent.metadata()
	if info == nil || len(s.have) < len(info.Pieces) {
		return false
	}
	for _, ok := range s.have[:len(info.Pieces)] {
		if !ok {
			return false
		}
	}
	return true
}

func (s *session) mark(index int) {
	for len(s.have) <= index {
		s.have = append(s.have, false)
	}
	s.have[index] = true
}

func (s *session) extended(id byte, body []byte) (bool, error) {
	value, rest, err := decodeNext(body)
	if err != nil {
		return false, errPeer
	}
	if id == 0 {
		methods, _ := field[dict](value, "m")
		number, _ := methods["ut_metadata"].(int64)
		if number < 0 || number > 255 {
			return false, errPeer
		}
		s.theirID = byte(number)
		s.infoSize, _ = field[int64](value, "metadata_size")
		if s.torrent.metadata() == nil {
			if s.theirID == 0 || s.infoSize <= 0 || s.infoSize > maxInfo {
				return false, errUseless
			}
			for part := int64(0); part*blockSize < s.infoSize; part++ {
				if err := s.send(msgExtended, append([]byte{s.theirID}, Encode(dict{"msg_type": int64(0), "piece": part})...)); err != nil {
					return false, err
				}
			}
		}
		return true, nil
	}
	if id != metadataID {
		return false, nil
	}
	kind, a := field[int64](value, "msg_type")
	part, b := field[int64](value, "piece")
	// Compared without multiplying: a huge number would wrap around the limit.
	if !a || !b || part < 0 || part >= maxInfo/blockSize {
		return false, errPeer
	}
	info := s.torrent.metadata()
	switch kind {
	case 0:
		if s.theirID == 0 {
			return false, nil
		}
		if info == nil || part*blockSize >= int64(len(info.Raw)) {
			return false, s.send(msgExtended, append([]byte{s.theirID}, Encode(dict{"msg_type": int64(2), "piece": part})...))
		}
		chunk := info.Raw[part*blockSize : min(int64(len(info.Raw)), (part+1)*blockSize)]
		head := Encode(dict{"msg_type": int64(1), "piece": part, "total_size": int64(len(info.Raw))})
		return true, s.send(msgExtended, append(append([]byte{s.theirID}, head...), chunk...))
	case 1:
		if info != nil || part*blockSize >= s.infoSize {
			return false, nil
		}
		if s.infoPart == nil {
			s.infoPart = map[int][]byte{}
		}
		s.infoPart[int(part)] = rest
		var raw []byte
		for i := 0; int64(i)*blockSize < s.infoSize; i++ {
			chunk, ok := s.infoPart[i]
			if !ok {
				return true, nil
			}
			raw = append(raw, chunk...)
		}
		s.infoPart = nil
		if err := s.torrent.setMetadata(raw); err != nil {
			return false, errCorrupt
		}
		return true, nil
	case 2:
		if info == nil {
			return false, errUseless
		}
	}
	return false, nil
}

func (s *session) block(index, begin int, data []byte) (bool, error) {
	if s.inflight > 0 {
		s.inflight--
	}
	if index != s.piece || begin%blockSize != 0 || begin+len(data) > len(s.data) || s.received[begin/blockSize] {
		return false, nil // late answer after a choke
	}
	if len(data) != min(blockSize, len(s.data)-begin) {
		return false, errPeer
	}
	copy(s.data[begin:], data)
	s.received[begin/blockSize] = true
	if len(s.received)*blockSize < len(s.data) {
		return true, nil
	}
	s.piece = -1
	if err := s.torrent.save(index, s.data); err != nil {
		return false, err
	}
	return true, nil
}

// ask keeps a bounded number of block requests outstanding for one piece.
func (s *session) ask() error {
	if !s.unchoked || s.torrent.metadata() == nil || s.torrent.complete() {
		return nil
	}
	if s.piece < 0 {
		index, size := s.torrent.claim(s.have)
		if index < 0 {
			return nil
		}
		s.piece, s.data, s.received, s.requested = index, make([]byte, size), map[int]bool{}, 0
	}
	for s.inflight < pipeline && s.requested < len(s.data) {
		var request [12]byte
		binary.BigEndian.PutUint32(request[:], uint32(s.piece))
		binary.BigEndian.PutUint32(request[4:], uint32(s.requested))
		size := min(blockSize, len(s.data)-s.requested)
		binary.BigEndian.PutUint32(request[8:], uint32(size))
		if err := s.send(msgRequest, request[:]); err != nil {
			return err
		}
		s.requested += size
		s.inflight++
	}
	return nil
}

type storage interface {
	io.ReaderAt
	io.WriterAt
}

// torrent is the shared state of one file, downloading or complete.
type torrent struct {
	hash     Hash
	limit    int64
	mu       sync.Mutex
	info     *Info
	file     storage
	have     []bool
	claimed  []int
	left     int
	bytes    int64
	done     chan struct{}
	progress func(done, total int64)
	failure  error
}

func (t *torrent) metadata() *Info { t.mu.Lock(); defer t.mu.Unlock(); return t.info }
func (t *torrent) complete() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

func (t *torrent) setMetadata(raw []byte) error {
	info, err := parseInfo(raw, t.hash)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info != nil {
		return nil
	}
	if info.Length != t.limit {
		// The hash is right but the torrent is not what the release described.
		if t.failure == nil {
			t.failure = errTorrent
			close(t.done)
		}
		return errTorrent
	}
	t.info, t.left = info, len(info.Pieces)
	t.have, t.claimed = make([]bool, t.left), make([]int, t.left)
	return nil
}

func (t *torrent) bitfield() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info == nil || t.left == len(t.have) {
		return nil
	}
	out := make([]byte, (len(t.have)+7)/8)
	for i, ok := range t.have {
		if ok {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

// claim prefers a piece nobody is fetching. Near the end the same piece may be
// fetched twice, so one stalled peer cannot hold up the download.
func (t *torrent) claim(offered []bool) (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	best := -1
	for i := range t.have {
		if t.have[i] || i >= len(offered) || !offered[i] || t.claimed[i] > 2 {
			continue
		}
		if best < 0 || t.claimed[i] < t.claimed[best] {
			best = i
		}
	}
	if best < 0 {
		return -1, 0
	}
	t.claimed[best]++
	return best, t.info.pieceSize(best)
}

func (t *torrent) release(index int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if index >= 0 && index < len(t.claimed) && t.claimed[index] > 0 {
		t.claimed[index]--
	}
}

func (t *torrent) save(index int, data []byte) error {
	defer t.release(index)
	if sha1.Sum(data) != [20]byte(t.info.Pieces[index]) { // #nosec G401
		return errCorrupt
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.have[index] || t.failure != nil {
		return nil
	}
	if _, err := t.file.WriteAt(data, int64(index)*PieceLength); err != nil {
		t.failure = err
		close(t.done)
		return err
	}
	t.have[index] = true
	t.left--
	t.bytes += int64(len(data))
	if t.progress != nil {
		t.progress(t.bytes, t.info.Length)
	}
	if t.left == 0 {
		close(t.done)
	}
	return nil
}

func (t *torrent) holds(index, begin, size int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info != nil && index >= 0 && index < len(t.have) && t.have[index] && begin+size <= t.info.pieceSize(index)
}

func (t *torrent) read(index, begin, size int) ([]byte, bool) {
	if !t.holds(index, begin, size) {
		return nil, false
	}
	data := make([]byte, size)
	if _, err := t.file.ReadAt(data, int64(index)*PieceLength+int64(begin)); err != nil && !errors.Is(err, io.EOF) {
		return nil, false
	}
	return data, true
}
