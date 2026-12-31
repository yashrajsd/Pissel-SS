package ui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/app"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/handoff"
	"github.com/yashrajsd/pissel/internal/integration"
	"github.com/yashrajsd/pissel/internal/jelly"
	"github.com/yashrajsd/pissel/internal/mcp"
	"github.com/yashrajsd/pissel/internal/ocr"
	"github.com/yashrajsd/pissel/internal/settings"
	"github.com/yashrajsd/pissel/internal/updater"
)

type pendingApproval struct {
	req mcp.ApprovalRequest
	ch  chan bool
}

// Server serves the embedded Pissel desktop frontend
// and exposes a localhost-only token-protected REST + SSE API backed by app.Service.
type Server struct {
	gif              gifSession
	updates          *updater.Manager
	desktop          desktop
	windowTitle      string
	svc              *app.Service
	frontendFS       fs.FS
	logger           *slog.Logger
	token            string
	requestDebug     func() bool
	requestExplain   func() bool
	requestTranslate func() bool
	requestStudy     func() bool
	requestGuide     func() bool

	mu         sync.Mutex
	httpServer *http.Server
	ln         net.Listener
	url        string
	wg         sync.WaitGroup

	apprMu    sync.Mutex
	approvals map[string]*pendingApproval
}

// NewServer constructs a desktop UI Server backed by svc and embedded static frontendFS.
func NewServer(svc *app.Service, frontendFS fs.FS, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	var tok [16]byte
	_, _ = rand.Read(tok[:])
	s := &Server{
		svc:        svc,
		frontendFS: frontendFS,
		logger:     logger,
		token:      hex.EncodeToString(tok[:]),
		approvals:  make(map[string]*pendingApproval),
	}
	svc.MCP().SetApprovalHandler(s.requestApproval)
	return s
}

// SetDebugHandler connects the authenticated UI to the tray before Start.
func (s *Server) SetStudyHandler(fn func() bool)     { s.requestStudy = fn }
func (s *Server) SetGuideHandler(fn func() bool)     { s.requestGuide = fn }
func (s *Server) SetDebugHandler(fn func() bool)     { s.requestDebug = fn }
func (s *Server) SetExplainHandler(fn func() bool)   { s.requestExplain = fn }
func (s *Server) SetTranslateHandler(fn func() bool) { s.requestTranslate = fn }

// URL returns the authenticated localhost URL to open in the desktop app window.
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.url == "" {
		return ""
	}
	return fmt.Sprintf("%s/?token=%s", s.url, s.token)
}

// Token returns the per-session API authentication token.
func (s *Server) Token() string { return s.token }

// Start binds strictly to an ephemeral 127.0.0.1 port and begins serving the desktop UI.
func (s *Server) Start(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.httpServer != nil {
		u := fmt.Sprintf("%s/?token=%s", s.url, s.token)
		s.mu.Unlock()
		return u, nil
	}
	s.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("bind desktop UI server: %w", err)
	}
	s.windowTitle = fmt.Sprintf("Pissel [%d]", ln.Addr().(*net.TCPAddr).Port)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/", s.handleAPI)
	if s.frontendFS != nil {
		fileServer := http.FileServer(http.FS(s.frontendFS))
		index, indexErr := fs.ReadFile(s.frontendFS, "index.html")
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			// Inject no-cache during upgrades & serve SPA index cleanly.
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			// Match the first paint to the saved palette before the state request returns.
			if r.URL.Path == "/" && indexErr == nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				html := strings.Replace(string(index), "<title>Pissel</title>", "<title>"+s.windowTitle+"</title>", 1)
				if s.svc.Config().Theme == "light" {
					html = strings.Replace(html, "data-theme=\"dark\"", "data-theme=\"light\"", 1)
				}
				w.Write([]byte(html))
				return
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.mu.Lock()
	s.ln = ln
	s.httpServer = srv
	s.url = baseURL
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("UI server error", "err", err)
		}
	}()

	return fmt.Sprintf("%s/?token=%s", baseURL, s.token), nil
}

// Stop shuts down the UI server and cancels any pending approval prompts.
func (s *Server) Stop(ctx context.Context) error {
	s.apprMu.Lock()
	for id, pa := range s.approvals {
		select {
		case pa.ch <- false:
		default:
		}
		delete(s.approvals, id)
	}
	s.apprMu.Unlock()

	s.mu.Lock()
	srv := s.httpServer
	s.httpServer = nil
	s.ln = nil
	s.mu.Unlock()

	if srv == nil {
		return nil
	}
	shutCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	err := srv.Shutdown(shutCtx)
	s.wg.Wait()
	return err
}

