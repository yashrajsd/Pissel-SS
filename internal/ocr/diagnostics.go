package ocr

import (
	"log/slog"
	"strings"
	"sync"
	"time"
)

const (
	maxDiagnosticRecords = 50
	maxStderrTailBytes   = 4096
)

// DiagnosticRecord captures actionable OCR runtime, model initialization, or inference
// telemetry without leaking unrelated local system secrets.
type DiagnosticRecord struct {
	ID             int64     `json:"id"`
	Timestamp      time.Time `json:"timestamp"`
	EngineID       EngineID  `json:"engine_id"`
	ModelID        string    `json:"model_id,omitempty"`
	Operation      string    `json:"operation"` // "install_runtime", "extract_model", "init_model", "health_check", "recognize", "switch_model"
	RuntimePath    string    `json:"runtime_path,omitempty"`
	ModelDir       string    `json:"model_dir,omitempty"`
	RuntimeVersion string    `json:"runtime_version,omitempty"`
	ExitCode       *int      `json:"exit_code,omitempty"`
	Stderr         string    `json:"stderr,omitempty"`
	InitDurationMs int64     `json:"init_duration_ms,omitempty"`
	DurationMs     int64     `json:"duration_ms,omitempty"`
	Success        bool      `json:"success"`
	Reason         string    `json:"reason,omitempty"`
}

// DiagnosticLog maintains a thread-safe ring buffer of recent OCR diagnostic entries.
type DiagnosticLog struct {
	mu      sync.RWMutex
	seq     int64
	entries []DiagnosticRecord
	logger  *slog.Logger
}

// NewDiagnosticLog constructs a DiagnosticLog optionally forwarding entries to logger.
func NewDiagnosticLog(logger *slog.Logger) *DiagnosticLog {
	return &DiagnosticLog{logger: logger}
}

func (d *DiagnosticLog) SetLogger(logger *slog.Logger) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.logger = logger
	d.mu.Unlock()
}

// Record appends rec (sanitizing/bounding stderr) and logs failures cleanly via slog.
func (d *DiagnosticLog) Record(rec DiagnosticRecord) DiagnosticRecord {
	if d == nil {
		return rec
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	rec.Stderr = tailTruncate(rec.Stderr, maxStderrTailBytes)
	rec.Reason = tailTruncate(strings.TrimSpace(rec.Reason), 1024)

	d.mu.Lock()
	d.seq++
	rec.ID = d.seq
	d.entries = append([]DiagnosticRecord{rec}, d.entries...)
	if len(d.entries) > maxDiagnosticRecords {
		d.entries = d.entries[:maxDiagnosticRecords]
	}
	lg := d.logger
	d.mu.Unlock()

	if lg != nil {
		attrs := []any{
			"engine", rec.EngineID,
			"model_id", rec.ModelID,
			"op", rec.Operation,
			"runtime_path", rec.RuntimePath,
			"model_dir", rec.ModelDir,
			"runtime_version", rec.RuntimeVersion,
			"init_ms", rec.InitDurationMs,
			"duration_ms", rec.DurationMs,
		}
		if rec.ExitCode != nil {
			attrs = append(attrs, "exit_code", *rec.ExitCode)
		}
		if rec.Stderr != "" {
			attrs = append(attrs, "stderr", rec.Stderr)
		}
		if rec.Success {
			lg.Info("ocr diagnostic", attrs...)
		} else {
			attrs = append(attrs, "reason", rec.Reason)
			lg.Error("ocr diagnostic failure", attrs...)
		}
	}
	return rec
}

// List returns recent diagnostic records (newest first).
func (d *DiagnosticLog) List() []DiagnosticRecord {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]DiagnosticRecord, len(d.entries))
	copy(out, d.entries)
	return out
}

// LatestForEngine returns the newest diagnostic entry for engineID, if any.
func (d *DiagnosticLog) LatestForEngine(engineID EngineID) (DiagnosticRecord, bool) {
	if d == nil {
		return DiagnosticRecord{}, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, e := range d.entries {
		if e.EngineID == engineID {
			return e, true
		}
	}
	return DiagnosticRecord{}, false
}

// Clear empties the in-memory diagnostic ring buffer.
func (d *DiagnosticLog) Clear() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.entries = nil
	d.mu.Unlock()
}

func tailTruncate(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	return "…" + s[len(s)-maxBytes:]
}

func intPtr(v int) *int { return &v }
