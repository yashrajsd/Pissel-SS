package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/pkg/models"
)

// ProtocolVersion is the MCP specification version implemented by this server.
const ProtocolVersion = "2025-03-26"

// ServerState represents the live lifecycle state of the local MCP server.
type ServerState string

const (
	StateStopped    ServerState = "stopped"
	StateStarting   ServerState = "starting"
	StateRunning    ServerState = "running"
	StateRestarting ServerState = "restarting"
	StateError      ServerState = "error"
)

// DefaultPort is the default localhost-only HTTP port for the MCP server.
const DefaultPort = 43817

// CaptureSnapshot represents a read-only view of an in-memory capture exposed to MCP tools.
type CaptureSnapshot struct {
	ID           string              `json:"id"`
	Document     *models.Document    `json:"document"`
	Markdown     string              `json:"markdown"`
	JSON         string              `json:"json"`
	PlainText    string              `json:"plain_text"`
	ScreenRegion *models.BoundingBox `json:"screen_region,omitempty"`
	CapturedAt   time.Time           `json:"captured_at"`
}

// CaptureProvider abstracts capture operations so the MCP server remains decoupled from UI/capture internals.
type CaptureProvider interface {
	LastSnapshot() *CaptureSnapshot
	TriggerCapture(ctx context.Context) (*CaptureSnapshot, error)
}

