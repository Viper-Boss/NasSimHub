// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/human-agent65535/modemdeck/internal/secretbox"
)

// Split by archive member, so inserting a database row cannot shift every
// recording. Only the age-encrypted index holds names, plaintext digests,
// nonces, and the series key. Object names hash randomized ciphertext.
const standbyBlockSize = 4 << 20
const standbyMaxIndex = 32 << 20

var standbyID = regexp.MustCompile("^[0-9a-f]{64}$")

type standbyBlock struct {
	Plain  string
	Object string
	Nonce  []byte
	Size   int
}
type standbyEntry struct {
	Name   string
	Size   int64
	Blocks []standbyBlock
}
type standbyIndex struct {
	Version string
	Created time.Time
	Parent  string
	Key     []byte
	Entries []standbyEntry
}

const standbyFormat = "NasSimHub.StandbySnapshot.v1"

func objectID(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, e := openRegular(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) > limit {
		return nil, ErrCorruptArchive
	}
	return data, nil
}

func readObject(dir, id string, limit int64) ([]byte, error) {
	if !standbyID.MatchString(id) {
		return nil, ErrUnsafeArchiveEntry
	}
	b, e := readBounded(filepath.Join(dir, id), limit)
	if e != nil {
		return nil, e
	}
	if objectID(b) != id {
		return nil, ErrChecksumMismatch
	}
	return b, nil
}

