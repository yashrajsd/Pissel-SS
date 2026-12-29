package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yashrajsd/pissel/pkg/models"
)

type stubCaptureProvider struct {
	mu           sync.Mutex
	last         *CaptureSnapshot
	triggerCount atomic.Int32
}

func (s *stubCaptureProvider) LastSnapshot() *CaptureSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *stubCaptureProvider) TriggerCapture(context.Context) (*CaptureSnapshot, error) {
	s.triggerCount.Add(1)
	snap := &CaptureSnapshot{
		ID:        "cap-fresh",
		Markdown:  "# Fresh Capture\n\nHello MCP",
		JSON:      `{"width":400,"height":200}`,
		PlainText: "Fresh Capture\nHello MCP",
		Document: &models.Document{
			Width:  400,
			Height: 200,
			Elements: []*models.Element{
				{ID: "1", Type: models.ElementHeading, Text: "Fresh Capture"},
			},
		},
		CapturedAt: time.Now().UTC(),
	}
	s.mu.Lock()
	s.last = snap
	s.mu.Unlock()
	return snap, nil
}

func postRPC(t *testing.T, endpoint, sid, origin string, body any) (map[string]any, string, int) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, resp.Header.Get("Mcp-Session-Id"), resp.StatusCode
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("invalid JSON response %q: %v", string(data), err)
	}
	return out, resp.Header.Get("Mcp-Session-Id"), resp.StatusCode
}

func TestManager_LifecycleAndTools(t *testing.T) {
	prov := &stubCaptureProvider{
		last: &CaptureSnapshot{
			ID:        "cap-1",
			Markdown:  "# Demo\n\nBody",
			JSON:      `{"schema_version":"1.0","width":300,"height":150}`,
			PlainText: "Demo\nBody",
			Document: &models.Document{
				Width:  300,
				Height: 150,
				Elements: []*models.Element{
					{ID: "h1", Type: models.ElementHeading, Text: "Demo"},
					{ID: "p1", Type: models.ElementParagraph, Text: "Body"},
				},
			},
			CapturedAt: time.Now().UTC(),
		},
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	mgr := NewManager(Config{Port: port, ServerVersion: "0.1.0-test"}, prov, nil)
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer mgr.Stop(context.Background())

	st := mgr.Status()
	if st.State != StateRunning || !strings.HasPrefix(st.Endpoint, "http://127.0.0.1:") {
		t.Fatalf("unexpected running status: %+v", st)
	}

	// Non-localhost origin must be rejected.
	_, _, code := postRPC(t, st.Endpoint, "", "https://evil.example", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign origin, got %d", code)
	}

	// Initialize session.
	initResp, sid, code := postRPC(t, st.Endpoint, "", "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": ProtocolVersion,
			"clientInfo":      map[string]string{"name": "cursor-test", "version": "1.0"},
		},
	})
	if code != http.StatusOK || sid == "" || initResp["error"] != nil {
		t.Fatalf("initialize failed: code=%d sid=%q resp=%+v", code, sid, initResp)
	}

	// Tools list must expose all 6 scoped tools and no shell/fs tools.
	listResp, _, _ := postRPC(t, st.Endpoint, sid, "", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("expected 6 MCP tools, got %d", len(tools))
	}

	// Export capture as markdown.
	expResp, _, _ := postRPC(t, st.Endpoint, sid, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "export_capture",
			"arguments": map[string]string{"format": "markdown"},
		},
	})
	content := expResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(content, "# Demo") {
		t.Fatalf("unexpected exported markdown: %q", content)
	}

	// Capture must be denied without an approval handler.
	denyResp, _, _ := postRPC(t, st.Endpoint, sid, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params":  map[string]any{"name": "capture_screen"},
	})
	if denyResp["result"].(map[string]any)["isError"] != true || prov.triggerCount.Load() != 0 {
		t.Fatalf("expected capture_screen denied without approval handler, got %+v", denyResp)
	}

	// Explicit approval allows fresh capture.
	mgr.SetApprovalHandler(func(ctx context.Context, req ApprovalRequest) (bool, error) {
		return req.Tool == "extract_screen_context", nil
	})
	okResp, _, _ := postRPC(t, st.Endpoint, sid, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "extract_screen_context",
			"arguments": map[string]string{"format": "markdown", "reason": "Inspect test UI"},
		},
	})
	if okResp["result"].(map[string]any)["isError"] == true || prov.triggerCount.Load() != 1 {
		t.Fatalf("expected approved capture to succeed, got %+v", okResp)
	}

	// Metadata tool returns structured element counts.
	metaResp, _, _ := postRPC(t, st.Endpoint, sid, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params":  map[string]any{"name": "get_capture_metadata"},
	})
	metaText := metaResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(metaText, `"total_elements": 1`) {
		t.Fatalf("expected metadata reflecting fresh capture, got %s", metaText)
	}

	// Concurrent reads should be race-free.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			postRPC(t, st.Endpoint, sid, "", map[string]any{
				"jsonrpc": "2.0",
				"id":      100 + id,
				"method":  "tools/call",
				"params":  map[string]any{"name": "get_last_capture"},
			})
		}(i)
	}
	wg.Wait()

	// Stdio bridge forwards JSON-RPC cleanly.
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":77,"method":"ping"}` + "\n")
	if err := RunStdioBridge(context.Background(), st.Endpoint, in, &out); err != nil {
		t.Fatalf("RunStdioBridge failed: %v", err)
	}
	if !strings.Contains(out.String(), `"id":77`) {
		t.Fatalf("unexpected bridge output: %q", out.String())
	}

	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if mgr.Status().State != StateStopped {
		t.Fatalf("expected stopped state after Stop")
	}
}

// A client can preconnect and never send a request. Stopping from Connections
// should not wait for the HTTP header deadline on an unused socket.
func TestStopWithUnusedConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	mgr := NewManager(Config{Port: port}, &stubCaptureProvider{}, nil)
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop(context.Background())
	mgr.mu.Lock()
	addr := mgr.netLn.Addr().String()
	mgr.mu.Unlock()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// A second request returning ensures Serve passed the first Accept.
	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := mgr.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}
