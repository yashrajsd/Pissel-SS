package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/mcp"
)

// ServerKey is the identifier written into IDE MCP configuration files.
const ServerKey = "pixel-to-structure"

// ClientID identifies a supported MCP integration target.
type ClientID string

const (
	ClientVSCode     ClientID = "vscode"
	ClientClaudeCode ClientID = "claude_code"
	ClientCursor     ClientID = "cursor"
	ClientOther      ClientID = "other"
)

// ClientStatus accurately separates installation, configuration, live connection, and verification.
type ClientStatus struct {
	ID               ClientID   `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	ConfigPath       string     `json:"config_path,omitempty"`
	ConfigKey        string     `json:"config_key,omitempty"`
	Transport        string     `json:"transport"`
	AutoConfigurable bool       `json:"auto_configurable"`
	Installed        bool       `json:"installed"`
	Configured       bool       `json:"configured"`
	Connected        bool       `json:"connected"`
	Verified         bool       `json:"verified"`
	LastConnection   *time.Time `json:"last_connection,omitempty"`
	LastVerified     *time.Time `json:"last_verified,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
	Snippet          string     `json:"snippet"`
	Notes            string     `json:"notes,omitempty"`
}

// ConfigPreview shows the exact configuration change before any file is modified.
type ConfigPreview struct {
	ClientID     ClientID `json:"client_id"`
	ClientName   string   `json:"client_name"`
	Path         string   `json:"path"`
	Exists       bool     `json:"exists"`
	CurrentJSON  string   `json:"current_json"`
	ProposedJSON string   `json:"proposed_json"`
	Summary      string   `json:"summary"`
}

// TestResult reports the outcome of a live MCP verification probe.
type TestResult struct {
	ClientID   ClientID  `json:"client_id"`
	OK         bool      `json:"ok"`
	Endpoint   string    `json:"endpoint"`
	ToolCount  int       `json:"tool_count"`
	Tools      []string  `json:"tools,omitempty"`
	LatencyMs  int64     `json:"latency_ms"`
	Message    string    `json:"message"`
	VerifiedAt time.Time `json:"verified_at"`
}

type clientSpec struct {
	id          ClientID
	name        string
	description string
	configKey   string // "servers" for VS Code, "mcpServers" for Claude Code / Cursor
	transport   string
	autoConfig  bool
	notes       string
	detectFn    func() bool
	configPath  func() string
	entryFn     func(endpoint string) map[string]any
}

type verifyState struct {
	verified     bool
	lastVerified *time.Time
	lastError    string
}

// Manager detects supported IDEs, safely merges MCP config files with preview/confirmation,
// and executes live verification probes against the local MCP server.
type Manager struct {
	mu      sync.RWMutex
	specs   []clientSpec
	mcpMgr  *mcp.Manager
	states  map[ClientID]verifyState
	exePath string
}

// NewManager constructs an IDE integration manager backed by mcpMgr.
func NewManager(mcpMgr *mcp.Manager) *Manager {
	exe, _ := os.Executable()
	m := &Manager{
		mcpMgr:  mcpMgr,
		states:  make(map[ClientID]verifyState),
		exePath: exe,
	}
	m.specs = defaultSpecs(m)
	return m
}

// SetExecutablePath overrides the binary path used when generating stdio bridge snippets.
func (m *Manager) SetExecutablePath(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.exePath = path
}

// List returns honest status cards for all supported integration targets.
func (m *Manager) List() []ClientStatus {
	mcpStatus := m.mcpMgr.Status()
	endpoint := mcpStatus.Endpoint
	if endpoint == "" {
		endpoint = fmt.Sprintf("http://127.0.0.1:%d/mcp", mcp.DefaultPort)
	}

	m.mu.RLock()
	states := make(map[ClientID]verifyState, len(m.states))
	for k, v := range m.states {
		states[k] = v
	}
	m.mu.RUnlock()

	out := make([]ClientStatus, 0, len(m.specs))
	for _, spec := range m.specs {
		cfgPath := ""
		if spec.configPath != nil {
			cfgPath = spec.configPath()
		}
		installed := false
		if spec.detectFn != nil {
			installed = spec.detectFn()
		}
		configured := false
		if cfgPath != "" && spec.configKey != "" {
			configured = isConfiguredInFile(cfgPath, spec.configKey)
		}

		connected, lastConn := matchConnectedClient(spec.id, mcpStatus.Clients)
		if mcpStatus.State != mcp.StateRunning {
			connected = false
		}
		vs := states[spec.id]

		snippet := buildSnippet(spec, endpoint)
		out = append(out, ClientStatus{
			ID:               spec.id,
			Name:             spec.name,
			Description:      spec.description,
			ConfigPath:       cfgPath,
			ConfigKey:        spec.configKey,
			Transport:        spec.transport,
			AutoConfigurable: spec.autoConfig,
			Installed:        installed,
			Configured:       configured,
			Connected:        connected,
			Verified:         vs.verified && mcpStatus.State == mcp.StateRunning,
			LastConnection:   lastConn,
			LastVerified:     vs.lastVerified,
			LastError:        vs.lastError,
			Snippet:          snippet,
			Notes:            spec.notes,
		})
	}
	return out
}

