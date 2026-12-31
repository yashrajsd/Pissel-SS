package ui

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/yashrajsd/pissel/internal/app"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestServer_AuthStateAndMCPLifecycle(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := app.DefaultConfig()
	cfg.MCP.Port = pickFreePort(t)
	svc := app.NewService(cfg, cfgPath, nil)

	fakeFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html><body>Pixel</body></html>")},
	}
	srv := NewServer(svc, fakeFS, nil)
	fullURL, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Stop(context.Background())
	defer svc.MCP().Stop(context.Background())

	base := strings.Split(fullURL, "/?")[0]

	// Unauthenticated API access must fail.
	resp, err := http.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// Authenticated state fetch succeeds.
	req, _ := http.NewRequest(http.MethodGet, base+"/api/state", nil)
	req.Header.Set("X-Pixel-Token", srv.Token())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", resp.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload["ocr_status"] != "ready" {
		t.Fatalf("expected ocr_status=ready, got %+v", payload["ocr_status"])
	}

	// Multiple desktop windows must share the first-open preference.
	for _, want := range []bool{true, false} {
		intro, _ := http.NewRequest(http.MethodPost, base+"/api/settings/explain-intro", nil)
		intro.Header.Set("X-Pixel-Token", srv.Token())
		result, err := http.DefaultClient.Do(intro)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Show bool `json:"show"`
		}
		err = json.NewDecoder(result.Body).Decode(&body)
		result.Body.Close()
		if err != nil || result.StatusCode != http.StatusOK || body.Show != want {
			t.Fatalf("intro response = %+v, want show=%v, error=%v", body, want, err)
		}
	}
	saved, err := app.LoadConfig(cfgPath)
	if err != nil || !saved.ExplainIntroSeen || saved.Explain.Enabled {
		t.Fatalf("intro did not persist independently of consent: %v", err)
	}

	// Start and stop MCP via GUI API endpoints.
	startReq, _ := http.NewRequest(http.MethodPost, base+"/api/mcp/start", nil)
	startReq.Header.Set("X-Pixel-Token", srv.Token())
	startResp, err := http.DefaultClient.Do(startReq)
	if err != nil {
		t.Fatal(err)
	}
	startResp.Body.Close()
	if startResp.StatusCode != http.StatusOK || svc.MCP().Status().State != "running" {
		t.Fatalf("expected MCP server running after /api/mcp/start, code=%d state=%s", startResp.StatusCode, svc.MCP().Status().State)
	}

	stopReq, _ := http.NewRequest(http.MethodPost, base+"/api/mcp/stop", nil)
	stopReq.Header.Set("X-Pixel-Token", srv.Token())
	stopResp, err := http.DefaultClient.Do(stopReq)
	if err != nil {
		t.Fatal(err)
	}
	stopResp.Body.Close()
	if stopResp.StatusCode != http.StatusOK || svc.MCP().Status().State != "stopped" {
		t.Fatalf("expected MCP server stopped after /api/mcp/stop, code=%d state=%s", stopResp.StatusCode, svc.MCP().Status().State)
	}

	// OCR state & model management endpoints work cleanly.
	ocrReq, _ := http.NewRequest(http.MethodGet, base+"/api/ocr/state", nil)
	ocrReq.Header.Set("X-Pixel-Token", srv.Token())
	ocrResp, err := http.DefaultClient.Do(ocrReq)
	if err != nil {
		t.Fatal(err)
	}
	defer ocrResp.Body.Close()
	if ocrResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/ocr/state, got %d", ocrResp.StatusCode)
	}
	var ocrState map[string]any
	if err := json.NewDecoder(ocrResp.Body).Decode(&ocrState); err != nil {
		t.Fatal(err)
	}
	if ocrState["dependency_plan"] == nil {
		t.Fatal("expected OCR dependency requirements in state")
	}

	cancelReq, _ := http.NewRequest(http.MethodPost, base+"/api/ocr/cancel", strings.NewReader(`{"engine":"paddle_ocr"}`))
	cancelReq.Header.Set("X-Pixel-Token", srv.Token())
	cancelReq.Header.Set("Content-Type", "application/json")
	cancelResp, err := http.DefaultClient.Do(cancelReq)
	if err != nil {
		t.Fatal(err)
	}
	cancelResp.Body.Close()
	if cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/ocr/cancel, got %d", cancelResp.StatusCode)
	}

	depsReq, _ := http.NewRequest(http.MethodPost, base+"/api/ocr/install-dependencies", strings.NewReader(`{"engine":"paddle_ocr","approved":false}`))
	depsReq.Header.Set("X-Pixel-Token", srv.Token())
	depsReq.Header.Set("Content-Type", "application/json")
	depsResp, err := http.DefaultClient.Do(depsReq)
	if err != nil {
		t.Fatal(err)
	}
	depsResp.Body.Close()
	if depsResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected dependency install without approval to be rejected, got %d", depsResp.StatusCode)
	}

	modelsReq, _ := http.NewRequest(http.MethodGet, base+"/api/ocr/models", nil)
	modelsReq.Header.Set("X-Pixel-Token", srv.Token())
	modelsResp, err := http.DefaultClient.Do(modelsReq)
	if err != nil {
		t.Fatal(err)
	}
	modelsResp.Body.Close()
	if modelsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/ocr/models, got %d", modelsResp.StatusCode)
	}
}

