package httpapi

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type hubArchive struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
}
type snapshotSource interface {
	SnapshotTo(context.Context, string) (int64, error)
}

var hubArchiveName = regexp.MustCompile(`^hub-[0-9]{8}-[0-9]{6}-[0-9]{9}\.tgz$`)

func (h *hubRuntime) archiveDir() string { return filepath.Join(filepath.Dir(h.dir), "backups", "hub") }
func (h *hubRuntime) archives() []hubArchive {
	list := []hubArchive{}
	if h.dir == "" {
		return list
	}
	entries, _ := os.ReadDir(h.archiveDir())
	for _, v := range entries {
		if !hubArchiveName.MatchString(v.Name()) {
			continue
		}
		if i, e := v.Info(); e == nil && i.Mode().IsRegular() {
			list = append(list, hubArchive{v.Name(), i.Size(), i.ModTime().UnixMilli()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name > list[j].Name })
	return list
}

var errHubSpace = errors.New("insufficient space")

func (api *API) hubBackup(ctx context.Context) (err error) {
	h := &api.hub
	opt := h.config()
	defer func() {
		h.mu.Lock()
		h.busy = false
		if err == nil {
			h.journal.LastBackup = time.Now().UnixMilli()
		}
		h.mu.Unlock()
		if errors.Is(err, errHubSpace) {
			h.event("warning", "备份已取消，需额外预留 512 MiB 空间")
		} else if err != nil {
			h.event("warning", "备份未完成，已保留上一份备份")
		} else {
			h.event("ok", "已备份通信数据库和配置"+map[bool]string{true: "及录音"}[opt.Recordings])
		}
	}()
	dir := h.archiveDir()
	src, ok := api.repository.(snapshotSource)
	if !ok || h.dir == "" {
		return errors.New("snapshot service unavailable")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(dir, ".creating-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	files := map[string]string{}
	var need int64
	add := func(path, name string, i fs.FileInfo) error {
		if !i.Mode().IsRegular() {
			return errors.New("invalid source")
		}
		need += i.Size()
		files[name] = path
		return nil
	}
	// Never restore pending jobs or in-flight sends from a general backup.
	for _, name := range []string{"forwarders.json", "forwarder-policy-v2.json", "integration-draft.json", "line-quotas.json", "call-filter.json", "hub-sim-assets.json", "hub-ops.json", "bark.json", "hub-inbox.json"} {
		path := filepath.Join(h.dir, name)
		if i, e := os.Lstat(path); e == nil {
			if e = add(path, "homesim/"+name, i); e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	if opt.Recordings {
		if h.recordings == "" {
			return errors.New("no recording directory")
		}
		e = filepath.WalkDir(h.recordings, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".ogg") {
				return nil
			}
			rel, e := filepath.Rel(h.recordings, path)
			if e != nil {
				return e
			}
			i, e := d.Info()
			if e != nil {
				return e
			}
			return add(path, "recordings/"+filepath.ToSlash(rel), i)
		})
		if e != nil {
			return e
		}
	}
	dbsize, e := src.SnapshotTo(ctx, "")
	if e != nil {
		return e
	}
	if !hubSpace(dir, need+dbsize*2+16<<20) {
		return errHubSpace
	}
	dbpath := filepath.Join(tmp, "modemdeck.db")
	if _, e = src.SnapshotTo(ctx, dbpath); e != nil {
		return e
	}
	files["modemdeck.db"] = dbpath
	file, e := os.OpenFile(filepath.Join(tmp, "archive"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer file.Close()
	gz, _ := gzip.NewWriterLevel(file, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	for name, path := range files {
		if e := ctx.Err(); e != nil {
			return e
		}
		if e := hubArchiveFile(ctx, tw, name, path, dir); e != nil {
			return e
		}
	}
	if e := tw.Close(); e != nil {
		return e
	}
	if e := gz.Close(); e != nil {
		return e
	}
	if e := file.Sync(); e != nil {
		return e
	}
	if e := file.Close(); e != nil {
		return e
	}
	final := filepath.Join(dir, "hub-"+strings.Replace(time.Now().UTC().Format("20060102-150405.000000000"), ".", "-", 1)+".tgz")
	if e = os.Rename(file.Name(), final); e != nil {
		return e
	}
	list := h.archives()
	for i := opt.Keep; i < len(list); i++ {
		if list[i].Name != filepath.Base(final) {
			if e := os.Remove(filepath.Join(dir, list[i].Name)); e != nil {
				return e
			}
		}
	}
	return nil
}
func hubArchiveFile(ctx context.Context, w *tar.Writer, name, path, dir string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil {
		return e
	}
	if !i.Mode().IsRegular() || !hubSpace(dir, i.Size()+1048576) {
		return errHubSpace
	}
	if e = w.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: i.Size(), ModTime: i.ModTime()}); e != nil {
		return e
	}
	for remaining := i.Size(); remaining > 0; {
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := io.CopyN(w, f, min(remaining, 4<<20))
		if e != nil {
			return e
		}
		remaining -= n
	}
	return nil
}
