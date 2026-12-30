// Package updater stages a verified, stable Windows installer from Pissel's
// public GitHub releases. No URLs or executable arguments come from the UI.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const repo = "yashrajsd/Pissel-SS"
const latest = "https://api.github.com/repos/" + repo + "/releases/latest"
const installer = "Pissel-Setup-x64.exe"
const maxSize = 512 << 20

var semver = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func newer(tag, current string) bool {
	a, b := semver.FindStringSubmatch(tag), semver.FindStringSubmatch(current)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

type asset struct {
	Name, Digest, State string
	Size                int64
}
type release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []asset
}
type Status struct {
	Current, Latest, Phase, Message string
	Percent                         int
	Automatic                       bool
}
type Manager struct {
	mu     sync.Mutex
	status Status
	dir    string
	ctx    context.Context
	client *http.Client
	notify func(Status)
	stop   func()
	target asset
	launch func(string) error
}

func redirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 5 || u.Scheme != "https" || u.User != nil || (u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com" && u.Host != "github.com") {
		return errors.New("unexpected release redirect")
	}
	return nil
}
func New(ctx context.Context, current string, notify func(Status), stop func()) *Manager {
	m := &Manager{ctx: ctx, status: Status{Current: current, Phase: "idle"}, client: &http.Client{CheckRedirect: redirect}, notify: notify, stop: stop}
	root, err := os.UserCacheDir()
	exe, e := os.Executable()
	if err != nil || e != nil || !strings.EqualFold(filepath.Base(exe), "Pixel.exe") {
		m.status.Phase = "portable"
		return m
	}
	dir := filepath.Dir(exe)
	if _, err = os.Stat(filepath.Join(dir, "unins000.dat")); err != nil {
		m.status.Phase = "portable"
		return m
	}
	m.dir = filepath.Join(root, "Pissel", "Updates")
	if os.MkdirAll(m.dir, 0700) != nil {
		m.status.Phase = "unavailable"
		return m
	}
	_, err = os.Stat(filepath.Join(m.dir, "disabled"))
	m.status.Automatic = os.IsNotExist(err)
	m.launch = func(path string) error {
		cmd := exec.Command(path, "/SILENT", "/NORESTART", "/NOCLOSEAPPLICATIONS", "/DIR="+dir, fmt.Sprintf("/PISSELPID=%d", os.Getpid()))
		return cmd.Start()
	}
	// Clean up a successfully applied installer on the next launch.
	os.Remove(filepath.Join(m.dir, "setup-"+current+".exe"))
	return m
}
func (m *Manager) Status() Status { m.mu.Lock(); defer m.mu.Unlock(); return m.status }
func (m *Manager) publish()       { m.notify(m.Status()) }
func (m *Manager) Run() {
	if m.launch == nil {
		return
	}
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-timer.C:
			if m.Status().Automatic {
				m.Check()
			}
			timer.Reset(12 * time.Hour)
		}
	}
}
func (m *Manager) Automatic(on bool) error {
	if m.launch == nil {
		return errors.New("install Pissel first")
	}
	path := filepath.Join(m.dir, "disabled")
	var err error
	if on {
		err = os.Remove(path)
		if os.IsNotExist(err) {
			err = nil
		}
	} else {
		err = os.WriteFile(path, nil, 0600)
	}
	if err != nil {
		return errors.New("could not save update preferences")
	}
	m.mu.Lock()
	m.status.Automatic = on
	m.mu.Unlock()
	m.publish()
	if on {
		m.Check()
	}
	return nil
}
func (m *Manager) Check() {
	m.mu.Lock()
	switch m.status.Phase {
	case "checking", "downloading", "installing", "ready", "portable", "unavailable":
		m.mu.Unlock()
		return
	}
	m.status.Phase = "checking"
	m.status.Message = ""
	m.status.Percent = 0
	m.status.Latest = ""
	m.mu.Unlock()
	m.publish()
	go func() {
		phase, msg := m.check()
		m.mu.Lock()
		m.status.Phase = phase
		m.status.Message = msg
		m.mu.Unlock()
		m.publish()
	}()
}
func (m *Manager) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Pissel-Updater")
	return m.client.Do(req)
}
func (m *Manager) check() (string, string) {
	ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
	defer cancel()
	res, err := m.get(ctx, latest)
	if err != nil {
		return "error", "Cannot reach GitHub. Try again later."
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return "idle", "No public release available yet."
	}
	if res.StatusCode != 200 {
		return "error", fmt.Sprintf("GitHub returned %d. Try again later.", res.StatusCode)
	}
	var rel release
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&rel) != nil || rel.Draft || rel.Prerelease || !semver.MatchString(rel.Tag) {
		return "error", "No valid stable release found."
	}
	if !newer(rel.Tag, m.Status().Current) {
		return "current", "Up to date"
	}
	var a asset
	for _, candidate := range rel.Assets {
		if candidate.Name == installer {
			a = candidate
			break
		}
	}
	sha, ok := strings.CutPrefix(a.Digest, "sha256:")
	digest, err := hex.DecodeString(sha)
	if a.State != "uploaded" || !ok || err != nil || len(digest) != sha256.Size || a.Size <= 0 || a.Size > maxSize {
		return "error", "Release is missing a verifiable Windows installer."
	}
	m.mu.Lock()
	m.status.Latest = strings.TrimPrefix(rel.Tag, "v")
	m.target = a
	m.status.Phase = "downloading"
	m.mu.Unlock()
	m.publish()
	path := m.path()
	if !verify(path, a) {
		url := "https://github.com/" + repo + "/releases/download/" + rel.Tag + "/" + installer
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-m.ctx.Done():
					return "error", "Download cancelled."
				case <-time.After(time.Duration(attempt) * 2 * time.Second):
				}
			}
			if m.download(url, path, a) == nil {
				return "ready", ""
			}
		}
		return "error", "Download or verification failed. Try again."
	}
	return "ready", ""
}
func (m *Manager) path() string { return filepath.Join(m.dir, "setup-"+m.Status().Latest+".exe") }
func verify(path string, a asset) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, a.Size+1))
	return err == nil && n == a.Size && "sha256:"+hex.EncodeToString(h.Sum(nil)) == a.Digest
}
func (m *Manager) download(url, path string, a asset) error {
	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Minute)
	defer cancel()
	res, err := m.get(ctx, url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("release unavailable")
	}
	f, err := os.CreateTemp(m.dir, "download-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	src := io.LimitReader(res.Body, a.Size+1)
	var total int64
	for {
		n, err := io.CopyN(io.MultiWriter(f, h), src, 1<<20)
		total += n
		percent := int(total * 100 / a.Size)
		if percent != m.Status().Percent {
			m.mu.Lock()
			m.status.Percent = min(100, percent)
			m.mu.Unlock()
			m.publish()
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if total != a.Size || "sha256:"+hex.EncodeToString(h.Sum(nil)) != a.Digest {
		return errors.New("checksum mismatch")
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (m *Manager) Install() error {
	m.mu.Lock()
	if m.status.Phase != "ready" {
		m.mu.Unlock()
		return errors.New("no verified update is ready")
	}
	m.status.Phase = "installing"
	a := m.target
	m.mu.Unlock()
	m.publish()
	path := m.path()
	if !verify(path, a) || m.launch(path) != nil {
		m.mu.Lock()
		m.status.Phase = "error"
		m.status.Message = "Could not verify or launch the installer."
		m.mu.Unlock()
		m.publish()
		return errors.New("could not start update")
	}
	m.stop()
	return nil
}
