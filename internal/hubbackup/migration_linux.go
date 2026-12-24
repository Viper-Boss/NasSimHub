// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

const migrationUsage = `modemdeck migration key -out KEY
modemdeck migration seal -key-file KEY -in HUB_TGZ_OR_DIRECTORY -out BACKUP.age
modemdeck migration drill -key-file KEY -in BACKUP.age [-work PRIVATE_DIRECTORY]
modemdeck migration restore -source-offline -key-file KEY -in BACKUP.age -out NEW_DATA_DIRECTORY
仅从可信备份迁移。切换前先停用旧主机。不会覆盖现有目录，也不会自动启动任何服务。`

var (
	migrationArchive = regexp.MustCompile(`^hub-[0-9]{8}-[0-9]{6}-[0-9]{9}\.tgz$`)
	errMigrationKey  = errors.New("invalid migration key")
	errMigrationData = errors.New("invalid encrypted archive")
)

type migration struct {
	action, input, output, key, work string
	offline                          bool
}

// RunMigration never opens the live repository or initializes a device client.
// Print only safe summaries: paths, SQLite errors, and archive entries can contain PII.
func RunMigration(ctx context.Context, args []string, out io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, migrationUsage)
		return 0
	}
	m := migration{action: args[0]}
	fs := flag.NewFlagSet("migration", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&m.input, "in", "", "")
	fs.StringVar(&m.output, "out", "", "")
	fs.StringVar(&m.key, "key-file", "", "")
	fs.StringVar(&m.work, "work", "", "")
	fs.BoolVar(&m.offline, "source-offline", false, "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || !m.valid() {
		fmt.Fprintln(out, migrationUsage)
		return 2
	}
	report, err := m.run(ctx)
	if err != nil {
		switch {
		case errors.Is(err, errMigrationKey):
			fmt.Fprintln(out, "请使用权限为 0600 或 0400 的迁移密钥文件。")
		case errors.Is(err, errMigrationData):
			fmt.Fprintln(out, "密钥不匹配或加密包损坏。")
		case errors.Is(err, ErrInsufficientSpace), errors.Is(err, unix.ENOSPC):
			fmt.Fprintln(out, "空间不足，需另预留至少 512 MiB。")
		case errors.Is(err, os.ErrExist):
			fmt.Fprintln(out, "目标已存在，拒绝覆盖。")
		default:
			fmt.Fprintln(out, "迁移检查失败，请检查路径权限、归档清单、文件系统及数据库兼容性。")
		}
		return 1
	}
	if m.action == "key" {
		fmt.Fprintln(out, "已生成迁移密钥，请与备份分开保管。")
		return 0
	}
	_ = json.NewEncoder(out).Encode(struct {
		Operation   string   `json:"operation"`
		Verified    bool     `json:"verified"`
		Counts      Counts   `json:"counts"`
		Reauthorize []string `json:"reauthorize"`
	}{m.action, report.Verified, report.Counts, []string{"browser", "mobile", "nodes", "telegram", "proxies", "push", "wallet"}})
	return 0
}

func (m migration) valid() bool {
	if m.action == "key" {
		return m.output != "" && m.input == "" && m.key == "" && m.work == "" && !m.offline
	}
	if m.input == "" || m.key == "" {
		return false
	}
	switch m.action {
	case "seal":
		return m.output != "" && m.work == "" && !m.offline
	case "restore":
		return m.output != "" && m.work == "" && m.offline
	case "drill":
		return m.output == "" && !m.offline
	}
	return false
}

