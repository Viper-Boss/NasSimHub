// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const standbyUsage = `modemdeck standby ACTION -key-file KEY -work PRIVATE_TEMP -vault PRIVATE_STORE ...
  export  -in SNAPSHOT.age -parent none|PREVIOUS_ID
  pull    -share READ_ONLY_STORE -id SNAPSHOT_ID
  preview -id SNAPSHOT_ID
  accept  -id SNAPSHOT_ID -expect none|CURRENT_ID [-resolve-newer-branch]
  package -id CURRENT_ID -out NEW.age
Only stages encrypted data. Never starts a controller, merges records or pairs devices.`

var errStandbyConflict = errors.New("snapshot conflict")

type standbyOptions struct {
	action, key, work, vault, input, output, share, id, parent, expect string
	resolve                                                            bool
}

type standbyStats struct {
	Action   string    `json:"action"`
	ID       string    `json:"id"`
	Parent   string    `json:"parent"`
	Current  string    `json:"current,omitempty"`
	Relation string    `json:"relation,omitempty"`
	Created  time.Time `json:"created"`
	Copied   int       `json:"copied_blocks"`
	Reused   int       `json:"reused_blocks"`
	Bytes    int64     `json:"copied_block_bytes"`
	Verified bool      `json:"verified"`
	Counts   *Counts   `json:"counts,omitempty"`
}

func (o standbyOptions) valid() bool {
	if o.key == "" || o.work == "" || o.vault == "" {
		return false
	}
	if o.action == "export" {
		return o.input != "" && o.output == "" && o.share == "" && o.id == "" && o.expect == "" && !o.resolve && (o.parent == "none" || standbyID.MatchString(o.parent))
	}
	if o.input != "" || o.parent != "" || !standbyID.MatchString(o.id) {
		return false
	}
	if o.action == "accept" {
		return o.output == "" && o.share == "" && (o.expect == "none" || standbyID.MatchString(o.expect))
	}
	if o.resolve || o.expect != "" {
		return false
	}
	switch o.action {
	case "pull":
		return o.share != "" && o.output == ""
	case "preview":
		return o.share == "" && o.output == ""
	case "package":
		return o.share == "" && o.output != ""
	}
	return false
}

// RunStandby is dispatched before application initialization. No live
// database, HTTP server, network client, forwarder or hardware API is opened.
func RunStandby(ctx context.Context, args []string, out io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, standbyUsage)
		return 0
	}
	o := standbyOptions{action: args[0]}
	fs := flag.NewFlagSet("standby", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for name, dst := range map[string]*string{"key-file": &o.key, "work": &o.work, "vault": &o.vault, "in": &o.input, "out": &o.output, "share": &o.share, "id": &o.id, "parent": &o.parent, "expect": &o.expect} {
		fs.StringVar(dst, name, "", "")
	}
	fs.BoolVar(&o.resolve, "resolve-newer-branch", false, "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || !o.valid() {
		fmt.Fprintln(out, standbyUsage)
		return 2
	}
	stats := standbyStats{Action: o.action, ID: o.id, Parent: o.parent}
	if e := o.run(ctx, &stats); e != nil {
		switch {
		case errors.Is(e, errStandbyConflict):
			fmt.Fprintln(out, "版本冲突或旧快照，未替换当前版本。请先运行 preview。")
		case errors.Is(e, ErrInsufficientSpace), errors.Is(e, unix.ENOSPC):
			fmt.Fprintln(out, "空间不足，请扩容后重新执行。")
		case errors.Is(e, unix.EWOULDBLOCK):
			fmt.Fprintln(out, "本机已有同步任务，请稍后重试。")
		case errors.Is(e, os.ErrExist):
			fmt.Fprintln(out, "输出文件已存在，拒绝覆盖。")
		default:
			fmt.Fprintln(out, "同步未完成。检查私有目录、密钥、分块及快照完整性。可重试 pull 续传。")
		}
		return 1
	}
	if json.NewEncoder(out).Encode(stats) != nil {
		return 1
	}
	return 0
}

func privateStandbyDir(path string) (string, error) {
	dir, e := filepath.Abs(path)
	if e != nil || strings.ContainsAny(dir, "?#") {
		return "", ErrUnsafeArchiveEntry
	}
	resolved, e := filepath.EvalSymlinks(dir)
	info, err := os.Lstat(dir)
	if e != nil || err != nil || resolved != dir || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return "", ErrUnsafeArchiveEntry
	}
	return dir, nil
}

func separateTrees(a, b string) bool {
	return a != b && !strings.HasPrefix(a, b+"/") && !strings.HasPrefix(b, a+"/")
}

func (o standbyOptions) run(ctx context.Context, s *standbyStats) error {
	vault, e := privateStandbyDir(o.vault)
	if e != nil {
		return e
	}
	work, e := privateStandbyDir(o.work)
	if e != nil || !separateTrees(work, vault) {
		return ErrUnsafeArchiveEntry
	}
	keypath, e := filepath.Abs(o.key)
	resolvedKey, resolveErr := filepath.EvalSymlinks(keypath)
	if e != nil || resolveErr != nil || resolvedKey != keypath || !separateTrees(vault, keypath) {
		return ErrUnsafeArchiveEntry
	}
	if o.action == "package" {
		// Migration creates a temporary plaintext drill next to its output.
		// Never stage that directory in a published object store.
		output, err := privateStandbyDir(filepath.Dir(o.output))
		if err != nil || !separateTrees(vault, output) {
			return ErrUnsafeArchiveEntry
		}
	}
	if o.share != "" {
		share, err := filepath.Abs(o.share)
		if err != nil {
			return err
		}
		path, err := filepath.EvalSymlinks(share)
		if err != nil || path != share || !separateTrees(share, vault) || !separateTrees(share, work) || !separateTrees(share, keypath) {
			return ErrUnsafeArchiveEntry
		}
	}
	lock, e := os.Open(vault)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(work, ".standby-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	secret, e := migrationSecret(o.key)
	if e != nil {
		return e
	}
	tgz := filepath.Join(tmp, "archive.tgz")
	var next, prev standbyIndex
	var enc []byte
	if o.action == "export" {
		if o.parent != "none" {
			prev, _, e = loadStandbyIndex(ctx, vault, o.parent, tmp, secret)
			if e != nil {
				return e
			}
		}
		if e = decryptArchive(ctx, o.input, tgz, secret); e != nil {
			return e
		}
	} else {
		source := vault
		if o.action == "pull" {
			source = o.share
		}
		next, enc, e = loadStandbyIndex(ctx, source, o.id, tmp, secret)
		if e != nil {
			return e
		}
		s.Parent, s.Created = next.Parent, next.Created
		if o.action == "pull" {
			if e = pullStandby(ctx, o.share, vault, next, s); e != nil {
				return e
			}
			if e = lock.Sync(); e != nil {
				return e
			}
			if e = storeObject(ctx, vault, o.id, enc); e != nil {
				return e
			}
			return lock.Sync()
		}
		current, err := readStandbyHead(vault)
		if err != nil {
			return err
		}
		s.Current = current
		if current != "none" && current != o.id {
			prev, _, e = loadStandbyIndex(ctx, vault, current, tmp, secret)
			if e != nil {
				return e
			}
		}
		s.Relation = standbyRelation(current, o.id, prev, next)
		if o.action == "package" && current != o.id {
			return errStandbyConflict
		}
		if o.action == "accept" && !o.acceptable(*s) {
			return errStandbyConflict
		}
		if e = rebuildStandby(ctx, vault, next, tgz); e != nil {
			return e
		}
	}
	// Full drill including schema migration on an isolated disposable copy.
	target := filepath.Join(tmp, "data")
	report, e := restoreDrill(ctx, tgz, target, migrationSpace)
	if e != nil {
		return e
	}
	created, e := time.Parse(time.RFC3339, report.CreatedAt)
	if e != nil || !report.Verified || o.action != "export" && !created.Equal(next.Created) {
		return ErrCorruptArchive
	}
	if e = prepareMigration(ctx, target); e != nil {
		return e
	}
	s.Created, s.Verified, s.Counts = created, true, &report.Counts
	switch o.action {
	case "export":
		next, e = indexStandby(ctx, tgz, vault, o.parent, prev, created, s)
		if e != nil {
			return e
		}
		if e = lock.Sync(); e != nil {
			return e
		}
		s.ID, e = saveStandbyIndex(ctx, vault, tmp, secret, next)
		if e != nil {
			return e
		}
		return lock.Sync()
	case "preview":
		return nil
	case "accept":
		if e = setStandbyHead(ctx, vault, s.Current, o.id); e != nil {
			return e
		}
		s.Current = o.id
		return lock.Sync()
	case "package":
		return o.packageStandby(ctx, tmp, target, next, s)
	}
	return ErrCorruptArchive
}

func standbyRelation(current, id string, previous, next standbyIndex) string {
	switch {
	case current == id:
		return "current"
	case current != "none" && !next.Created.After(previous.Created):
		return "stale"
	case current != next.Parent:
		return "branch"
	default:
		return "next"
	}
}
func (o standbyOptions) acceptable(s standbyStats) bool {
	return o.expect == s.Current && (s.Relation == "next" || s.Relation == "branch" && o.resolve)
}
func readStandbyHead(dir string) (string, error) {
	data, e := readBounded(filepath.Join(dir, "current"), 64)
	if os.IsNotExist(e) {
		return "none", nil
	}
	if e != nil || !standbyID.Match(data) {
		return "", ErrCorruptArchive
	}
	return string(data), nil
}
func setStandbyHead(ctx context.Context, dir, expected, id string) error {
	if !standbyID.MatchString(id) {
		return ErrCorruptArchive
	}
	f, e := os.CreateTemp(dir, ".current-*")
	if e != nil {
		return e
	}
	defer f.Close()
	defer os.Remove(f.Name())
	if _, e = f.WriteString(id); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	current, e := readStandbyHead(dir)
	if e != nil || current != expected {
		return errStandbyConflict
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(dir, "current"))
}

// Materialize only the accepted version, via a separately sealed migration
// archive. Keep the command ledger for deduplication. Never transfer active
// forwarding settings, incoming actions, reminder deliveries or timer jobs.
func (o standbyOptions) packageStandby(ctx context.Context, tmp, target string, in standbyIndex, s *standbyStats) error {
	dbPath := filepath.Join(target, DatabaseEntryName)
	db, e := sql.Open("sqlite", dbPath)
	if e != nil {
		return e
	}
	_, e = db.ExecContext(ctx, `PRAGMA trusted_schema=OFF; PRAGMA foreign_keys=ON;
 UPDATE modemdeck_hardware_commands SET status='indeterminate' WHERE status='pending';
 UPDATE communication_followups SET due_ms=0 WHERE done=0 AND due_ms>0;
 DELETE FROM modemdeck_incoming_call_actions WHERE status IN ('pending','sending');`)
	closeErr := db.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	options := BuildOptions{ArchiveDir: tmp, FinalName: "portable.tgz", SnapshotDBPath: dbPath,
		RecordingFiles: map[string]string{}, SettingsFiles: map[string]string{}, Now: func() time.Time { return in.Created }, SpaceCheck: migrationSpace}
	for _, entry := range in.Entries {
		switch {
		case strings.HasPrefix(entry.Name, "recordings/"):
			options.IncludesRecordings = true
			options.RecordingFiles[entry.Name] = filepath.Join(target, entry.Name)
		case entry.Name == "homesim/line-quotas.json" || entry.Name == "homesim/hub-sim-assets.json":
			options.SettingsFiles[entry.Name] = filepath.Join(target, entry.Name)
		}
	}
	built, e := BuildAndVerify(ctx, options)
	if e != nil {
		return e
	}
	// Standard migration "seal" verifies and refuses existing destinations.
	report, e := (migration{action: "seal", input: built.ArchivePath, key: o.key, output: o.output}).run(ctx)
	if e != nil {
		return e
	}
	s.Counts = &report.Counts
	return nil
}
