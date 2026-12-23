// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

const (
	apiHost    = "https://api.github.com"
	assetHost  = "https://github.com"
	userAgent  = "NasSimHub-updater"
	slowWindow = 30 * time.Second
	slowBytes  = 32 << 10 * 30
)

var errSlow = errors.New("download is too slow")

// Only GitHub's own hosts may answer. Nothing about this installation is sent.
func redirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || req.URL.Scheme != "https" || req.URL.User != nil {
		return errRelease
	}
	switch req.URL.Host {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		req.Header.Del("Referer")
		return nil
	}
	return errRelease
}

func (m *Manager) get(ctx context.Context, url string, offset int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return nil, err
	}
	want := http.StatusOK
	if offset > 0 {
		want = http.StatusPartialContent
	}
	if resp.StatusCode != want {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	return resp, nil
}

func (m *Manager) small(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	resp, err := m.get(ctx, url, 0)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errRelease
	}
	return data, err
}

func (m *Manager) list(ctx context.Context, p product) ([]githubRelease, error) {
	data, err := m.small(ctx, m.api+"/repos/"+p.repo+"/releases?per_page=30", 4<<20)
	if err != nil {
		return nil, err
	}
	var rows []githubRelease
	return rows, json.Unmarshal(data, &rows)
}

func (m *Manager) assetURL(p product, tag, name string) string {
	return m.assets + "/" + p.repo + "/releases/download/" + tag + "/" + name
}

// overHTTP continues an interrupted transfer. With impatient set it gives up on
// a crawling connection so that BitTorrent can take over.
func (m *Manager) overHTTP(ctx context.Context, p product, r *release, file *os.File, impatient bool, progress func(int64)) error {
	if err := file.Truncate(0); err != nil {
		return err
	}
	var at int64
	var last error
	for attempt := 0; attempt < 5 && at < r.Size; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(m.pause):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		before := at
		at, last = m.stream(ctx, m.assetURL(p, r.Tag, r.Name), at, r.Size, file, impatient, progress)
		if errors.Is(last, errSlow) || ctx.Err() != nil {
			return last
		}
		if at > before {
			attempt = 0
		}
	}
	if at != r.Size {
		return errors.Join(errRelease, last)
	}
	return nil
}

func (m *Manager) stream(ctx context.Context, url string, at, size int64, file *os.File, impatient bool, progress func(int64)) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// A silent connection is as useless as a closed one.
	stalled := time.AfterFunc(slowWindow, cancel)
	defer stalled.Stop()
	resp, err := m.get(ctx, url, at)
	if err != nil {
		return at, err
	}
	defer resp.Body.Close()
	buffer := make([]byte, 128<<10)
	mark, since := at, time.Now()
	for {
		n, err := resp.Body.Read(buffer)
		if n > 0 {
			stalled.Reset(slowWindow)
			if at+int64(n) > size {
				return at, errRelease
			}
			if _, e := file.WriteAt(buffer[:n], at); e != nil {
				return at, e
			}
			at += int64(n)
			progress(at)
		}
		if err == io.EOF {
			return at, nil
		}
		if err != nil {
			return at, err
		}
		if time.Since(since) > slowWindow {
			if impatient && at-mark < slowBytes {
				return at, errSlow
			}
			mark, since = at, time.Now()
		}
	}
}

// overBT gives up after three minutes without a new piece.
func (m *Manager) overBT(ctx context.Context, bt *btlite.Client, r *release, file *os.File, progress func(int64)) error {
	if err := file.Truncate(0); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(3*time.Minute, cancel)
	defer idle.Stop()
	return bt.Download(ctx, *r.Torrent, r.Size, file, m.hints, func(done, _ int64) {
		idle.Reset(3 * time.Minute)
		progress(done)
	})
}
