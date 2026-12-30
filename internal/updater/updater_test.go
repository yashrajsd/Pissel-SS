package updater

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVersions(t *testing.T) {
	for v, want := range map[string]bool{"v0.10.1": true, "0.2.1": true, "0.2.0": false, "0.1.10": false, "v0.3.0-rc": false, "../1.0.0": false, "vv1.2.3": false} {
		if newer(v, "0.2.0") != want {
			t.Error(v)
		}
	}
}
func TestStageAndInstall(t *testing.T) {
	for _, tamper := range []bool{false, true} {
		runs, stops, downloads := 0, 0, 0
		body := "test setup"
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			data := body
			if r.URL.String() == latest {
				data = fmt.Sprintf(`{"tag_name":"v0.2.1","assets":[{"name":"Pissel-Setup-x64.exe","size":%d,"digest":"sha256:%x","state":"uploaded"}]}`, len(body), sha256.Sum256([]byte(body)))
			} else if r.URL.String() == "https://github.com/"+repo+"/releases/download/v0.2.1/"+installer {
				downloads++
			} else {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
		})}
		m := Manager{ctx: context.Background(), dir: t.TempDir(), status: Status{Current: "0.2.0"}, client: client, notify: func(Status) {}, launch: func(string) error { runs++; return nil }, stop: func() { stops++ }}
		for i := 0; i < 2; i++ {
			phase, msg := m.check()
			if phase != "ready" {
				t.Fatal(phase, msg)
			}
			m.status.Phase = phase
		}
		if downloads != 1 {
			t.Fatal("redownload")
		}
		if tamper {
			if err := os.WriteFile(m.path(), []byte("fake setup"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		err := m.Install()
		if tamper && (err == nil || runs != 0 || stops != 0) {
			t.Fatal("launched changed installer")
		}
		if !tamper && (err != nil || runs != 1 || stops != 1) {
			t.Fatal("did not install")
		}
	}
}
func TestRejectBadDownloads(t *testing.T) {
	for _, body := range []string{"cut", "too long file", "changed"} {
		m := Manager{ctx: context.Background(), dir: t.TempDir(), notify: func(Status) {}, client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}}
		a := asset{Size: 7, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("correct")))}
		if m.download("https://github.com", m.path(), a) == nil {
			t.Fatal("accepted invalid payload")
		}
		if _, err := os.Stat(m.path()); !os.IsNotExist(err) {
			t.Fatal("partial staged")
		}
	}
	for _, host := range []string{"http://github.com", "https://other.invalid"} {
		r, _ := http.NewRequest("GET", host, nil)
		if redirect(r, nil) == nil {
			t.Fatal(host)
		}
	}
}
