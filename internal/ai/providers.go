package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// ErrConsentRequired is returned when an external AI provider is invoked without explicit consent.
var ErrConsentRequired = errors.New("external AI provider requires explicit user consent")

// NoOpProvider is the default offline AI provider when AI enhancement is disabled.
type NoOpProvider struct{}

func NewNoOpProvider() *NoOpProvider { return &NoOpProvider{} }

func (*NoOpProvider) Name() string     { return "none" }
func (*NoOpProvider) Available() bool  { return false }
func (*NoOpProvider) IsExternal() bool { return false }
func (*NoOpProvider) Enhance(context.Context, *models.Document, document.AIRequest) (*models.EnhancedDocument, error) {
	return nil, errors.New("no AI provider configured")
}

// OpenAICompatConfig configures a local or remote OpenAI-compatible chat completions endpoint
// (e.g., Ollama, LM Studio, llama.cpp server, or an external API).
type OpenAICompatConfig struct {
	Name      string
	Endpoint  string // e.g. "http://127.0.0.1:11434/v1/chat/completions"
	Model     string
	APIKey    string
	APIKeyEnv string
	Timeout   time.Duration
}

// OpenAICompatProvider implements document.AIProvider over HTTP chat completions.
// It only transmits structured OCR text/JSON — never raw screenshot images.
type OpenAICompatProvider struct {
	cfg      OpenAICompatConfig
	external bool
	client   *http.Client
}

// NewOpenAICompatProvider constructs an AI provider for any OpenAI-compatible endpoint.
func NewOpenAICompatProvider(cfg OpenAICompatConfig) *OpenAICompatProvider {
	if cfg.Name == "" {
		cfg.Name = "openai_compat"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.APIKey == "" && cfg.APIKeyEnv != "" {
		cfg.APIKey = os.Getenv(cfg.APIKeyEnv)
	}
	return &OpenAICompatProvider{
		cfg:      cfg,
		external: isExternalEndpoint(cfg.Endpoint),
		client:   &http.Client{Timeout: cfg.Timeout},
	}
}

// Ensure OpenAICompatProvider satisfies document.AIProvider.
var _ document.AIProvider = (*OpenAICompatProvider)(nil)

func (p *OpenAICompatProvider) Name() string     { return p.cfg.Name }
func (p *OpenAICompatProvider) IsExternal() bool { return p.external }
func (p *OpenAICompatProvider) Available() bool {
	return strings.TrimSpace(p.cfg.Endpoint) != "" && strings.TrimSpace(p.cfg.Model) != ""
}

// Enhance sends the structured document text (never screenshot pixels) to the configured
// endpoint and returns a separate EnhancedDocument without modifying the original doc.
func (p *OpenAICompatProvider) Enhance(ctx context.Context, doc *models.Document, req document.AIRequest) (*models.EnhancedDocument, error) {
	if !p.Available() {
		return nil, fmt.Errorf("AI provider %q is missing endpoint or model configuration", p.cfg.Name)
	}
	if p.external && !req.AllowExternal {
		return nil, ErrConsentRequired
	}
	if doc == nil {
		return nil, errors.New("document is nil")
	}

	payloadJSON, err := buildPromptPayload(doc, req)
	if err != nil {
		return nil, err
	}

	systemPrompt := strings.Join([]string{
		"You are an OCR post-processing assistant for Pixel to Structure.",
		"Rules:",
		"1. Do NOT invent missing text or table cell values.",
		"2. Correct only obvious OCR character errors.",
		"3. Preserve original structure and improve Markdown formatting.",
		"4. Return valid JSON with keys: {\"markdown\": \"...\", \"notes\": [\"...\"]}.",
	}, "\n")

	bodyObj := map[string]any{
		"model":       p.cfg.Model,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": payloadJSON},
		},
	}
	bodyBytes, err := json.Marshal(bodyObj)
	if err != nil {
		return nil, fmt.Errorf("marshal AI request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.Endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build AI HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("AI request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read AI response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AI provider returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode AI response JSON: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("AI response contained no choices")
	}

	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	enhanced := &models.EnhancedDocument{
		Provider:    p.cfg.Name,
		Model:       p.cfg.Model,
		GeneratedAt: time.Now().UTC(),
	}

	var inner struct {
		Markdown string   `json:"markdown"`
		Notes    []string `json:"notes"`
	}
	cleanContent := stripJSONFence(content)
	if err := json.Unmarshal([]byte(cleanContent), &inner); err == nil && inner.Markdown != "" {
		enhanced.Markdown = inner.Markdown
		enhanced.Notes = inner.Notes
	} else {
		enhanced.Markdown = content
		enhanced.Notes = []string{"provider returned plain markdown instead of structured JSON wrapper"}
	}
	return enhanced, nil
}

func buildPromptPayload(doc *models.Document, req document.AIRequest) (string, error) {
	// Only transmit element types, text, tables, and metadata — never image bytes.
	type slimElem struct {
		ID       string             `json:"id"`
		Type     models.ElementType `json:"type"`
		Text     string             `json:"text"`
		Table    *models.TableData  `json:"table,omitempty"`
		Metadata map[string]any     `json:"metadata,omitempty"`
	}
	elems := make([]slimElem, 0, len(doc.Elements))
	for _, el := range doc.Elements {
		elems = append(elems, slimElem{
			ID:       el.ID,
			Type:     el.Type,
			Text:     el.Text,
			Table:    el.Table,
			Metadata: el.Metadata,
		})
	}
	envelope := map[string]any{
		"tasks": map[string]bool{
			"fix_ocr_errors":   req.FixOCRErrors,
			"improve_tables":   req.ImproveTables,
			"detect_languages": req.DetectLanguages,
			"developer_mode":   req.DeveloperMode,
		},
		"elements": elems,
	}
	b, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func stripJSONFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

func isExternalEndpoint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return true
	}
	host := strings.ToLower(u.Hostname())
	return host != "localhost" && host != "127.0.0.1" && host != "::1"
}