// ApprovalRequest describes an AI-initiated capture awaiting explicit user consent.
type ApprovalRequest struct {
	ID         string    `json:"id"`
	Tool       string    `json:"tool"`
	ClientName string    `json:"client_name,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// ApprovalHandler prompts the user in the GUI to approve or deny an AI-initiated capture.
// Returns (true, nil) only if the user explicitly approves.
type ApprovalHandler func(ctx context.Context, req ApprovalRequest) (bool, error)

// ClientActivity records genuine observed MCP client communication.
type ClientActivity struct {
	ClientName string    `json:"client_name"`
	ClientVer  string    `json:"client_version,omitempty"`
	SessionID  string    `json:"session_id"`
	LastSeen   time.Time `json:"last_seen"`
	LastMethod string    `json:"last_method"`
	Requests   int       `json:"requests"`
}

// Status reports the live state, endpoint, error, and observed client connections of the MCP server.
type Status struct {
	State      ServerState      `json:"state"`
	Host       string           `json:"host"`
	Port       int              `json:"port"`
	Endpoint   string           `json:"endpoint"`
	Transport  string           `json:"transport"`
	StartedAt  *time.Time       `json:"started_at,omitempty"`
	LastError  string           `json:"last_error,omitempty"`
	ToolCount  int              `json:"tool_count"`
	Clients    []ClientActivity `json:"clients,omitempty"`
	TotalCalls int64            `json:"total_calls"`
}

// EventListener receives real-time status and activity notifications (e.g. for SSE UI updates).
type EventListener func(status Status, event string, detail string)

// Config configures the managed MCP server.
type Config struct {
	Port            int
	ApprovalTimeout time.Duration
	ServerVersion   string
}

// Manager owns the lifecycle of the localhost-only MCP HTTP server.
type Manager struct {
	mu       sync.Mutex
	cfg      Config
	provider CaptureProvider
	approve  ApprovalHandler
	logger   *slog.Logger
	listener EventListener

	state      ServerState
	lastErr    string
	startedAt  *time.Time
	httpServer *http.Server
	netLn      net.Listener
	boundPort  int
	wg         sync.WaitGroup

	sessMu     sync.RWMutex
	sessions   map[string]*ClientActivity
	totalCalls int64
}

// NewManager constructs a stopped MCP server Manager.
func NewManager(cfg Config, provider CaptureProvider, logger *slog.Logger) *Manager {
	if cfg.Port <= 0 {
		cfg.Port = DefaultPort
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = 60 * time.Second
	}
	if cfg.ServerVersion == "" {
		cfg.ServerVersion = "0.1.0"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		cfg:      cfg,
		provider: provider,
		logger:   logger,
		state:    StateStopped,
		sessions: make(map[string]*ClientActivity),
	}
}

// SetApprovalHandler registers the explicit user-consent callback for AI-initiated captures.
func (m *Manager) SetApprovalHandler(fn ApprovalHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.approve = fn
}

// SetEventListener registers a callback invoked on state transitions and client calls.
func (m *Manager) SetEventListener(fn EventListener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listener = fn
}

// SetPort updates the desired port (takes effect on next Start/Restart).
func (m *Manager) SetPort(port int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if port > 0 && port <= 65535 {
		m.cfg.Port = port
	}
}

// Status returns a snapshot of the current server state and connected clients.
func (m *Manager) Status() Status {
	m.mu.Lock()
	st := m.state
	lastErr := m.lastErr
	startedAt := m.startedAt
	port := m.boundPort
	if port == 0 {
		port = m.cfg.Port
	}
	m.mu.Unlock()

	m.sessMu.RLock()
	clients := make([]ClientActivity, 0, len(m.sessions))
	for _, c := range m.sessions {
		clients = append(clients, *c)
	}
	calls := m.totalCalls
	m.sessMu.RUnlock()

	var startedCopy *time.Time
	if startedAt != nil {
		t := *startedAt
		startedCopy = &t
	}

	endpoint := ""
	if st == StateRunning {
		endpoint = fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
	} else {
		endpoint = fmt.Sprintf("http://127.0.0.1:%d/mcp", m.cfg.Port)
	}

	return Status{
		State:      st,
		Host:       "127.0.0.1",
		Port:       port,
		Endpoint:   endpoint,
		Transport:  "streamable-http",
		StartedAt:  startedCopy,
		LastError:  lastErr,
		ToolCount:  len(ToolDefinitions()),
		Clients:    clients,
		TotalCalls: calls,
	}
}

// Start binds strictly to 127.0.0.1:<port> and begins serving MCP JSON-RPC requests.
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.state == StateRunning {
		m.mu.Unlock()
		return nil
	}
	if m.state != StateRestarting {
		m.state = StateStarting
	}
	m.lastErr = ""
	port := m.cfg.Port
	listener := m.listener
	m.mu.Unlock()

	if listener != nil {
		listener(m.Status(), "mcp_state", string(StateStarting))
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		errMsg := fmt.Sprintf("failed to bind %s: %v", addr, err)
		m.mu.Lock()
		m.state = StateError
		m.lastErr = errMsg
		m.mu.Unlock()
		if listener != nil {
			listener(m.Status(), "mcp_error", errMsg)
		}
		return errors.New(errMsg)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", m.handleMCP)
	mux.HandleFunc("/health", m.handleHealth)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Browsers and HTTP clients may preconnect without sending headers. These
	// new sockets can outlive our shutdown budget. Drain active requests normally.
	var pendingMu sync.Mutex
	pending := make(map[net.Conn]struct{})
	srv.ConnState = func(conn net.Conn, state http.ConnState) {
		pendingMu.Lock()
		defer pendingMu.Unlock()
		if state != http.StateNew {
			delete(pending, conn)
		} else if pending == nil {
			conn.Close()
		} else {
			pending[conn] = struct{}{}
		}
	}
	srv.RegisterOnShutdown(func() {
		pendingMu.Lock()
		defer pendingMu.Unlock()
		for conn := range pending {
			conn.Close()
		}
		pending = nil
	})

	now := time.Now().UTC()
	actualPort := ln.Addr().(*net.TCPAddr).Port

	m.mu.Lock()
	m.netLn = ln
	m.httpServer = srv
	m.boundPort = actualPort
	m.startedAt = &now
	m.state = StateRunning
	m.lastErr = ""
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.mu.Lock()
			m.state = StateError
			m.lastErr = err.Error()
			l := m.listener
			m.mu.Unlock()
			m.logger.Error("MCP server stopped unexpectedly", "err", err)
			if l != nil {
				l(m.Status(), "mcp_error", err.Error())
			}
		}
	}()

	m.logger.Info("MCP server started", "endpoint", fmt.Sprintf("http://127.0.0.1:%d/mcp", actualPort))
	if listener != nil {
		listener(m.Status(), "mcp_state", string(StateRunning))
	}
	return nil
}

// Stop gracefully shuts down the MCP server and waits for active requests to finish.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	srv := m.httpServer
	if m.state == StateStopped && srv == nil {
		m.mu.Unlock()
		return nil
	}
	m.httpServer = nil
	m.netLn = nil
	m.boundPort = 0
	m.startedAt = nil
	m.state = StateStopped
	listener := m.listener
	m.mu.Unlock()

	var shutdownErr error
	if srv != nil {
		srv.SetKeepAlivesEnabled(false)
		shutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		shutdownErr = srv.Shutdown(shutCtx)
		if shutdownErr != nil {
			_ = srv.Close()
		}
		m.wg.Wait()
	}

	m.sessMu.Lock()
	m.sessions = make(map[string]*ClientActivity)
	m.sessMu.Unlock()

	m.logger.Info("MCP server stopped")
	if listener != nil {
		listener(m.Status(), "mcp_state", string(StateStopped))
	}
	return shutdownErr
}

// Restart stops and restarts the MCP server cleanly.
func (m *Manager) Restart(ctx context.Context) error {
	m.mu.Lock()
	m.state = StateRestarting
	listener := m.listener
	m.mu.Unlock()
	if listener != nil {
		listener(m.Status(), "mcp_state", string(StateRestarting))
	}
	_ = m.Stop(ctx)
	return m.Start(ctx)
}

func (m *Manager) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !isAllowedOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"service": "pixel-to-structure-mcp",
		"status":  m.Status(),
	})
}

func (m *Manager) handleMCP(w http.ResponseWriter, r *http.Request) {
	// Guard against DNS rebinding / browser CSRF from non-localhost origins.
	if !isAllowedOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden origin: localhost only", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodDelete:
		sid := r.Header.Get("Mcp-Session-Id")
		if sid != "" {
			m.sessMu.Lock()
			delete(m.sessions, sid)
			m.sessMu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		// Streamable HTTP optional SSE check: return 405 cleanly if no SSE stream requested.
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "use POST with JSON-RPC 2.0", http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRPCError(w, nil, -32700, "parse error: "+err.Error())
		return
	}

	if req.JSONRPC != "2.0" {
		writeRPCError(w, req.ID, -32600, "invalid JSON-RPC version; expected 2.0")
		return
	}

	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sid == "" {
		sid = newSessionID()
	}

	// Notifications have no ID and receive 202 Accepted per MCP Streamable HTTP spec.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		m.recordActivity(sid, "", "", req.Method)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Mcp-Session-Id", sid)

	resp := m.dispatchRPC(r.Context(), sid, req)
	_ = json.NewEncoder(w).Encode(resp)
}

func (m *Manager) dispatchRPC(ctx context.Context, sid string, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &params)
		clientName := strings.TrimSpace(params.ClientInfo.Name)
		if clientName == "" {
			clientName = "mcp-client"
		}
		m.recordActivity(sid, clientName, params.ClientInfo.Version, req.Method)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]bool{"listChanged": false},
				},
				"serverInfo": map[string]string{
					"name":    "pixel-to-structure",
					"version": m.cfg.ServerVersion,
				},
			},
		}

	case "ping":
		m.recordActivity(sid, "", "", req.Method)
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "tools/list":
		m.recordActivity(sid, "", "", req.Method)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": ToolDefinitions(),
			},
		}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		clientName := m.sessionClientName(sid)
		m.recordActivity(sid, "", "", "tools/call:"+params.Name)

		result, err := m.callTool(ctx, clientName, params.Name, params.Arguments)
		if err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"content": []map[string]string{
						{"type": "text", "text": err.Error()},
					},
					"isError": true,
				},
			}
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  result,
		}

	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %q", req.Method)},
		}
	}
}

func (m *Manager) recordActivity(sid, clientName, clientVer, method string) {
	now := time.Now().UTC()
	m.sessMu.Lock()
	c, ok := m.sessions[sid]
	if !ok {
		if clientName == "" {
			clientName = "mcp-client"
		}
		c = &ClientActivity{
			ClientName: clientName,
			ClientVer:  clientVer,
			SessionID:  sid,
		}
		m.sessions[sid] = c
	} else {
		if clientName != "" {
			c.ClientName = clientName
		}
		if clientVer != "" {
			c.ClientVer = clientVer
		}
	}
	c.LastSeen = now
	c.LastMethod = method
	c.Requests++
	m.totalCalls++
	m.sessMu.Unlock()

	m.mu.Lock()
	l := m.listener
	m.mu.Unlock()
	if l != nil && (method == "initialize" || strings.HasPrefix(method, "tools/call:")) {
		l(m.Status(), "mcp_activity", method)
	}
}

func (m *Manager) sessionClientName(sid string) string {
	m.sessMu.RLock()
	defer m.sessMu.RUnlock()
	if c, ok := m.sessions[sid]; ok {
		return c.ClientName
	}
	return "AI client"
}

func (m *Manager) requestCaptureApproval(ctx context.Context, toolName, clientName, reason string) error {
	m.mu.Lock()
	fn := m.approve
	timeout := m.cfg.ApprovalTimeout
	m.mu.Unlock()

	if fn == nil {
		return errors.New("screen capture denied: no interactive user approval handler is active")
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	now := time.Now().UTC()
	approved, err := fn(reqCtx, ApprovalRequest{
		ID:         newSessionID()[:12],
		Tool:       toolName,
		ClientName: clientName,
		Reason:     reason,
		CreatedAt:  now,
		ExpiresAt:  now.Add(timeout),
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("screen capture request timed out waiting for user approval")
		}
		return fmt.Errorf("screen capture approval failed: %w", err)
	}
	if !approved {
		return errors.New("screen capture was denied by the user")
	}
	return nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	_ = json.NewEncoder(w).Encode(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	})
}

func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}
