// Package outbox holds what the delivery runtimes share.
package outbox

import (
	"context"
	"time"
)

// Follow turns events into wake-ups. The database outbox is the source of
// truth, so a dropped event costs at most one sweep interval.
func Follow[Event any](
	ctx context.Context,
	wake chan<- struct{},
	subscribe func() (<-chan Event, func()),
) {
	for ctx.Err() == nil {
		events, cancel := subscribe()
		for open := true; open; {
			select {
			case <-ctx.Done():
				cancel()
				return
			case _, open = <-events:
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
		cancel()
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}
