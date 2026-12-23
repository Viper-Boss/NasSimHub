// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"crypto/sha1" // #nosec G505 -- required by BitTorrent v1; authenticity comes from the release signature
	"errors"
	"io"
	"regexp"
)

const (
	// PieceLength is fixed so that every holder of a package derives the same
	// info hash from the file alone, without a .torrent being distributed.
	PieceLength = 256 << 10
	blockSize   = 16 << 10
	maxInfo     = 64 << 10
	MaxLength   = 96 << 20
)

var (
	errTorrent = errors.New("invalid torrent")
	safeName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,126}$`)
)

type Hash [20]byte

// Info is a single-file torrent. Raw is the exact encoded info dictionary.
type Info struct {
	Name   string
	Length int64
	Pieces []Hash
	Raw    []byte
}

func (i *Info) Hash() Hash { return sha1.Sum(i.Raw) } // #nosec G401

func (i *Info) pieceSize(index int) int {
	if rest := i.Length - int64(index)*PieceLength; rest < PieceLength {
		return int(rest)
	}
	return PieceLength
}

// Build hashes a complete file into its canonical torrent.
func Build(name string, length int64, file io.ReaderAt) (*Info, error) {
	if !safeName.MatchString(name) || length <= 0 || length > MaxLength {
		return nil, errTorrent
	}
	info := &Info{Name: name, Length: length}
	buffer := make([]byte, PieceLength)
	joined := make([]byte, 0, (length/PieceLength+1)*20)
	for at := int64(0); at < length; at += PieceLength {
		part := buffer[:min(PieceLength, length-at)]
		if _, err := file.ReadAt(part, at); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		sum := sha1.Sum(part) // #nosec G401
		info.Pieces = append(info.Pieces, sum)
		joined = append(joined, sum[:]...)
	}
	info.Raw = Encode(dict{"length": length, "name": name, "piece length": int64(PieceLength), "pieces": joined})
	return info, nil
}

// parseInfo accepts only the canonical shape produced by Build.
func parseInfo(raw []byte, want Hash) (*Info, error) {
	if len(raw) == 0 || len(raw) > maxInfo || Hash(sha1.Sum(raw)) != want { // #nosec G401
		return nil, errTorrent
	}
	value, err := Decode(raw)
	if err != nil {
		return nil, errTorrent
	}
	name, a := field[string](value, "name")
	length, b := field[int64](value, "length")
	size, c := field[int64](value, "piece length")
	pieces, d := field[string](value, "pieces")
	if !a || !b || !c || !d || !safeName.MatchString(name) || length <= 0 || length > MaxLength || size != PieceLength ||
		len(value.(dict)) != 4 || int64(len(pieces)) != (length+PieceLength-1)/PieceLength*20 {
		return nil, errTorrent
	}
	info := &Info{Name: name, Length: length, Raw: append([]byte(nil), raw...)}
	for ; pieces != ""; pieces = pieces[20:] {
		info.Pieces = append(info.Pieces, Hash([]byte(pieces[:20])))
	}
	return info, nil
}