func (s *Server) requestApproval(ctx context.Context, req mcp.ApprovalRequest) (bool, error) {
	ch := make(chan bool, 1)
	pa := &pendingApproval{req: req, ch: ch}

	s.apprMu.Lock()
	s.approvals[req.ID] = pa
	s.apprMu.Unlock()
	defer func() {
		s.apprMu.Lock()
		delete(s.approvals, req.ID)
		s.apprMu.Unlock()
	}()

	s.svc.RecordActivity("mcp", fmt.Sprintf("Approval requested by %s for %s", req.ClientName, req.Tool))
	s.svc.Broadcast(app.ServiceEvent{Type: "approval_request", Payload: req})

	select {
	case approved := <-ch:
		if approved {
			s.svc.RecordActivity("mcp", fmt.Sprintf("User approved %s for %s", req.Tool, req.ClientName))
		} else {
			s.svc.RecordActivity("mcp", fmt.Sprintf("User denied %s for %s", req.Tool, req.ClientName))
		}
		s.svc.Broadcast(app.ServiceEvent{Type: "approval_resolved", Payload: map[string]any{"id": req.ID, "approved": approved}})
		return approved, nil
	case <-ctx.Done():
		s.svc.Broadcast(app.ServiceEvent{Type: "approval_resolved", Payload: map[string]any{"id": req.ID, "approved": false}})
		return false, ctx.Err()
	}
}

func (s *Server) authorized(r *http.Request) bool {
	if !isLocalOrigin(r.Header.Get("Origin")) {
		return false
	}
	tok := r.Header.Get("X-Pixel-Token")
	if tok == "" {
		tok = r.URL.Query().Get("token")
	}
	return tok == s.token
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api")

	switch {
	case path == "/character.png" && r.Method == http.MethodGet:
		q := r.URL.Query()
		style := jelly.Style{Color: q.Get("color"), Eyes: q.Get("eyes"), Feature: q.Get("feature")}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		png.Encode(w, jelly.Render(style, q.Get("topic"), q.Get("mood"), q.Get("blink") == "1", 240))
	case path == "/memory" && r.Method == http.MethodPost:
		s.screenMemory(w, r)
	case path == "/updates" && s.updates != nil && r.Method == http.MethodPost:
		var in struct{ Action string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in) != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid update request"})
			return
		}
		var err error
		switch in.Action {
		case "check":
			s.updates.Check()
		case "enable", "disable":
			err = s.updates.Automatic(in.Action == "enable")
		case "install":
			err = s.updates.Install()
		default:
			writeJSON(w, 400, map[string]string{"error": "Unknown update action"})
			return
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, s.updates.Status())
	case path == "/gif" && r.Method == http.MethodPost:
		s.gifRequest(w, r)
	case path == "/speech":
		s.speech(w, r)
	case strings.HasPrefix(path, "/notebooks/"):
		s.notebooks(w, r, strings.TrimPrefix(path, "/notebooks/"))
	case path == "/destinations" && r.Method == http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, handoff.List())
	case path == "/destinations/chat" && r.Method == http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, s.svc.Chat.Selected())
	case (path == "/destinations/chat" || path == "/destinations/send") && r.Method == http.MethodPost:
		w.Header().Set("Cache-Control", "no-store")
		var in struct {
			Target handoff.Destination
			Prompt string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in) != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid handoff."})
			return
		}
		if path == "/destinations/chat" {
			if err := s.svc.Chat.Select(in.Target); err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
		} else {
			if !s.svc.Config().Explain.Enabled {
				writeJSON(w, 403, map[string]string{"error": "Enable Screen Explain first."})
				return
			}
			if err := s.svc.Chat.Send(r.Context(), in.Target, in.Prompt); err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case path == "/destinations/activate" && r.Method == http.MethodPost:
		var target struct{ ID string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&target); err != nil || target.ID == "" || !handoff.Activate(target.ID) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Could not focus the window. Switch to it manually or choose another window."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case path == "/state" && r.Method == http.MethodGet:
		s.handleState(w)
	case path == "/events" && r.Method == http.MethodGet:
		s.handleEvents(w, r)
	case (path == "/explain" || path == "/debug" || path == "/translate" || path == "/guide" || path == "/study") && r.Method == http.MethodPost:
		if path != "/study" && !s.svc.Config().Explain.Enabled {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Enable Screen Explain in Settings first."})
			return
		}
		handler := map[string]func() bool{"/explain": s.requestExplain, "/debug": s.requestDebug, "/translate": s.requestTranslate, "/study": s.requestStudy, "/guide": s.requestGuide}[path]
		if handler != nil {
			// The shortcut normally runs over another app. Reveal it before the tray
			// freezes the screen or looks up the foreground window for Guide.
			s.desktop.mu.Lock()
			window := s.desktop.window
			s.desktop.mu.Unlock()
			window.minimize()
			if handler() {
				writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
				return
			}
			window.focus()
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The tray is not ready. Try again shortly."})
		return
	case path == "/capture" && r.Method == http.MethodPost:
		s.handleTriggerCapture(w, r)
	case strings.HasPrefix(path, "/captures/"):
		s.handleCaptureRoutes(w, r, strings.TrimPrefix(path, "/captures/"))
	case path == "/mcp/start" && r.Method == http.MethodPost:
		st, err := s.svc.SetMCPEnabled(r.Context(), true)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "status": st})
			return
		}
		writeJSON(w, http.StatusOK, st)
	case path == "/mcp/stop" && r.Method == http.MethodPost:
		st, err := s.svc.SetMCPEnabled(r.Context(), false)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "status": st})
			return
		}
		writeJSON(w, http.StatusOK, st)
	case path == "/mcp/restart" && r.Method == http.MethodPost:
		if err := s.svc.MCP().Restart(r.Context()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "status": s.svc.MCP().Status()})
			return
		}
		writeJSON(w, http.StatusOK, s.svc.MCP().Status())
	case strings.HasPrefix(path, "/ocr/"):
		s.handleOCRRoutes(w, r, strings.TrimPrefix(path, "/ocr/"))
	case path == "/integrations" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.svc.Integrations().List())
	case strings.HasPrefix(path, "/integrations/"):
		s.handleIntegrationRoutes(w, r, strings.TrimPrefix(path, "/integrations/"))
	case strings.HasPrefix(path, "/approvals/") && r.Method == http.MethodPost:
		s.handleApprovalDecision(w, r, strings.TrimPrefix(path, "/approvals/"))
	case (path == "/settings/vision-models" || path == "/settings/vision-test") && r.Method == http.MethodPost:
		s.handleVisionSetup(w, r, path == "/settings/vision-test")
	case path == "/settings/explain-intro" && r.Method == http.MethodPost:
		show, err := s.svc.ClaimExplainIntro()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save the Screen Explain preference"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"show": show})
	case path == "/settings" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		s.handleUpdateSettings(w, r)
	case path == "/clipboard" && r.Method == http.MethodPost:
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := s.svc.CopyText(body.Text); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "endpoint not found"})
	}
}

