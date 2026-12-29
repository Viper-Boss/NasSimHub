// SPDX-License-Identifier: AGPL-3.0-only
//go:build !linux

package hubbackup

import (
	"context"
	"fmt"
	"io"
)

func RunStandby(_ context.Context, _ []string, out io.Writer) int {
	fmt.Fprintln(out, "双 NAS 离线同步仅支持 Linux。")
	return 1
}
