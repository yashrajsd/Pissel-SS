package integration

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/internal/mcp"
)

func TestBuildMergePreview_PreservesExistingAndRefusesCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mcp.json")
	existing := `{"servers":{"other-tool":{"type":"http","url":"http://127.0.0.1:9999/mcp"}},"unrelated":true}`
	if err := os.WriteFile(cfgPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	spec := clientSpec{
		id:        ClientVSCode,
		name:      "VS Code",
		configKey: "servers",
		entryFn: func(endpoint string) map[string]any {
			return map[string]any{"type": "http", "url": endpoint}
		},
	}

	preview, err := buildMergePreview(spec, cfgPath, "http://127.0.0.1:43817/mcp")
	if err != nil {
		t.Fatalf("buildMergePreview failed: %v", err)
	}
	if !preview.Exists {
		t.Fatalf("expected Exists=true")
	}
	var merged map[string]any
	if err := json.Unmarshal([]byte(preview.ProposedJSON), &merged); err != nil {
		t.Fatalf("proposed JSON invalid: %v", err)
	}
	if merged["unrelated"] != true {
		t.Fatalf("unrelated key was lost during merge")
	}
	servers := merged["servers"].(map[string]any)
	if _, ok := servers["other-tool"]; !ok {
		t.Fatalf("existing MCP server entry was overwritten")
	}
	if _, ok := servers[ServerKey]; !ok {
		t.Fatalf("expected %s to be added", ServerKey)
	}

	// Refuse corrupt existing JSON rather than clobbering user data.
	badPath := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(badPath, []byte("{not valid json"), 0o600)
	if _, err := buildMergePreview(spec, badPath, "http://127.0.0.1:43817/mcp"); err == nil {
		t.Fatalf("expected error on invalid existing JSON")
	}
}

func TestManager_ApplyDisconnectAndLiveVerify(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mcp.json")
	_ = os.WriteFile(cfgPath, []byte(`{"mcpServers":{"keep-me":{"url":"http://127.0.0.1:1234"}}}`), 0o600)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	mcpMgr := mcp.NewManager(mcp.Config{Port: freePort}, nil, nil)
	mgr := NewManager(mcpMgr)
	mgr.specs = []clientSpec{
		{
			id:         ClientCursor,
			name:       "Cursor",
			configKey:  "mcpServers",
			transport:  "streamable-http",
			autoConfig: true,
			detectFn:   func() bool { return true },
			configPath: func() string { return cfgPath },
			entryFn: func(endpoint string) map[string]any {
				return map[string]any{"url": endpoint}
			},
		},
	}

	// Before server starts, verification must fail honestly.
	unverified := mgr.TestConnection(context.Background(), ClientCursor)
	if unverified.OK {
		t.Fatalf("expected TestConnection to fail when MCP server is stopped")
	}

	if err := mcpMgr.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer mcpMgr.Stop(context.Background())

	port := mcpMgr.Status().Port
	if _, err := mgr.ApplyConfig(ClientCursor, port); err != nil {
		t.Fatalf("ApplyConfig failed: %v", err)
	}
	if !isConfiguredInFile(cfgPath, "mcpServers") {
		t.Fatalf("expected config file to contain %s", ServerKey)
	}

	verified := mgr.TestConnection(context.Background(), ClientCursor)
	if !verified.OK || verified.ToolCount != 6 {
		t.Fatalf("expected live verification to pass with 6 tools, got %+v", verified)
	}

	list := mgr.List()
	if !list[0].Installed || !list[0].Configured || !list[0].Verified {
		t.Fatalf("unexpected status flags: %+v", list[0])
	}

	// Disconnect removes only pixel-to-structure while keeping keep-me.
	if err := mgr.Disconnect(ClientCursor); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), ServerKey) || !strings.Contains(string(raw), "keep-me") {
		t.Fatalf("disconnect corrupted config: %s", string(raw))
	}
}