func (s *Server) handleState(w http.ResponseWriter) {
	s.apprMu.Lock()
	pending := make([]mcp.ApprovalRequest, 0, len(s.approvals))
	for _, pa := range s.approvals {
		pending = append(pending, pa.req)
	}
	s.apprMu.Unlock()

	cfg := s.svc.Config()
	cfg.AutoStartWindows = settings.IsAutoStartEnabled() || cfg.AutoStartWindows

	writeJSON(w, http.StatusOK, map[string]any{
		"study_pending": s.svc.StudyStatus().NeedsInput(),
		"version":       app.Version, "updates": s.updateStatus(),
		"config":               cfg,
		"ocr_status":           s.svc.OCRStatus(),
		"ocr_active_engine":    s.svc.OCRManager().ActiveID(),
		"ocr_active_config":    s.svc.OCRManager().ActiveConfig(),
		"ocr_hardware":         s.svc.OCRManager().Hardware(),
		"speech_gpu_available": s.svc.SpeechGPUAvailable(),
		"ocr_engines":          s.svc.OCRManager().ListEngines(),
		"ocr_models":           s.svc.OCRManager().ListModels(),
		"ocr_runtime":          s.svc.OCRManager().PaddleRuntimeStatus(),
		"ocr_restore_warning":  s.svc.OCRManager().RestoreWarning(),
		"ocr_storage":          s.svc.OCRManager().Installer().StorageSummary(),
		"ocr_diagnostics":      s.svc.OCRManager().Diagnostics().List(),
		"mcp":                  s.svc.MCP().Status(),
		"integrations":         s.svc.Integrations().List(),
		"history":              s.svc.History(),
		"last_capture":         s.svc.LastResult(),
		"activity":             s.svc.Activity(),
		"pending_approvals":    pending,
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.svc.Subscribe()
	defer unsub()

	pending, disconnect := s.desktop.connected(s.windowTitle)
	defer disconnect()
	fmt.Fprint(w, "data: {\"type\":\"desktop_ready\"}\n\n")
	if pending != "" {
		b, _ := json.Marshal(app.ServiceEvent{Type: pending})
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	flusher.Flush()

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-keepAlive.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleTriggerCapture(w http.ResponseWriter, r *http.Request) {
	go func() {
		_, _ = s.svc.TriggerCapture(context.Background())
	}()
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

// Keep the session list cheap even for multi-monitor screenshots.
func captureThumbnail(src image.Image) image.Image {
	b := src.Bounds()
	const width, height = 90, 64
	if b.Empty() || b.Dx() <= width && b.Dy() <= height {
		return src
	}
	// Crop to the top left like the preview's object-fit:cover, then sample at 2x.
	scale := min(float64(b.Dx())/width, float64(b.Dy())/height)
	thumb := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			thumb.Set(x, y, src.At(b.Min.X+int(float64(x)*scale), b.Min.Y+int(float64(y)*scale)))
		}
	}
	return thumb
}

func (s *Server) handleCaptureRoutes(w http.ResponseWriter, r *http.Request, rest string) {
	parts := strings.SplitN(rest, "/", 2)
	id := parts[0]
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}

	rec := s.svc.FindCapture(id)
	if rec == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "capture not found"})
		return
	}

	switch {
	case action == "" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, rec)
	case (action == "image" || action == "thumbnail") && r.Method == http.MethodGet:
		if rec.Image == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no image preview available"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		img := rec.Image
		if action == "thumbnail" {
			img = captureThumbnail(img)
		}
		_ = png.Encode(w, img)
	case action == "copy" && r.Method == http.MethodPost:
		var body struct {
			Format string `json:"format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		var err error
		switch strings.ToLower(body.Format) {
		case "json":
			err = s.svc.CopyJSON(rec)
		case "text", "plain":
			err = s.svc.CopyPlainText(rec)
		default:
			err = s.svc.CopyMarkdown(rec)
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case action == "save" && r.Method == http.MethodPost:
		var body struct {
			Format string `json:"format"`
			Path   string `json:"path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		format := strings.ToLower(body.Format)
		if format != "json" {
			format = "markdown"
		}
		outPath := body.Path
		if outPath == "" {
			ext := "md"
			filter := "Markdown Files\x00*.md\x00All Files\x00*.*\x00\x00"
			defName := "capture.md"
			if format == "json" {
				ext = "json"
				filter = "JSON Files\x00*.json\x00All Files\x00*.*\x00\x00"
				defName = "capture.json"
			}
			outPath = showSaveDialog(filter, ext, defName)
			if outPath == "" {
				writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
				return
			}
		}
		var err error
		if format == "json" {
			err = s.svc.SaveJSON(outPath, rec)
		} else {
			err = s.svc.SaveMarkdown(outPath, rec)
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.svc.RecordActivity("capture", fmt.Sprintf("Saved %s to %s", format, outPath))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": outPath})
	case (action == "debug" || action == "ask") && r.Method == http.MethodPost:
		w.Header().Set("Cache-Control", "no-store")
		cfg := s.svc.Config().Explain
		var consent struct {
			Provider, Model, Input, Text, Question string
			Sources                                []string
		}
		if !cfg.Enabled || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&consent) != nil || consent.Provider != cfg.Provider || consent.Model != cfg.Model {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Check Screen Explain settings and confirm the current provider."})
			return
		}
		key, err := ai.VisionKey(cfg.Provider)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		mode := s.svc.Config().CaptureInput
		if (mode != "ask" && mode != consent.Input) || (consent.Input != "image" && consent.Input != "ocr") {
			writeJSON(w, 400, map[string]string{"error": "Choose the current capture input mode."})
			return
		}
		var report string
		if action == "ask" {
			if consent.Input == "image" {
				report, err = cfg.AskCapture(r.Context(), key, consent.Question, nil, rec.Image)
			} else {
				report, err = cfg.AskCapture(r.Context(), key, consent.Question, consent.Sources, nil)
			}
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]string{"answer": report})
			return
		}
		if consent.Input == "ocr" {
			report, err = cfg.DebugText(r.Context(), consent.Text, key)
		} else {
			report, err = cfg.Debug(r.Context(), rec.Image, key)
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"report": report, "prompt": ai.DebugPrompt(report)})
	case action == "send-to-ai" && r.Method == http.MethodPost:
		// Copies structured context cleanly for immediate paste while noting live MCP availability.
		prompt := fmt.Sprintf("# Context from Pissel (%dx%d px)\n\n%s", rec.Document.Width, rec.Document.Height, rec.Markdown)
		if err := s.svc.CopyText(prompt); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		mcpSt := s.svc.MCP().Status()
		msg := "Structured context copied to clipboard. Paste it into your AI assistant chat."
		if mcpSt.State == mcp.StateRunning {
			msg = "Context copied to clipboard AND ready via MCP tool 'get_last_capture'."
		}
		s.svc.RecordActivity("integration", "Prepared capture "+rec.ID+" for AI assistant")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"mcp_running": mcpSt.State == mcp.StateRunning,
			"message":     msg,
		})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "capture action not found"})
	}
}