// PreviewConfig builds a safe JSON merge preview for clientID without writing any files.
func (m *Manager) PreviewConfig(id ClientID, port int) (*ConfigPreview, error) {
	spec, ok := m.findSpec(id)
	if !ok {
		return nil, fmt.Errorf("unknown integration %q", id)
	}
	if !spec.autoConfig || spec.configPath == nil {
		return nil, fmt.Errorf("%s uses manual snippet configuration", spec.name)
	}
	path := spec.configPath()
	if path == "" {
		return nil, fmt.Errorf("could not resolve configuration file path for %s", spec.name)
	}
	if port <= 0 {
		port = m.mcpMgr.Status().Port
		if port <= 0 {
			port = mcp.DefaultPort
		}
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
	return buildMergePreview(spec, path, endpoint)
}

// ApplyConfig safely merges the pixel-to-structure MCP entry into clientID's config file.
func (m *Manager) ApplyConfig(id ClientID, port int) (*ConfigPreview, error) {
	preview, err := m.PreviewConfig(id, port)
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(preview.Path, []byte(preview.ProposedJSON+"\n")); err != nil {
		return nil, fmt.Errorf("write %s: %w", preview.Path, err)
	}
	return preview, nil
}

// Disconnect removes only the pixel-to-structure entry from clientID's config file,
// preserving all unrelated configuration keys and other MCP servers.
func (m *Manager) Disconnect(id ClientID) error {
	spec, ok := m.findSpec(id)
	if !ok {
		return fmt.Errorf("unknown integration %q", id)
	}
	if !spec.autoConfig || spec.configPath == nil {
		return nil
	}
	path := spec.configPath()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("cannot safely parse existing JSON in %s: %w", path, err)
	}
	if section, ok := root[spec.configKey].(map[string]any); ok {
		delete(section, ServerKey)
		root[spec.configKey] = section
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(path, append(out, '\n')); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.states, id)
	m.mu.Unlock()
	return nil
}

// TestConnection performs a real JSON-RPC initialize + tools/list check against the running
// local MCP server and records verification status accurately.
func (m *Manager) TestConnection(ctx context.Context, id ClientID) TestResult {
	now := time.Now().UTC()
	st := m.mcpMgr.Status()
	res := TestResult{
		ClientID:   id,
		Endpoint:   st.Endpoint,
		VerifiedAt: now,
	}
	if st.State != mcp.StateRunning {
		res.Message = "Local MCP server is not running. Enable AI Integration first."
		m.setVerify(id, false, nil, res.Message)
		return res
	}

	start := time.Now()
	client := &http.Client{Timeout: 5 * time.Second}

	initBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcp.ProtocolVersion,
			"clientInfo": map[string]string{
				"name":    "pixel-verify-" + string(id),
				"version": "0.1.0",
			},
			"capabilities": map[string]any{},
		},
	}
	sid, err := doMCPProbe(ctx, client, st.Endpoint, "", initBody, nil)
	if err != nil {
		res.Message = "initialize failed: " + err.Error()
		m.setVerify(id, false, nil, res.Message)
		return res
	}

	listBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if _, err := doMCPProbe(ctx, client, st.Endpoint, sid, listBody, &listResp); err != nil {
		res.Message = "tools/list failed: " + err.Error()
		m.setVerify(id, false, nil, res.Message)
		return res
	}
	if listResp.Error != nil {
		res.Message = "MCP error: " + listResp.Error.Message
		m.setVerify(id, false, nil, res.Message)
		return res
	}

	names := make([]string, 0, len(listResp.Result.Tools))
	for _, t := range listResp.Result.Tools {
		names = append(names, t.Name)
	}
	res.OK = len(names) > 0
	res.ToolCount = len(names)
	res.Tools = names
	res.LatencyMs = time.Since(start).Milliseconds()
	if res.OK {
		res.Message = fmt.Sprintf("Verified %d MCP tools in %d ms via %s", res.ToolCount, res.LatencyMs, st.Endpoint)
		m.setVerify(id, true, &now, "")
	} else {
		res.Message = "Server responded, but exposed 0 tools."
		m.setVerify(id, false, nil, res.Message)
	}
	return res
}

