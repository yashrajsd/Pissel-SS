package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// ToolDefinition describes an MCP tool exposed by tools/list.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolDefinitions returns the 6 scoped tools exposed by Pixel to Structure.
// No arbitrary filesystem or shell execution tools are exposed.
func ToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "capture_screen",
			Description: "Request user approval to select and capture a screen region, run offline OCR and layout analysis, and return structured context.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reason": map[string]any{
						"type":        "string",
						"description": "Brief explanation shown to the user explaining why a fresh screen capture is requested.",
					},
				},
			},
		},
		{
			Name:        "get_selected_region",
			Description: "Return the most recently captured screen region's bounds and structured context without taking a new screenshot.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "extract_screen_context",
			Description: "Request user approval to capture a region and return extracted OCR text, document hierarchy, Markdown, and JSON metadata.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"format": map[string]any{
						"type":        "string",
						"enum":        []string{"markdown", "json", "both"},
						"description": "Preferred output representation (defaults to both).",
					},
					"reason": map[string]any{
						"type":        "string",
						"description": "Brief explanation shown in the user approval prompt.",
					},
				},
			},
		},
		{
			Name:        "get_last_capture",
			Description: "Retrieve the most recent structured capture document (Markdown and JSON) from the local session.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "export_capture",
			Description: "Export the most recent capture as either Markdown or structured JSON.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"format": map[string]any{
						"type":        "string",
						"enum":        []string{"markdown", "json"},
						"description": "Export format: 'markdown' or 'json'.",
					},
				},
				"required": []string{"format"},
			},
		},
		{
			Name:        "get_capture_metadata",
			Description: "Return dimensions, detected element count, OCR confidence, engine info, and processing timings for the latest capture.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}
}

func (m *Manager) callTool(ctx context.Context, clientName, name string, rawArgs json.RawMessage) (map[string]any, error) {
	if m.provider == nil {
		return nil, errors.New("capture service is not available")
	}

	switch name {
	case "capture_screen":
		var args struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if err := m.requestCaptureApproval(ctx, name, clientName, args.Reason); err != nil {
			return nil, err
		}
		snap, err := m.provider.TriggerCapture(ctx)
		if err != nil {
			return nil, fmt.Errorf("capture failed: %w", err)
		}
		return formatSnapshotResponse(snap, "both"), nil

	case "extract_screen_context":
		var args struct {
			Format string `json:"format"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		fmtMode := strings.ToLower(strings.TrimSpace(args.Format))
		if fmtMode == "" {
			fmtMode = "both"
		}
		if fmtMode != "markdown" && fmtMode != "json" && fmtMode != "both" {
			return nil, fmt.Errorf("unsupported format %q (expected markdown, json, or both)", args.Format)
		}
		if err := m.requestCaptureApproval(ctx, name, clientName, args.Reason); err != nil {
			return nil, err
		}
		snap, err := m.provider.TriggerCapture(ctx)
		if err != nil {
			return nil, fmt.Errorf("capture failed: %w", err)
		}
		return formatSnapshotResponse(snap, fmtMode), nil

	case "get_selected_region":
		snap := m.provider.LastSnapshot()
		if snap == nil || snap.Document == nil {
			return nil, errors.New("no capture available yet; capture a screen region in Pixel to Structure first")
		}
		payload := map[string]any{
			"id":            snap.ID,
			"screen_region": snap.ScreenRegion,
			"width":         snap.Document.Width,
			"height":        snap.Document.Height,
			"markdown":      snap.Markdown,
			"captured_at":   snap.CapturedAt,
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		return textResult(string(b)), nil

	case "get_last_capture":
		snap := m.provider.LastSnapshot()
		if snap == nil || snap.Document == nil {
			return nil, errors.New("no capture available yet; capture a screen region in Pixel to Structure first")
		}
		return formatSnapshotResponse(snap, "both"), nil

	case "export_capture":
		var args struct {
			Format string `json:"format"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		snap := m.provider.LastSnapshot()
		if snap == nil || snap.Document == nil {
			return nil, errors.New("no capture available yet; capture a screen region in Pixel to Structure first")
		}
		switch strings.ToLower(strings.TrimSpace(args.Format)) {
		case "markdown", "md":
			return textResult(snap.Markdown), nil
		case "json":
			return textResult(snap.JSON), nil
		default:
			return nil, fmt.Errorf("unsupported export format %q (expected 'markdown' or 'json')", args.Format)
		}

	case "get_capture_metadata":
		snap := m.provider.LastSnapshot()
		if snap == nil || snap.Document == nil {
			return nil, errors.New("no capture available yet; capture a screen region in Pixel to Structure first")
		}
		doc := snap.Document
		counts := make(map[string]int)
		total := 0
		models.WalkElements(doc.Elements, func(el *models.Element, _ int) {
			total++
			counts[string(el.Type)]++
		})
		meta := map[string]any{
			"id":                 snap.ID,
			"width":              doc.Width,
			"height":             doc.Height,
			"top_level_elements": len(doc.Elements),
			"total_elements":     total,
			"element_counts":     counts,
			"screen_region":      snap.ScreenRegion,
			"captured_at":        snap.CapturedAt,
			"processing":         doc.Metadata,
		}
		b, _ := json.MarshalIndent(meta, "", "  ")
		return textResult(string(b)), nil

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func formatSnapshotResponse(snap *CaptureSnapshot, mode string) map[string]any {
	switch mode {
	case "markdown":
		return textResult(snap.Markdown)
	case "json":
		return textResult(snap.JSON)
	default:
		content := []map[string]string{
			{"type": "text", "text": snap.Markdown},
			{"type": "text", "text": snap.JSON},
		}
		return map[string]any{"content": content}
	}
}

func textResult(text string) map[string]any {
	return map[string]any{
		"content": []map[string]string{
			{"type": "text", "text": text},
		},
	}
}