func (s *Server) handleIntegrationRoutes(w http.ResponseWriter, r *http.Request, rest string) {
	parts := strings.SplitN(rest, "/", 2)
	id := integration.ClientID(parts[0])
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}

	port := s.svc.MCP().Status().Port
	switch {
	case action == "preview" && r.Method == http.MethodPost:
		preview, err := s.svc.Integrations().PreviewConfig(id, port)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, preview)
	case action == "apply" && r.Method == http.MethodPost:
		preview, err := s.svc.Integrations().ApplyConfig(id, port)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.svc.RecordActivity("integration", fmt.Sprintf("Updated %s MCP config (%s)", preview.ClientName, preview.Path))
		writeJSON(w, http.StatusOK, map[string]any{"preview": preview, "integrations": s.svc.Integrations().List()})
	case action == "disconnect" && r.Method == http.MethodPost:
		if err := s.svc.Integrations().Disconnect(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.svc.RecordActivity("integration", fmt.Sprintf("Removed Pissel from %s config", id))
		writeJSON(w, http.StatusOK, s.svc.Integrations().List())
	case action == "test" && r.Method == http.MethodPost:
		res := s.svc.Integrations().TestConnection(r.Context(), id)
		s.svc.RecordActivity("integration", fmt.Sprintf("Test %s: %s", id, res.Message))
		writeJSON(w, http.StatusOK, map[string]any{"result": res, "integrations": s.svc.Integrations().List()})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "integration action not found"})
	}
}