func (m *Manager) setVerify(id ClientID, ok bool, t *time.Time, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[id] = verifyState{
		verified:     ok,
		lastVerified: t,
		lastError:    errMsg,
	}
}

func (m *Manager) findSpec(id ClientID) (clientSpec, bool) {
	for _, s := range m.specs {
		if s.id == id {
			return s, true
		}
	}
	return clientSpec{}, false
}

func doMCPProbe(ctx context.Context, client *http.Client, endpoint, sessionID string, payload any, out any) (string, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return "", err
		}
	}
	return resp.Header.Get("Mcp-Session-Id"), nil
}

func buildMergePreview(spec clientSpec, path, endpoint string) (*ConfigPreview, error) {
	exists := false
	current := ""
	root := map[string]any{}

	data, err := os.ReadFile(path)
	if err == nil {
		exists = true
		current = strings.TrimSpace(string(data))
		if current != "" {
			if err := json.Unmarshal(data, &root); err != nil {
				return nil, fmt.Errorf("existing file %s contains invalid JSON; refusing to overwrite (%w)", path, err)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}

	section, _ := root[spec.configKey].(map[string]any)
	if section == nil {
		section = map[string]any{}
	}
	section[ServerKey] = spec.entryFn(endpoint)
	root[spec.configKey] = section

	proposedBytes, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Adds '%s' under '%s' in %s (preserves all other entries).", ServerKey, spec.configKey, path)
	if !exists {
		summary = fmt.Sprintf("Creates %s with '%s' configured under '%s'.", path, ServerKey, spec.configKey)
	}
	return &ConfigPreview{
		ClientID:     spec.id,
		ClientName:   spec.name,
		Path:         path,
		Exists:       exists,
		CurrentJSON:  current,
		ProposedJSON: string(proposedBytes),
		Summary:      summary,
	}, nil
}

func isConfiguredInFile(path, key string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return false
	}
	section, ok := root[key].(map[string]any)
	if !ok {
		return false
	}
	_, exists := section[ServerKey]
	return exists
}

func matchConnectedClient(id ClientID, clients []mcp.ClientActivity) (bool, *time.Time) {
	var latest *time.Time
	for _, c := range clients {
		name := strings.ToLower(c.ClientName)
		matched := false
		switch id {
		case ClientVSCode:
			matched = strings.Contains(name, "vscode") || strings.Contains(name, "copilot") || strings.Contains(name, "code")
		case ClientClaudeCode:
			matched = strings.Contains(name, "claude")
		case ClientCursor:
			matched = strings.Contains(name, "cursor")
		case ClientOther:
			matched = !strings.Contains(name, "pixel-verify-") && !strings.Contains(name, "vscode") &&
				!strings.Contains(name, "claude") && !strings.Contains(name, "cursor")
		}
		if matched {
			t := c.LastSeen
			if latest == nil || t.After(*latest) {
				latest = &t
			}
		}
	}
	return latest != nil, latest
}

func buildSnippet(spec clientSpec, endpoint string) string {
	key := spec.configKey
	if key == "" {
		key = "mcpServers"
	}
	obj := map[string]any{
		key: map[string]any{
			ServerKey: spec.entryFn(endpoint),
		},
	}
	b, _ := json.MarshalIndent(obj, "", "  ")
	return string(b)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func defaultSpecs(m *Manager) []clientSpec {
	userConfigDir := func() string {
		d, _ := os.UserConfigDir()
		return d
	}
	homeDir := func() string {
		d, _ := os.UserHomeDir()
		return d
	}

	return []clientSpec{
		{
			id:          ClientVSCode,
			name:        "VS Code / GitHub Copilot",
			description: "Registers Pixel to Structure as a local Streamable HTTP MCP server for Copilot Chat and VS Code MCP tools.",
			configKey:   "servers",
			transport:   "streamable-http",
			autoConfig:  true,
			notes:       "Reload VS Code after applying configuration so GitHub Copilot discovers the 6 Pixel tools.",
			detectFn: func() bool {
				if _, err := exec.LookPath("code"); err == nil {
					return true
				}
				if runtime.GOOS == "windows" {
					if local := os.Getenv("LOCALAPPDATA"); local != "" {
						if fileExists(filepath.Join(local, "Programs", "Microsoft VS Code", "Code.exe")) {
							return true
						}
					}
					if fileExists(`C:\Program Files\Microsoft VS Code\Code.exe`) {
						return true
					}
				}
				if cfg := userConfigDir(); cfg != "" {
					if fileExists(filepath.Join(cfg, "Code", "User")) {
						return true
					}
				}
				return false
			},
			configPath: func() string {
				if cfg := userConfigDir(); cfg != "" {
					return filepath.Join(cfg, "Code", "User", "mcp.json")
				}
				return ""
			},
			entryFn: func(endpoint string) map[string]any {
				return map[string]any{
					"type": "http",
					"url":  endpoint,
				}
			},
		},
		{
			id:          ClientClaudeCode,
			name:        "Claude Code",
			description: "Connects Claude Code CLI/IDE directly to your local Pixel session via MCP HTTP transport.",
			configKey:   "mcpServers",
			transport:   "streamable-http",
			autoConfig:  true,
			notes:       "Updates ~/.claude.json safely under mcpServers while preserving existing settings. Alternatively use the stdio bridge flag -mcp-stdio.",
			detectFn: func() bool {
				if _, err := exec.LookPath("claude"); err == nil {
					return true
				}
				if h := homeDir(); h != "" {
					return fileExists(filepath.Join(h, ".claude")) || fileExists(filepath.Join(h, ".claude.json"))
				}
				return false
			},
			configPath: func() string {
				if h := homeDir(); h != "" {
					return filepath.Join(h, ".claude.json")
				}
				return ""
			},
			entryFn: func(endpoint string) map[string]any {
				return map[string]any{
					"type": "http",
					"url":  endpoint,
				}
			},
		},
		{
			id:          ClientCursor,
			name:        "Cursor",
			description: "Adds Pixel to Structure to Cursor's global MCP server configuration for Agent mode.",
			configKey:   "mcpServers",
			transport:   "streamable-http",
			autoConfig:  true,
			notes:       "Restart Cursor or refresh MCP servers in Cursor Settings after connecting.",
			detectFn: func() bool {
				if _, err := exec.LookPath("cursor"); err == nil {
					return true
				}
				if runtime.GOOS == "windows" {
					if local := os.Getenv("LOCALAPPDATA"); local != "" {
						if fileExists(filepath.Join(local, "Programs", "cursor", "Cursor.exe")) {
							return true
						}
					}
				}
				if h := homeDir(); h != "" {
					return fileExists(filepath.Join(h, ".cursor"))
				}
				return false
			},
			configPath: func() string {
				if h := homeDir(); h != "" {
					return filepath.Join(h, ".cursor", "mcp.json")
				}
				return ""
			},
			entryFn: func(endpoint string) map[string]any {
				return map[string]any{
					"url": endpoint,
				}
			},
		},
		{
			id:          ClientOther,
			name:        "Other MCP Clients",
			description: "Copyable HTTP or stdio bridge configuration for Windsurf, Cline, Zed, Continue, or custom MCP clients.",
			configKey:   "mcpServers",
			transport:   "streamable-http / stdio",
			autoConfig:  false,
			notes:       "Paste the snippet into your client's MCP configuration file. Use -mcp-stdio if your client only supports stdio transport.",
			entryFn: func(endpoint string) map[string]any {
				m.mu.RLock()
				exe := m.exePath
				m.mu.RUnlock()
				if exe == "" {
					exe = "pixel-cli.exe"
				}
				return map[string]any{
					"url": endpoint,
					"stdio_bridge_example": map[string]any{
						"command": exe,
						"args":    []string{"-mcp-stdio", "-mcp-endpoint", endpoint},
					},
				}
			},
		},
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
