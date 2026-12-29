package ocr

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRangeResumeAndFallback(t *testing.T) {
	data := "abcdefghijklmnopqrstuvwxyz0123456789"
	for _, fallback := range []bool{false, true} {
		t.Run(fmt.Sprint(fallback), func(t *testing.T) {
			var active atomic.Int32
			all := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fallback {
					fmt.Fprint(w, data)
					return
				}
				w.Header().Set("ETag", `"weights"`)
				if r.Header.Get("If-Range") != "" {
					if r.Header.Get("Range") == "bytes=0-8" {
						t.Error("did not resume first range")
					}
					if active.Add(1) == 4 {
						close(all)
					}
					select {
					case <-all:
					case <-time.After(5 * time.Second):
						t.Error("ranges did not overlap")
					}
				}
				http.ServeContent(w, r, "weights", time.Time{}, strings.NewReader(data))
			}))
			defer server.Close()
			ins := NewInstaller(t.TempDir())
			art := ModelArtifact{URL: server.URL, Name: "weights", RelPath: "model.tar", SizeBytes: 9 << 20}
			dir := EngineDir(ins.BaseDir(), EnginePaddleOCR)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			part := dir + "/model.tar.part"
			if err := os.WriteFile(part+".etag", []byte(`"weights" 36 0`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(part+".0", []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
			path, err := ins.DownloadArtifact(context.Background(), EnginePaddleOCR, art)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != data {
				t.Fatal(string(got), err)
			}
			if !fallback && active.Load() != 4 {
				t.Fatal("expected four requests")
			}
			if _, err := os.Stat(part + ".0"); !os.IsNotExist(err) {
				t.Fatal("leftover segment")
			}
		})
	}
}

func TestDownloadRecoversRepeatedEOF(t *testing.T) {
	const data = "abcdefghijklmnopqrstuvwxyz0123456789"
	for _, parallel := range []bool{true, false} {
		t.Run(fmt.Sprint(parallel), func(t *testing.T) {
			var attempts atomic.Int32
			var healthy atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", `"test"`)
				var start int
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
				if r.Header.Get("Range") == "bytes=0-0" || start >= 9 {
					if start >= 9 {
						healthy.Add(1)
					}
					http.ServeContent(w, r, "test", time.Time{}, strings.NewReader(data))
					return
				}
				attempt := attempts.Add(1)
				if attempt == 1 {
					w.WriteHeader(503)
					return
				}
				if start != int(attempt-2)*3 {
					t.Errorf("attempt %d resumed at %d", attempt, start)
				}
				if attempt <= 3 {
					end := len(data)
					if parallel {
						end = 9
					}
					w.Header().Set("Content-Length", fmt.Sprint(end-start))
					if parallel || start > 0 {
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, len(data)))
						w.WriteHeader(206)
					}
					_, _ = io.WriteString(w, data[start:start+3])
					return
				}
				http.ServeContent(w, r, "test", time.Time{}, strings.NewReader(data))
			}))
			defer srv.Close()
			ins := NewInstaller(t.TempDir())
			art := ModelArtifact{URL: srv.URL, RelPath: "model.tar", Name: "test", SizeBytes: int64(len(data))}
			if parallel {
				art.SizeBytes = 9 << 20
			}
			path, err := ins.DownloadArtifact(context.Background(), EnginePaddleOCR, art)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != data || attempts.Load() != 4 {
				t.Fatalf("unexpected download %q %v (%d attempts)", got, err, attempts.Load())
			}
			if parallel && healthy.Load() != 3 {
				t.Fatalf("healthy ranges restarted: %d", healthy.Load())
			}
		})
	}
}

func TestRetryStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempts := 0
	err := retryTransfer(ctx, func() int64 { return 0 }, func() error { attempts++; return io.EOF }, cancel)
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("cancel: %v, attempts %d", err, attempts)
	}
}

func TestTruncatedArchiveReturnsToPartial(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/det.tar"
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	if err := tw.WriteHeader(&tar.Header{Name: "inference.pdiparams", Size: 512, Mode: 0600}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte("partial"))
	f.Close()
	err = extractModelArchive(path, dir+"/det")
	if !errors.Is(err, io.ErrUnexpectedEOF) || fileExists(path) || !fileExists(path+".part") || fileExists(dir+"/det/inference.pdiparams") {
		t.Fatalf("invalid archive recovery: %v", err)
	}
}