func (s *Server) handleApprovalDecision(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.apprMu.Lock()
	pa, ok := s.approvals[id]
	s.apprMu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "approval request not found or expired"})
		return
	}
	select {
	case pa.ch <- body.Approved:
	default:
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleVisionSetup(w http.ResponseWriter, r *http.Request, test bool) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct{ Provider, Model, Key string }
	bad := func(msg string) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg}) }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		bad("Invalid setup request")
		return
	}
	in.Key = strings.TrimSpace(in.Key)
	if len(in.Key) > 2500 || strings.ContainsAny(in.Key, "\r\n\x00") {
		bad("Invalid API key")
		return
	}
	if in.Provider == "ollama" {
		in.Key = ""
	} else if in.Key == "" {
		key, err := ai.VisionKey(in.Provider)
		if err != nil || key == "" {
			if test {
				bad("Enter an API key before testing")
			} else {
				writeJSON(w, http.StatusOK, map[string]bool{"needs_key": true})
			}
			return
		}
		in.Key = key
	}
	if test {
		if err := ai.TestVision(r.Context(), in.Provider, in.Model, in.Key); err != nil {
			bad(err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	models, info, err := ai.VisionCatalog(r.Context(), in.Provider, in.Key)
	if err != nil {
		bad(err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "model_info": info})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		app.Config
		Key    string `json:"explain_key"`
		Remove bool   `json:"remove_explain_key"`
	}
	bad := func(msg string) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg}) }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		bad("Invalid settings")
		return
	}
	next := input.Config
	c := next.Explain
	if err := c.Validate(); err != nil {
		bad(err.Error())
		return
	}
	if input.Remove && (c.Enabled || input.Key != "") {
		bad("Turn off Screen Explain and clear the key field before removing a key.")
		return
	}
	var saveKey func() error
	if input.Remove || input.Key != "" {
		saveKey = func() error { return ai.SaveVisionKey(c.Provider, input.Key, input.Remove) }
	} else if c.Enabled {
		if _, err := ai.VisionKey(c.Provider); err != nil {
			bad(err.Error())
			return
		}
	}
	if err := s.svc.SaveSettings(r.Context(), next, saveKey); err != nil {
		bad(err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.svc.Config())
}

