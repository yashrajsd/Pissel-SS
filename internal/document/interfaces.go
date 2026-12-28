package document

import (
	"context"
	"image"

	"github.com/yashrajsd/pissel/pkg/models"
)

// CaptureResult holds an in-memory screenshot capture and its virtual-screen bounds.
type CaptureResult struct {
	Image        image.Image
	ScreenRegion models.BoundingBox
	DPIScale     float64
}

// CaptureProvider captures screen regions into memory without persisting files.
type CaptureProvider interface {
	// CaptureInteractive opens the region selection overlay and returns the selected image.
	CaptureInteractive(ctx context.Context) (*CaptureResult, error)
	// CaptureRegion captures an explicit virtual-screen rectangle.
	CaptureRegion(ctx context.Context, region models.BoundingBox) (*CaptureResult, error)
}

// PreprocessOptions controls optional image preprocessing prior to OCR.
type PreprocessOptions struct {
	Auto           bool    `json:"auto"`
	Grayscale      bool    `json:"grayscale"`
	UpscaleFactor  float64 `json:"upscale_factor"`
	Contrast       float64 `json:"contrast"` // 1.0 = unchanged
	Denoise        bool    `json:"denoise"`
	MinDimensionPx int     `json:"min_dimension_px"`
}

// DefaultPreprocessOptions returns conservative preprocessing settings that avoid unnecessary work.
func DefaultPreprocessOptions() PreprocessOptions {
	return PreprocessOptions{
		Auto:           true,
		Grayscale:      false,
		UpscaleFactor:  1.0,
		Contrast:       1.0,
		Denoise:        false,
		MinDimensionPx: 0,
	}
}

// OCROptions configures a single OCR recognition pass.
type OCROptions struct {
	Language   string            `json:"language"`
	Preprocess PreprocessOptions `json:"preprocess"`
}

// OCREngine extracts raw text, lines, words, and bounding boxes from an image.
type OCREngine interface {
	Name() string
	Recognize(ctx context.Context, img image.Image, opts OCROptions) (*models.OCRResult, error)
}

// LayoutProcessor transforms raw OCR results into a structured Document with reading order.
type LayoutProcessor interface {
	Process(ctx context.Context, raw *models.OCRResult) (*models.Document, error)
}

// ClassifyOptions configures semantic element classification.
type ClassifyOptions struct {
	DeveloperMode bool `json:"developer_mode"`
}

// ElementClassifier refines element types and attaches semantic metadata (e.g., code language).
type ElementClassifier interface {
	Classify(ctx context.Context, doc *models.Document, opts ClassifyOptions) error
}

// AIRequest configures an optional AI enhancement pass.
type AIRequest struct {
	DeveloperMode   bool `json:"developer_mode"`
	AllowExternal   bool `json:"allow_external"`
	ImproveTables   bool `json:"improve_tables"`
	FixOCRErrors    bool `json:"fix_ocr_errors"`
	DetectLanguages bool `json:"detect_languages"`
	IncludeMarkdown bool `json:"include_markdown"`
}

// AIProvider optionally enhances a structured document without mutating original OCR data.
type AIProvider interface {
	Name() string
	Available() bool
	IsExternal() bool
	Enhance(ctx context.Context, doc *models.Document, req AIRequest) (*models.EnhancedDocument, error)
}

// DocumentExporter serializes a structured Document to an output format.
type DocumentExporter interface {
	Format() string
	FileExtension() string
	Export(doc *models.Document) ([]byte, error)
}

// ClipboardService writes text content to the system clipboard.
type ClipboardService interface {
	CopyText(text string) error
}