// SQLite URI query parameters are not accepted in the staging path.
// The caller supplies a trusted directory. All temporary outputs live beneath
// an owner-only directory, on the same filesystem as the final destination.
func (m migration) run(ctx context.Context) (DrillReport, error) {
	var empty DrillReport
	root := filepath.Dir(m.output)
	if m.action == "drill" {
		root = m.work
		if root == "" {
			root = filepath.Dir(m.input)
		}
	} else if _, err := os.Lstat(m.output); err == nil {
		return empty, os.ErrExist
	} else if !os.IsNotExist(err) {
		return empty, err
	}
	root, err := filepath.Abs(root)
	if err != nil || strings.ContainsAny(root, "?#") {
		return empty, ErrUnsafeArchiveEntry
	}
	tmp, err := os.MkdirTemp(root, ".hub-migrate-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(tmp)
	if m.action == "key" {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return empty, err
		}
		name := filepath.Join(tmp, "key")
		if err := os.WriteFile(name, []byte(base64.RawURLEncoding.EncodeToString(key[:])+"\n"), 0600); err != nil {
			return empty, err
		}
		return empty, publish(ctx, name, m.output)
	}
	secret, err := migrationSecret(m.key)
	if err != nil {
		return empty, errMigrationKey
	}
	encrypted := m.input
	if m.action == "seal" {
		encrypted = filepath.Join(tmp, "backup.age")
		if err := sealArchive(ctx, m.input, encrypted, secret); err != nil {
			return empty, err
		}
	}
	plain := filepath.Join(tmp, "archive.tgz")
	if err := decryptArchive(ctx, encrypted, plain, secret); err != nil {
		return empty, err
	}
	target := filepath.Join(tmp, "data")
	report, err := restoreDrill(ctx, plain, target, migrationSpace)
	if err != nil {
		return empty, err
	}
	if !report.Verified {
		return empty, ErrCorruptArchive
	}
	if err := prepareMigration(ctx, target); err != nil {
		return empty, err
	}
	switch m.action {
	case "seal":
		err = publish(ctx, encrypted, m.output)
	case "restore":
		err = publish(ctx, target, m.output)
	}
	return report, err
}

func publish(ctx context.Context, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
}

func migrationSpace(dir string, need int64) bool {
	var st unix.Statfs_t
	return need >= 0 && unix.Statfs(dir, &st) == nil && st.Bsize > 0 && st.Bavail > (uint64(need)+(512<<20))/uint64(st.Bsize)
}

func migrationSecret(name string) (string, error) {
	f, err := openRegular(name)
	if err != nil {
		return "", errMigrationKey
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || (info.Mode().Perm() != 0400 && info.Mode().Perm() != 0600) {
		return "", errMigrationKey
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1025))
	defer clear(raw)
	if err != nil || len(raw) > 1024 {
		return "", errMigrationKey
	}
	secret := strings.TrimSuffix(string(raw), "\n")
	if len(secret) < 20 || strings.ContainsAny(secret, "\r\n\x00") || strings.TrimSpace(secret) != secret {
		return "", errMigrationKey
	}
	return secret, nil
}

func sealArchive(ctx context.Context, input, output, secret string) error {
	info, err := os.Lstat(input)
	if err != nil {
		return err
	}
	if info.IsDir() {
		files, err := os.ReadDir(input)
		if err != nil {
			return err
		}
		var latest string
		for _, e := range files {
			if migrationArchive.MatchString(e.Name()) {
				latest = e.Name()
			}
		}
		if latest == "" {
			return ErrCorruptArchive
		}
		input = filepath.Join(input, latest)
	}
	in, err := openRegular(input)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err = in.Stat()
	if err != nil || !migrationSpace(filepath.Dir(output), info.Size()+info.Size()/1024+(1<<20)) {
		return ErrInsufficientSpace
	}
	recipient, err := age.NewScryptRecipient(secret)
	if err != nil {
		return err
	}
	recipient.SetWorkFactor(18)
	out, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	stream, err := age.Encrypt(out, recipient)
	if err != nil {
		return err
	}
	if _, err = io.Copy(stream, contextReader{ctx, in}); err != nil {
		return err
	}
	if err = stream.Close(); err != nil {
		return err
	}
	return out.Sync()
}

func decryptArchive(ctx context.Context, input, output, secret string) error {
	in, err := openRegular(input)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !migrationSpace(filepath.Dir(output), info.Size()) {
		return ErrInsufficientSpace
	}
	identity, err := age.NewScryptIdentity(secret)
	if err != nil {
		return err
	}
	identity.SetMaxWorkFactor(18)
	stream, err := age.Decrypt(contextReader{ctx, in}, identity)
	if err != nil {
		return errMigrationData
	}
	out, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	// Require authenticated EOF before passing *any* plaintext to tar or SQLite.
	if _, err = io.Copy(out, stream); err != nil {
		if errors.Is(err, unix.ENOSPC) {
			return ErrInsufficientSpace
		}
		return errMigrationData
	}
	return out.Close()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