func (s *Server) handleOCRRoutes(w http.ResponseWriter, r *http.Request, action string) {
	mgr := s.svc.OCRManager()

	switch {
	case action == "state" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"active_engine":   mgr.ActiveID(),
			"active_config":   mgr.ActiveConfig(),
			"last_error":      mgr.LastError(),
			"restore_warning": mgr.RestoreWarning(),
			"hardware":        mgr.Hardware(),
			"engines":         mgr.ListEngines(),
			"models":          mgr.ListModels(),
			"runtime":         mgr.PaddleRuntimeStatus(),
			"storage":         mgr.Installer().StorageSummary(),
			"diagnostics":     mgr.Diagnostics().List(),
			"tess_langs":      ocr.TesseractLanguageArtifacts,
			"dependency_plan": ocr.BuildDependencyPlan(r.Context(), ocr.EnginePaddleOCR, mgr.Installer().BaseDir(), s.svc.Config().OCR.PythonPath),
		})

	case action == "python/select" && r.Method == http.MethodPost:
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		info, err := s.svc.SetOCRPythonPath(r.Context(), body.Path)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"python":          info,
			"dependency_plan": ocr.BuildDependencyPlan(r.Context(), ocr.EnginePaddleOCR, mgr.Installer().BaseDir(), info.Path),
		})

	case action == "requirements" && r.Method == http.MethodGet:
		id := ocr.NormalizeEngineID(r.URL.Query().Get("engine"))
		if id != ocr.EnginePaddleOCR && id != ocr.EngineEasyOCR && id != ocr.EngineDocTR {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "engine does not use a Python dependency environment"})
			return
		}
		writeJSON(w, http.StatusOK, ocr.BuildDependencyPlan(r.Context(), id, mgr.Installer().BaseDir(), s.svc.Config().OCR.PythonPath))

	case action == "dependencies/uninstall" && r.Method == http.MethodPost:
		var body struct {
			Engine string `json:"engine"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		if mgr.ActiveID() == id || mgr.Installer().IsDownloading(id) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Switch engines and wait for setup to finish before uninstalling."})
			return
		}
		var err error
		switch id {
		case ocr.EnginePaddleOCR:
			err = mgr.Installer().UninstallPaddleDependencies()
		case ocr.EngineEasyOCR, ocr.EngineDocTR:
			err = mgr.Installer().UninstallPythonDependencies(id)
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "engine does not use Python dependencies"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"engines":         mgr.ListEngines(),
			"models":          mgr.ListModels(),
			"runtime":         mgr.PaddleRuntimeStatus(),
			"dependency_plan": ocr.BuildDependencyPlan(r.Context(), id, mgr.Installer().BaseDir(), s.svc.Config().OCR.PythonPath),
			"engine_id":       id,
			"storage":         mgr.Installer().StorageSummary(),
		})

	case action == "validate-runtime" && r.Method == http.MethodPost:
		rt := ocr.ValidatePaddleRuntime(r.Context(), mgr.Installer().BaseDir())
		mgr.Diagnostics().Record(ocr.DiagnosticRecord{
			EngineID:       ocr.EnginePaddleOCR,
			Operation:      "validate_runtime",
			RuntimePath:    rt.Executable,
			RuntimeVersion: fmt.Sprintf("Python %s · Paddle %s · PaddleOCR %s · PaddleX %s", rt.PythonVersion, rt.PaddleVersion, rt.PaddleOCRVersion, rt.PaddleXVersion),
			Success:        rt.Valid,
			Reason:         rt.ErrorMessage,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"runtime":     rt,
			"engines":     mgr.ListEngines(),
			"models":      mgr.ListModels(),
			"diagnostics": mgr.Diagnostics().List(),
		})

	case action == "models/apply" && r.Method == http.MethodPost:
		var body struct {
			Engine    string `json:"engine"`
			ModelID   string `json:"model_id"`
			Profile   string `json:"profile"`
			Execution string `json:"execution"`
			Language  string `json:"language"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		prev := mgr.ActiveID()
		if err := s.svc.SwitchOCREngine(r.Context(), id, body.ModelID, ocr.EngineProfile(body.Profile), ocr.ExecutionProvider(body.Execution), body.Language); err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":           err.Error(),
				"fallback_engine": prev,
				"active_engine":   mgr.ActiveID(),
				"active_config":   mgr.ActiveConfig(),
				"engines":         mgr.ListEngines(),
				"models":          mgr.ListModels(),
				"runtime":         mgr.PaddleRuntimeStatus(),
				"diagnostics":     mgr.Diagnostics().List(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"active_engine": mgr.ActiveID(),
			"active_config": mgr.ActiveConfig(),
			"engines":       mgr.ListEngines(),
			"models":        mgr.ListModels(),
			"runtime":       mgr.PaddleRuntimeStatus(),
			"diagnostics":   mgr.Diagnostics().List(),
		})

	case action == "diagnostics" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"diagnostics": mgr.Diagnostics().List(),
		})

	case action == "diagnostics/clear" && r.Method == http.MethodPost:
		mgr.Diagnostics().Clear()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"diagnostics": mgr.Diagnostics().List(),
		})

	case action == "models" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, mgr.Installer().StorageSummary())

	case action == "models/remove" && r.Method == http.MethodPost:
		var body struct {
			Engine  string `json:"engine"`
			ModelID string `json:"model_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		if profile, ok := mgr.Installer().FindCatalogProfile(id, body.ModelID); ok {
			body.ModelID = profile.ID
		}
		if mgr.Installer().IsDownloading(id) || (mgr.ActiveID() == id && mgr.ActiveConfig().ModelID == body.ModelID) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Wait for setup to finish and switch away from this model before removing it."})
			return
		}
		if err := mgr.Installer().RemoveModel(id, body.ModelID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"engines": mgr.ListEngines(),
			"models":  mgr.ListModels(),
			"runtime": mgr.PaddleRuntimeStatus(),
			"storage": mgr.Installer().StorageSummary(),
		})

	case action == "cancel" && r.Method == http.MethodPost:
		var body struct {
			Engine string `json:"engine"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		cancelled := mgr.Installer().Cancel(id)
		writeJSON(w, http.StatusOK, map[string]any{
			"cancelled": cancelled,
			"engines":   mgr.ListEngines(),
		})

	case action == "select" && r.Method == http.MethodPost:
		var body struct {
			Engine    string `json:"engine"`
			ModelID   string `json:"model_id"`
			Profile   string `json:"profile"`
			Execution string `json:"execution"`
			Language  string `json:"language"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		prev := mgr.ActiveID()
		if err := s.svc.SwitchOCREngine(r.Context(), ocr.EngineID(body.Engine), body.ModelID, ocr.EngineProfile(body.Profile), ocr.ExecutionProvider(body.Execution), body.Language); err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":           err.Error(),
				"fallback_engine": prev,
				"active_engine":   mgr.ActiveID(),
				"active_config":   mgr.ActiveConfig(),
				"engines":         mgr.ListEngines(),
				"diagnostics":     mgr.Diagnostics().List(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"active_engine": mgr.ActiveID(),
			"active_config": mgr.ActiveConfig(),
			"engines":       mgr.ListEngines(),
			"models":        mgr.ListModels(),
			"runtime":       mgr.PaddleRuntimeStatus(),
			"diagnostics":   mgr.Diagnostics().List(),
		})

	case action == "install-dependencies" && r.Method == http.MethodPost:
		var body struct {
			Engine     string `json:"engine"`
			PythonPath string `json:"python_path"`
			Approved   bool   `json:"approved"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		if id != ocr.EnginePaddleOCR && id != ocr.EngineEasyOCR && id != ocr.EngineDocTR {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "engine does not support Python dependency installation"})
			return
		}
		if !body.Approved {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "explicit user approval is required before installing OCR dependencies"})
			return
		}
		if strings.TrimSpace(body.PythonPath) == "" || !strings.EqualFold(filepath.Clean(body.PythonPath), filepath.Clean(s.svc.Config().OCR.PythonPath)) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "select and save the Python executable before installing dependencies"})
			return
		}
		if mgr.Installer().IsDownloading(id) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("an installation for %s is already in progress", id)})
			return
		}
		go func() {
			err := mgr.Installer().InstallPythonDependencies(context.Background(), id, body.PythonPath, mgr.Diagnostics())
			msg := "OCR dependencies installed and verified"
			if err != nil {
				msg = err.Error()
				s.svc.RecordActivity("error", fmt.Sprintf("%s dependency setup failed: %s", id, msg))
			} else {
				s.svc.RecordActivity("ocr", fmt.Sprintf("%s dependencies installed and verified", id))
			}
			s.svc.Broadcast(app.ServiceEvent{Type: "ocr_engines_updated", Payload: map[string]any{
				"engines":          mgr.ListEngines(),
				"models":           mgr.ListModels(),
				"runtime":          mgr.PaddleRuntimeStatus(),
				"dependency_plan":  ocr.BuildDependencyPlan(context.Background(), id, mgr.Installer().BaseDir(), body.PythonPath),
				"storage":          mgr.Installer().StorageSummary(),
				"diagnostics":      mgr.Diagnostics().List(),
				"ready_to_default": false,
				"engine_id":        id,
				"health_message":   msg,
			}})
		}()
		writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "engine": id})
		return

	case action == "install" && r.Method == http.MethodPost:
		var body struct {
			Engine   string `json:"engine"`
			ModelID  string `json:"model_id"`
			Profile  string `json:"profile"`
			Language string `json:"language"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		if mgr.Installer().IsDownloading(id) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("a download for %s is already in progress", id)})
			return
		}

		// Resolve requested catalog profile or language pack.
		modelID := strings.TrimSpace(body.ModelID)
		if modelID == "" {
			switch id {
			case ocr.EngineTesseract:
				lang := strings.TrimSpace(body.Language)
				if lang == "" {
					lang = "eng"
				}
				modelID = "lang-" + lang
			case ocr.EnginePaddleOCR:
				if strings.EqualFold(body.Profile, string(ocr.ProfileAccuracy)) {
					modelID = "ppocr-v5-server"
				} else {
					modelID = "ppocr-v5-mobile"
				}
			}
		}

		prof, ok := mgr.Installer().FindCatalogProfile(id, modelID)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("no downloadable model profile %q found for %s", modelID, id),
			})
			return
		}

		go func() {
			if id == ocr.EnginePaddleOCR {
				err := mgr.PreparePaddle(context.Background(), prof.ID)
				activationAttempt := err == nil
				activated := false
				if err == nil {
					activated, err = s.svc.ActivatePreferredPaddle(context.Background(), prof.ID)
				}
				msg := prof.Name + " is ready to apply"
				if activated {
					msg = prof.Name + " is now active"
				}
				if err != nil {
					msg = err.Error()
					s.svc.RecordActivity("error", msg)
				} else {
					s.svc.RecordActivity("ocr", msg)
				}
				s.svc.Broadcast(app.ServiceEvent{Type: "ocr_engines_updated", Payload: map[string]any{
					"engines":           mgr.ListEngines(),
					"models":            mgr.ListModels(),
					"runtime":           mgr.PaddleRuntimeStatus(),
					"dependency_plan":   ocr.BuildDependencyPlan(context.Background(), ocr.EnginePaddleOCR, mgr.Installer().BaseDir(), s.svc.Config().OCR.PythonPath),
					"storage":           mgr.Installer().StorageSummary(),
					"diagnostics":       mgr.Diagnostics().List(),
					"ready_to_default":  err == nil && !activated,
					"activated":         activated,
					"activation_failed": activationAttempt && err != nil,
					"engine_id":         id,
					"health_message":    msg,
				}})
				return
			}

			_, err := mgr.Installer().DownloadProfile(context.Background(), id, prof.ID)
			if err != nil {
				s.svc.Broadcast(app.ServiceEvent{Type: "ocr_engines_updated", Payload: map[string]any{
					"engines":     mgr.ListEngines(),
					"storage":     mgr.Installer().StorageSummary(),
					"diagnostics": mgr.Diagnostics().List(),
				}})
				return
			}
			initCfg := ocr.EngineConfig{
				ModelsDir: mgr.Installer().BaseDir(),
				ModelID:   prof.ID,
				Profile:   prof.Profile,
				Execution: mgr.ActiveConfig().Execution,
				Language:  strings.TrimSpace(body.Language),
			}
			health, _, _ := mgr.TestEngine(context.Background(), id, initCfg, nil)
			if health.Healthy {
				s.svc.RecordActivity("ocr", fmt.Sprintf("%s initialized and ready to set as default", id))
			} else {
				s.svc.RecordActivity("ocr", fmt.Sprintf("%s models downloaded (%s)", id, health.Message))
			}
			s.svc.Broadcast(app.ServiceEvent{Type: "ocr_engines_updated", Payload: map[string]any{
				"engines":          mgr.ListEngines(),
				"storage":          mgr.Installer().StorageSummary(),
				"diagnostics":      mgr.Diagnostics().List(),
				"ready_to_default": health.Healthy,
				"engine_id":        id,
				"health_message":   health.Message,
			}})
		}()
		writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "engine": id, "model_id": prof.ID})
		return

	case action == "uninstall" && r.Method == http.MethodPost:
		var body struct {
			Engine string `json:"engine"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id := ocr.NormalizeEngineID(body.Engine)
		if mgr.ActiveID() == id || mgr.Installer().IsDownloading(id) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Switch engines and wait for setup to finish before uninstalling."})
			return
		}
		if err := mgr.Installer().Uninstall(id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "engines": mgr.ListEngines(), "models": mgr.ListModels(), "runtime": mgr.PaddleRuntimeStatus(), "storage": mgr.Installer().StorageSummary()})

	case action == "test" && r.Method == http.MethodPost:
		var body struct {
			Engine    string `json:"engine"`
			ModelID   string `json:"model_id"`
			Profile   string `json:"profile"`
			Execution string `json:"execution"`
			Language  string `json:"language"`
			CaptureID string `json:"capture_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		cfg := ocr.EngineConfig{
			ModelsDir: mgr.Installer().BaseDir(),
			ModelID:   strings.TrimSpace(body.ModelID),
			Profile:   ocr.NormalizeProfile(body.Profile),
			Execution: ocr.NormalizeExecution(body.Execution),
			Language:  strings.TrimSpace(body.Language),
		}
		img := latestImageFor(s.svc, body.CaptureID)
		usedSynthetic := false
		if img == nil {
			usedSynthetic = true
		}
		health, res, err := mgr.TestEngine(r.Context(), ocr.EngineID(body.Engine), cfg, img)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":             false,
				"health":         health,
				"error":          err.Error(),
				"used_synthetic": usedSynthetic,
				"diagnostics":    mgr.Diagnostics().List(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"health":         health,
			"result":         res,
			"model_id":       cfg.ModelID,
			"used_synthetic": usedSynthetic,
			"engines":        mgr.ListEngines(),
			"models":         mgr.ListModels(),
			"runtime":        mgr.PaddleRuntimeStatus(),
			"diagnostics":    mgr.Diagnostics().List(),
		})

	case action == "compare" && r.Method == http.MethodPost:
		var body struct {
			CaptureID string                `json:"capture_id"`
			Engines   []string              `json:"engines"`
			Targets   []ocr.BenchmarkTarget `json:"targets"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		img := latestImageFor(s.svc, body.CaptureID)
		if img == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no capture available yet; capture a region first to compare OCR engines"})
			return
		}
		var comp *ocr.ComparisonResult
		if len(body.Targets) > 0 {
			comp = mgr.BenchmarkTargets(r.Context(), img, body.Targets, s.defaultOCROptions())
		} else {
			if len(body.Engines) == 0 {
				body.Engines = []string{string(mgr.ActiveID())}
			}
			ids := make([]ocr.EngineID, len(body.Engines))
			for i, e := range body.Engines {
				ids[i] = ocr.NormalizeEngineID(e)
			}
			comp = mgr.Benchmark(r.Context(), img, ids, s.defaultOCROptions())
		}
		writeJSON(w, http.StatusOK, comp)

	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "ocr endpoint not found"})
	}
}

func (s *Server) defaultOCROptions() document.OCROptions {
	cfg := s.svc.Config()
	return document.OCROptions{
		Language:   cfg.OCR.Language,
		Preprocess: cfg.Preprocess,
	}
}

func latestImageFor(svc *app.Service, captureID string) image.Image {
	if captureID != "" {
		if rec := svc.FindCapture(captureID); rec != nil && rec.Image != nil {
			return rec.Image
		}
	}
	if last := svc.LastResult(); last != nil {
		return last.Image
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func isLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (s *Server) EnableUpdates(ctx context.Context, stop func()) {
	s.updates = updater.New(ctx, app.Version, func(status updater.Status) {
		s.svc.Broadcast(app.ServiceEvent{Type: "updates", Payload: status})
	}, stop)
	go s.updates.Run()
}
func (s *Server) updateStatus() any {
	if s.updates == nil {
		return nil
	}
	return s.updates.Status()
}
