package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/platform/database"
)

// Other writers, such as a delivery being recorded, must only delay a hardware
// record. They must never make it fail.
func TestHardwareSequenceWaitsForOtherWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{TargetPath: filepath.Join(t.TempDir(), "modemdeck.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const writers, each = 4, 50
	var group sync.WaitGroup
	for range writers {
		group.Go(func() {
			for range each {
				transaction, err := db.BeginTx(ctx, nil)
				if err != nil {
					t.Error(err)
					return
				}
				if _, err = nextHardwareSequence(ctx, transaction); err == nil {
					err = transaction.Commit()
				}
				_ = transaction.Rollback()
				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	group.Wait()
	var sequence int
	if err := db.QueryRow("SELECT sequence FROM modemdeck_hardware_sync").Scan(&sequence); err != nil || sequence != writers*each {
		t.Fatalf("sequence = %d, %v", sequence, err)
	}
}
