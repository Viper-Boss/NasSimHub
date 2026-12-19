package store

import (
	"context"
	"fmt"
)

// SnapshotTo asks SQLite for a single consistent snapshot, including committed
// rows that are still in the WAL. The caller supplies a new private temp path.
func (s *Store) SnapshotTo(ctx context.Context, path string) (int64, error) {
	var pages, size int64
	if e := s.database.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); e != nil {
		return 0, e
	}
	if e := s.database.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); e != nil {
		return 0, e
	}
	if pages < 0 || size < 512 || size > 65536 {
		return 0, fmt.Errorf("invalid page metadata")
	}
	if path == "" {
		return pages * size, nil
	}
	_, e := s.database.ExecContext(ctx, "VACUUM INTO ?", path)
	return pages * size, e
}
