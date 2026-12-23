package airsimgw

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// The app gives a control request about six seconds. One line that does
	// not answer, such as a stick out of Bluetooth range, must not use it up.
	lineReadTimeout = 3 * time.Second
	// How long a line that did not answer is left alone before the next try.
	lineRetryAfter = 10 * time.Second
	// How long a call is assumed to go on while its line cannot be read. Past
	// this its ownership lease has lapsed as well.
	lineCallGrace = time.Minute
)

type lineOutage struct {
	err   error
	until time.Time
}

type lineCall struct {
	lineID string
	seenAt time.Time
}

// noteCall remembers which line carries the call a pairing is shown, so that
// failing to read that line is not mistaken for the call having ended. An
// empty lineID means there is no call.
func (g *Gateway) noteCall(pairingID, lineID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if lineID == "" {
		delete(g.callLines, pairingID)
		return
	}
	g.callLines[pairingID] = lineCall{lineID: lineID, seenAt: g.now()}
}

func (g *Gateway) carriesCall(id Identity) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	call := g.callLines[id.PairingID]
	return call.lineID == id.LineID && g.now().Sub(call.seenAt) < lineCallGrace
}

func (g *Gateway) lineOutage(lineID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if outage := g.outages[lineID]; g.now().Before(outage.until) {
		return outage.err
	}
	return nil
}

func (g *Gateway) noteOutage(lineID string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		delete(g.outages, lineID)
		return
	}
	g.outages[lineID] = lineOutage{err: err, until: g.now().Add(lineRetryAfter)}
}

// lineRead is one line's answer; err is ErrUnavailable if it gave none.
type lineRead[T any] struct {
	id    Identity
	value T
	err   error
}

// readLines asks every line at once. A line that is unreachable is reported in
// its own entry as long as another one answered; lost lines are left out. Any
// other failure, or no answer at all, fails the whole read.
func readLines[T any](ctx context.Context, g *Gateway, ids []Identity, read func(context.Context, Identity) (T, error)) ([]lineRead[T], error) {
	results := make([]lineRead[T], len(ids))
	var group sync.WaitGroup
	for index, id := range ids {
		group.Add(1)
		go func() {
			defer group.Done()
			results[index] = readLine(ctx, g, id, len(ids) > 1, read)
		}()
	}
	group.Wait()
	out := results[:0]
	answered := false
	var failure error
	for _, result := range results {
		if result.err == nil {
			answered = true
		} else {
			if !errors.Is(result.err, ErrUnavailable) {
				return nil, result.err
			}
			if failure == nil {
				failure = result.err
			}
			if errors.Is(result.err, ErrLineLost) {
				continue
			}
		}
		out = append(out, result)
	}
	if !answered && failure != nil {
		return nil, failure
	}
	return out, nil
}

func readLine[T any](ctx context.Context, g *Gateway, id Identity, shared bool, read func(context.Context, Identity) (T, error)) lineRead[T] {
	result := lineRead[T]{id: id}
	if !shared {
		result.value, result.err = read(ctx, id)
		return result
	}
	// The line with the call is always asked: its answer decides whether the
	// call is still there.
	if !g.carriesCall(id) {
		if result.err = g.lineOutage(id.LineID); result.err != nil {
			return result
		}
	}
	lineCtx, cancel := context.WithTimeout(ctx, lineReadTimeout)
	defer cancel()
	result.value, result.err = read(lineCtx, id)
	if ctx.Err() != nil {
		// The app gave up; that says nothing about the line.
		if result.err != nil {
			result.err = ctx.Err()
		}
		return result
	}
	if result.err != nil && lineCtx.Err() != nil {
		result.err = ErrUnavailable
	}
	switch {
	case result.err == nil:
		g.noteOutage(id.LineID, nil)
	case errors.Is(result.err, ErrUnavailable) && !errors.Is(result.err, ErrLineLost):
		g.noteOutage(id.LineID, result.err)
	}
	return result
}

// lines reads the state of every usable line. A line that does not answer
// keeps what it last reported (nothing, if it never did) next to its error.
func (b scopedBackend) lines(ctx context.Context, base Identity) ([]lineRead[Line], error) {
	ids, err := b.identities(ctx, base)
	if err != nil {
		return nil, err
	}
	reads, err := readLines(ctx, b.gateway, ids, b.Backend.Line)
	if err != nil {
		return nil, err
	}
	b.gateway.mu.Lock()
	defer b.gateway.mu.Unlock()
	for index := range reads {
		if reads[index].err == nil {
			b.gateway.lastLines[reads[index].id.LineID] = reads[index].value
		} else {
			reads[index].value = b.gateway.lastLines[reads[index].id.LineID]
		}
	}
	return reads, nil
}

// primaryLine is the first line that answers, for the app's single-modem
// status views.
func (b scopedBackend) primaryLine(ctx context.Context, base Identity) (Line, error) {
	reads, err := b.lines(ctx, base)
	if err != nil {
		return Line{}, err
	}
	for _, read := range reads {
		if read.err == nil {
			return read.value, nil
		}
	}
	return Line{}, ErrUnavailable
}
