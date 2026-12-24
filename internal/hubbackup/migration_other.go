// SPDX-License-Identifier: AGPL-3.0-only
//go:build !linux

package hubbackup

import (
	"context"
	"fmt"
	"io"
)

func RunMigration(_ context.Context, _ []string, out io.Writer) int {
	fmt.Fprintln(out, "配置迁移仅支持 Linux。")
	return 1
}