func TestCaptureThumbnail(t *testing.T) {
	src := image.NewRGBA(image.Rect(5, 6, 1925, 1086))
	src.Set(5, 6, color.White)
	thumb := captureThumbnail(src)
	if thumb.Bounds() != image.Rect(0, 0, 90, 64) {
		t.Fatal("wrong thumbnail size")
	}
	if r, _, _, _ := thumb.At(0, 0).RGBA(); r != 65535 {
		t.Fatal("missing image origin")
	}
}

func TestDebugCaptureRequiresConsent(t *testing.T) {
	cfg := app.DefaultConfig()
	cfg.Explain.Enabled = false
	svc := app.NewService(cfg, "", nil)
	srv := NewServer(svc, nil, nil)
	calls := 0
	srv.SetDebugHandler(func() bool { calls++; return true })
	check := func(token string, want int) {
		req := httptest.NewRequest("POST", "/api/debug", nil)
		req.Header.Set("X-Pixel-Token", token)
		reply := httptest.NewRecorder()
		srv.handleAPI(reply, req)
		if reply.Code != want {
			t.Fatal(reply.Code)
		}
	}
	check("", 401)
	check(srv.Token(), 403)
	cfg.Explain.Enabled = true
	cfg.Explain.Model = "test"
	cfg.Explain.Provider = "ollama"
	if err := svc.UpdateConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	check(srv.Token(), 202)
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestDashboardCommands(t *testing.T) {
	cfg := app.DefaultConfig()
	cfg.Explain.Enabled = false
	svc := app.NewService(cfg, "", nil)
	srv := NewServer(svc, nil, nil)
	called := ""
	srv.SetStudyHandler(func() bool { called = "study"; return true })
	srv.SetGuideHandler(func() bool { called = "guide"; return true })
	check := func(name, token string, want int, command string) {
		t.Helper()
		called = ""
		req := httptest.NewRequest("POST", "/api/"+name, nil)
		req.Header.Set("X-Pixel-Token", token)
		w := httptest.NewRecorder()
		srv.handleAPI(w, req)
		if w.Code != want || called != command {
			t.Fatal(name, w.Code, called)
		}
	}
	check("study", "", 401, "")
	check("guide", "", 401, "")
	check("study", srv.Token(), 202, "study")
	check("guide", srv.Token(), 403, "")
	cfg.Explain.Enabled = true
	cfg.Explain.Model = "mock"
	cfg.Explain.Provider = "ollama"
	if err := svc.UpdateConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	check("guide", srv.Token(), 202, "guide")
}