// Only replace a damaged regular file in our dedicated private object
// store. Never modify a linked target or open the destination for writing.
func storeObject(ctx context.Context, dir, id string, data []byte) error {
	if id != objectID(data) {
		return ErrChecksumMismatch
	}
	target := filepath.Join(dir, id)
	if info, e := os.Lstat(target); e == nil {
		if !info.Mode().IsRegular() {
			return ErrUnsafeArchiveEntry
		}
		if _, e = readObject(dir, id, int64(len(data))); e == nil {
			return nil
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	f, e := os.CreateTemp(dir, ".transfer-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(data); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return os.Rename(f.Name(), target)
}

func validateStandbyIndex(in standbyIndex) error {
	if in.Version != standbyFormat || in.Created.IsZero() || len(in.Key) != secretbox.KeySize || in.Parent != "none" && !standbyID.MatchString(in.Parent) || len(in.Entries) < 2 || in.Entries[0].Name != ManifestEntryName {
		return ErrCorruptArchive
	}
	seen := map[string]bool{}
	for _, entry := range in.Entries {
		if !allowedEntry(entry.Name) || seen[entry.Name] || entry.Size < 0 {
			return ErrUnsafeArchiveEntry
		}
		seen[entry.Name] = true
		var size int64
		for _, b := range entry.Blocks {
			if b.Size <= 0 || b.Size > standbyBlockSize || !standbyID.MatchString(b.Plain) || !standbyID.MatchString(b.Object) || len(b.Nonce) == 0 {
				return ErrCorruptArchive
			}
			size += int64(b.Size)
		}
		if entry.Size != size {
			return ErrCorruptArchive
		}
	}
	if !seen[DatabaseEntryName] {
		return ErrCorruptArchive
	}
	return nil
}

// Use the migration key format and authenticated age reader. Never trust
// path names, creation dates or block references from a mounted share.
func loadStandbyIndex(ctx context.Context, dir, id, work, secret string) (standbyIndex, []byte, error) {
	var in standbyIndex
	enc, e := readObject(dir, id, standbyMaxIndex+1<<20)
	if e != nil {
		return in, nil, e
	}
	tmp, e := os.MkdirTemp(work, ".index-*")
	if e != nil {
		return in, nil, e
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "index.age")
	if e = os.WriteFile(path, enc, 0600); e != nil {
		return in, nil, e
	}
	plain := filepath.Join(tmp, "index")
	if e = decryptArchive(ctx, path, plain, secret); e != nil {
		return in, nil, e
	}
	data, e := readBounded(plain, standbyMaxIndex)
	if e != nil || json.Unmarshal(data, &in) != nil || validateStandbyIndex(in) != nil {
		return in, nil, ErrCorruptArchive
	}
	return in, enc, nil
}

func saveStandbyIndex(ctx context.Context, dir, work, secret string, in standbyIndex) (string, error) {
	if e := validateStandbyIndex(in); e != nil {
		return "", e
	}
	raw, e := json.Marshal(in)
	if e != nil || len(raw) > standbyMaxIndex {
		return "", ErrCorruptArchive
	}
	plain := filepath.Join(work, "index")
	if e = os.WriteFile(plain, raw, 0600); e != nil {
		return "", e
	}
	enc := plain + ".age"
	if e = sealArchive(ctx, plain, enc, secret); e != nil {
		return "", e
	}
	data, e := readBounded(enc, standbyMaxIndex+1<<20)
	if e != nil {
		return "", e
	}
	id := objectID(data)
	return id, storeObject(ctx, dir, id, data)
}

// The caller has already authenticated the entire age stream and verified
// the standard manifest and SQLite database using the migration drill.
func indexStandby(ctx context.Context, tgz, dir, parent string, previous standbyIndex, at time.Time, stats *standbyStats) (standbyIndex, error) {
	next := standbyIndex{Version: standbyFormat, Created: at, Parent: parent, Key: previous.Key}
	reuse := map[string]standbyBlock{}
	if parent == "none" {
		next.Key = make([]byte, secretbox.KeySize)
		if _, e := rand.Read(next.Key); e != nil {
			return next, e
		}
	} else {
		if !at.After(previous.Created) {
			return next, errStandbyConflict
		}
		for _, entry := range previous.Entries {
			for _, block := range entry.Blocks {
				reuse[block.Plain] = block
			}
		}
	}
	box, e := secretbox.New(next.Key)
	if e != nil {
		return next, e
	}
	f, e := openRegular(tgz)
	if e != nil {
		return next, e
	}
	defer f.Close()
	gz, e := gzip.NewReader(f)
	if e != nil {
		return next, e
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	buf := make([]byte, standbyBlockSize)
	for {
		header, e := tr.Next()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil || !allowedEntry(header.Name) || header.Size < 0 {
			return next, ErrCorruptArchive
		}
		entry := standbyEntry{Name: header.Name, Size: header.Size}
		for left := header.Size; left > 0; {
			if e = ctx.Err(); e != nil {
				return next, e
			}
			data := buf[:min(left, standbyBlockSize)]
			if _, e = io.ReadFull(tr, data); e != nil {
				return next, e
			}
			plain := objectID(data)
			block, ok := reuse[plain]
			if ok {
				_, e = readObject(dir, block.Object, standbyBlockSize+1024)
			}
			if !ok || e != nil {
				nonce, ciphertext, err := box.Seal(data, []byte(standbyFormat+plain))
				if err != nil {
					return next, err
				}
				block = standbyBlock{plain, objectID(ciphertext), nonce, len(data)}
				if err = storeObject(ctx, dir, block.Object, ciphertext); err != nil {
					return next, err
				}
				stats.Copied++
				stats.Bytes += int64(len(ciphertext))
				reuse[plain] = block
			} else {
				stats.Reused++
			}
			entry.Blocks = append(entry.Blocks, block)
			left -= int64(len(data))
		}
		next.Entries = append(next.Entries, entry)
	}
	return next, validateStandbyIndex(next)
}

// Rechecking each complete encrypted object is the resume checkpoint.
// Interruption never publishes the index before its last object.
func pullStandby(ctx context.Context, share, vault string, in standbyIndex, stats *standbyStats) error {
	for _, entry := range in.Entries {
		for _, b := range entry.Blocks {
			if e := ctx.Err(); e != nil {
				return e
			}
			if _, e := readObject(vault, b.Object, standbyBlockSize+1024); e == nil {
				stats.Reused++
				continue
			}
			data, e := readObject(share, b.Object, standbyBlockSize+1024)
			if e != nil {
				return e
			}
			if !migrationSpace(vault, int64(len(data))) {
				return ErrInsufficientSpace
			}
			if e = storeObject(ctx, vault, b.Object, data); e != nil {
				return e
			}
			stats.Copied++
			stats.Bytes += int64(len(data))
		}
	}
	return nil
}

func rebuildStandby(ctx context.Context, vault string, in standbyIndex, tgz string) error {
	if e := validateStandbyIndex(in); e != nil {
		return e
	}
	box, e := secretbox.New(in.Key)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(tgz, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	for _, entry := range in.Entries {
		if e = tw.WriteHeader(&tar.Header{Name: entry.Name, Size: entry.Size, Mode: 0600, ModTime: in.Created}); e != nil {
			return e
		}
		for _, b := range entry.Blocks {
			if e = ctx.Err(); e != nil {
				return e
			}
			data, e := readObject(vault, b.Object, standbyBlockSize+1024)
			if e != nil {
				return e
			}
			plain, e := box.Open(b.Nonce, data, []byte(standbyFormat+b.Plain))
			if e != nil || len(plain) != b.Size || objectID(plain) != b.Plain {
				return ErrChecksumMismatch
			}
			if !migrationSpace(filepath.Dir(tgz), int64(len(plain))) {
				return ErrInsufficientSpace
			}
			if _, e = tw.Write(plain); e != nil {
				return e
			}
		}
	}
	if e = tw.Close(); e != nil {
		return e
	}
	if e = gz.Close(); e != nil {
		return e
	}
	return f.Close()
}
