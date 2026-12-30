package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	chatMediaType    = "homesim.chat.media.v1"
	chatFileLimit    = 256 << 10
	chatWireLimit    = 360 << 10
	chatStorageLimit = 32 << 20
)

// The wire envelope never supplies a local path, a URL or a rendering mode.
type chatUpload struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}
type chatFile struct {
	Digest string `json:"sha256,omitempty"`
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Size   int    `json:"size"`
	MIME   string `json:"mime"`
}

func (f *chatUpload) valid() bool {
	return f != nil && len(f.Data) > 0 && len(f.Data) <= chatFileLimit && len(f.Name) <= 120 &&
		strings.TrimSpace(f.Name) != "" && f.Name != "." && f.Name != ".." &&
		!strings.ContainsAny(f.Name, "/\\:") && strings.IndexFunc(f.Name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func mediaKind(b []byte) string {
	const opaque = "application/octet-stream"
	if c, format, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && (format == "png" || format == "jpeg") &&
		c.Width > 0 && c.Height > 0 && c.Width <= 8192 && c.Height <= 8192 && c.Width*c.Height <= 16000000 {
		return "image/" + format
	}
	if bytes.HasPrefix(b, []byte("OggS")) && bytes.Contains(b[:min(len(b), 512)], []byte("OpusHead")) {
		return "audio/ogg"
	}
	if bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}) && bytes.Contains(b[:min(len(b), 4096)], []byte("A_OPUS")) {
		return "audio/webm"
	}
	if len(b) > 12 && string(b[4:8]) == "ftyp" && bytes.Contains(b, []byte("mp4a")) {
		return "audio/mp4"
	}
	return opaque
}

func mediaPath(dir, ref string) string {
	if len(ref) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(ref); err != nil {
		return ""
	}
	return filepath.Join(dir, "attachment-"+ref)
}

// All local media operations run under the history mutex. Count orphaned
// bodies too, so crashes cannot bypass the persistent quota.
func saveChatFile(dir string, f *chatUpload) (*chatFile, error) {
	if !f.valid() {
		return nil, errors.New("invalid attachment")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	size, count := int64(len(f.Data)), 1
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "attachment-") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		count++
		size += info.Size()
		if size > chatStorageLimit || count > 512 {
			return nil, errors.New("attachment quota exceeded")
		}
	}
	item := &chatFile{Ref: nknChatNewID() + nknChatNewID(), Name: f.Name, Size: len(f.Data), MIME: mediaKind(f.Data), Digest: chatDigest(f.Data)}
	path := mediaPath(dir, item.Ref)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	_, err = file.Write(f.Data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return item, nil
}

func readChatFile(dir string, item *chatFile) ([]byte, error) {
	path := mediaPath(dir, item.Ref)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || item.Size <= 0 || item.Size > chatFileLimit || info.Size() != int64(item.Size) {
		return nil, os.ErrNotExist
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, os.ErrNotExist
	}
	data, err := io.ReadAll(io.LimitReader(file, chatFileLimit+1))
	if err != nil || len(data) != item.Size || (item.Digest != "" && item.Digest != chatDigest(data)) {
		return nil, os.ErrNotExist
	}
	return data, nil
}

func serveChatFile(w http.ResponseWriter, ref string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	nknChatMessages.mu.Lock()
	var data []byte
	for _, m := range nknChatMessages.mem {
		if m.File != nil && m.File.Ref == ref {
			if dir, ok := apiChatDir(); ok {
				data, _ = readChatFile(dir, m.File)
			}
			break
		}
	}
	nknChatMessages.mu.Unlock()
	if len(data) == 0 {
		writeError(w, 404, "not_found", "Attachment unavailable", "")
		return
	}
	writeJSON(w, 200, map[string]string{"data": base64.StdEncoding.EncodeToString(data)})
}
