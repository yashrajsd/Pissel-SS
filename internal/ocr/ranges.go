package ocr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const rangeCount = 4

var errRangeUnsupported = errors.New("range download unavailable")

func rangePath(part string, i int) string { return fmt.Sprintf("%s.%d", part, i) }
func clearRanges(part string) {
	for i := 0; i < rangeCount; i++ {
		_ = os.Remove(rangePath(part, i))
	}
	_ = os.Remove(part + ".etag")
}

// Probe for a strong validator before combining independent responses. Leave
// the original sequential prefix intact until every range has completed.
func (ins *Installer) parallelRanges(ctx context.Context, art ModelArtifact, part string, offset int64, report func(int64, int64, int64)) (bool, int64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", art.URL, nil)
	if err != nil {
		return false, offset, err
	}
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("Accept-Encoding", "identity")
	var resp *http.Response
	err = retryTransfer(ctx, func() int64 { return offset }, func() error {
		var e error
		resp, e = ins.client.Do(req)
		if e != nil {
			return e
		}
		if temporaryStatus(resp.StatusCode) {
			resp.Body.Close()
			return temporaryHTTPError(resp.StatusCode)
		}
		return nil
	}, nil)
	if err != nil {
		return false, offset, err
	}
	tag := resp.Header.Get("ETag")
	var total int64
	_, parse := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes 0-0/%d", &total)
	resp.Body.Close()
	if resp.StatusCode != 206 || parse != nil || !strings.HasPrefix(tag, `"`) || !strings.HasSuffix(tag, `"`) || total-offset < rangeCount {
		return false, offset, nil
	}
	key := fmt.Sprintf("%s %d %d", tag, total, offset)
	saved, _ := os.ReadFile(part + ".etag")
	if string(saved) != key {
		clearRanges(part)
		for i := 0; i < rangeCount; i++ {
			if _, err := os.Stat(rangePath(part, i)); !os.IsNotExist(err) {
				return false, offset, nil
			}
		}
		if err := os.WriteFile(part+".etag", []byte(key), 0600); err != nil {
			return false, offset, err
		}
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	var done atomic.Int64
	done.Store(offset)
	var sizes [rangeCount]int64
	for i := range sizes {
		if st, err := os.Stat(rangePath(part, i)); err == nil {
			sizes[i] = st.Size()
			done.Add(st.Size())
		}
	}
	initial := done.Load()
	start := time.Now()
	var wg sync.WaitGroup
	var firstErr error
	var once sync.Once
	for i, n := range sizes {
		lo := offset + (total-offset)*int64(i)/rangeCount
		hi := offset + (total-offset)*int64(i+1)/rangeCount
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := ins.fetchRange(work, req, rangePath(part, i), tag, lo+n, hi, total, &done)
			if err != nil {
				once.Do(func() { firstErr = err; cancel() })
			}
		}()
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			n := done.Load()
			report(n, total, int64(float64(n-initial)/time.Since(start).Seconds()))
		case <-finished:
			if ctx.Err() != nil {
				return false, offset, ctx.Err()
			}
			if errors.Is(firstErr, errRangeUnsupported) {
				clearRanges(part)
				return false, offset, nil
			}
			if firstErr != nil {
				return false, offset, firstErr
			}
			if done.Load() != total {
				return false, offset, io.ErrUnexpectedEOF
			}
			err := mergeRanges(part, offset, total)
			if err != nil {
				return false, offset, err
			}
			clearRanges(part)
			return true, total, nil
		}
	}
}

type temporaryHTTPError int

func (e temporaryHTTPError) Error() string { return fmt.Sprintf("server returned HTTP %d", int(e)) }
func temporaryStatus(status int) bool {
	return status == 408 || status == 429 || status == 500 || status == 502 || status == 503 || status == 504
}

// Retry interrupted reads independently. A substantial advance resets the
// backoff, while repeated failures at the same offset have a fixed limit.
func retryTransfer(ctx context.Context, position func() int64, attempt func() error, waiting func()) error {
	var stalled int
	best := position()
	for tries := 0; ; tries++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := attempt()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		var status temporaryHTTPError
		var network net.Error
		var op *net.OpError
		interrupted := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		transient := errors.As(err, &status) || errors.As(err, &op) || (errors.As(err, &network) && network.Timeout())
		if !interrupted && !transient {
			return err
		}
		if n := position(); n-best >= 256<<10 {
			best = n
			stalled = 0
		}
		if stalled >= 6 || tries >= 64 {
			return fmt.Errorf("connection interrupted after %d attempts, progress saved for retry: %w", tries+1, err)
		}
		if waiting != nil {
			waiting()
		}
		delay := min(250*time.Millisecond<<stalled, 6*time.Second)
		stalled++
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (ins *Installer) fetchRange(ctx context.Context, base *http.Request, path, tag string, lo, hi, total int64, done *atomic.Int64) error {
	if lo > hi {
		return errRangeUnsupported
	}
	for lo < hi {
		// Limit the duration of individual connections on slow model servers.
		end := min(hi, lo+(2<<20))
		err := retryTransfer(ctx, func() int64 { return lo }, func() error {
			n, err := ins.readRange(ctx, base, path, tag, lo, end, total, done)
			lo += n
			return err
		}, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

func (ins *Installer) readRange(ctx context.Context, base *http.Request, path, tag string, lo, hi, total int64, done *atomic.Int64) (int64, error) {
	start := lo
	req := base.Clone(ctx)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", lo, hi-1))
	req.Header.Set("If-Range", tag)
	resp, err := ins.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if temporaryStatus(resp.StatusCode) {
		return 0, temporaryHTTPError(resp.StatusCode)
	}
	if resp.StatusCode != 206 || resp.Header.Get("ETag") != tag || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", lo, hi-1, total) {
		return 0, errRangeUnsupported
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, err
	}
	buf := make([]byte, 128<<10)
	for lo < hi {
		n, readErr := io.ReadFull(resp.Body, buf[:min(int64(len(buf)), hi-lo)])
		if n > 0 {
			if _, err = f.Write(buf[:n]); err != nil {
				break
			}
			done.Add(int64(n))
			lo += int64(n)
		}
		if readErr != nil {
			err = readErr
			break
		}
	}
	return lo - start, errors.Join(err, f.Close())
}

func mergeRanges(part string, offset, total int64) (err error) {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Truncate(part, offset)
		}
	}()
	written := offset
	for i := 0; i < rangeCount; i++ {
		src, e := os.Open(rangePath(part, i))
		if e != nil {
			return e
		}
		n, e := io.Copy(f, src)
		src.Close()
		if e != nil {
			return e
		}
		written += n
	}
	if written != total {
		return io.ErrUnexpectedEOF
	}
	return nil
}
