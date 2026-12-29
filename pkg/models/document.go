package models

import "time"

// BoundingBox represents an axis-aligned rectangle in original screenshot pixel coordinates.
type BoundingBox struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Right returns the exclusive right edge X coordinate.
func (b BoundingBox) Right() int { return b.X + b.Width }

// Bottom returns the exclusive bottom edge Y coordinate.
func (b BoundingBox) Bottom() int { return b.Y + b.Height }

// CenterX returns the horizontal center coordinate.
func (b BoundingBox) CenterX() float64 { return float64(b.X) + float64(b.Width)/2.0 }

// CenterY returns the vertical center coordinate.
func (b BoundingBox) CenterY() float64 { return float64(b.Y) + float64(b.Height)/2.0 }

// Area returns the rectangle area in square pixels (0 if width or height is non-positive).
func (b BoundingBox) Area() int {
	if b.Width <= 0 || b.Height <= 0 {
		return 0
	}
	return b.Width * b.Height
}

// IsEmpty reports whether the box has non-positive width or height.
func (b BoundingBox) IsEmpty() bool { return b.Width <= 0 || b.Height <= 0 }

// Union returns the smallest BoundingBox enclosing both b and other.
func (b BoundingBox) Union(other BoundingBox) BoundingBox {
	if b.IsEmpty() {
		return other
	}
	if other.IsEmpty() {
		return b
	}
	minX := b.X
	if other.X < minX {
		minX = other.X
	}
	minY := b.Y
	if other.Y < minY {
		minY = other.Y
	}
	maxX := b.Right()
	if other.Right() > maxX {
		maxX = other.Right()
	}
	maxY := b.Bottom()
	if other.Bottom() > maxY {
		maxY = other.Bottom()
	}
	return BoundingBox{
		X:      minX,
		Y:      minY,
		Width:  maxX - minX,
		Height: maxY - minY,
	}
}

// Intersects reports whether two non-empty bounding boxes overlap.
func (b BoundingBox) Intersects(other BoundingBox) bool {
	if b.IsEmpty() || other.IsEmpty() {
		return false
	}
	return b.X < other.Right() && other.X < b.Right() &&
		b.Y < other.Bottom() && other.Y < b.Bottom()
}

// VerticalOverlap returns the pixel overlap between b and other along the Y axis.
func (b BoundingBox) VerticalOverlap(other BoundingBox) int {
	top := b.Y
	if other.Y > top {
		top = other.Y
	}
	bottom := b.Bottom()
	if other.Bottom() < bottom {
		bottom = other.Bottom()
	}
	if bottom <= top {
		return 0
	}
	return bottom - top
}

// VerticalOverlapRatio returns the vertical overlap divided by the smaller box height.
func (b BoundingBox) VerticalOverlapRatio(other BoundingBox) float64 {
	minH := b.Height
	if other.Height < minH {
		minH = other.Height
	}
	if minH <= 0 {
		return 0
	}
	return float64(b.VerticalOverlap(other)) / float64(minH)
}

// HorizontalGap returns the horizontal gap between b and other (negative if overlapping).
func (b BoundingBox) HorizontalGap(other BoundingBox) int {
	if b.Right() <= other.X {
		return other.X - b.Right()
	}
	if other.Right() <= b.X {
		return b.X - other.Right()
	}
	// Overlapping horizontally: return negative overlap width.
	left := b.X
	if other.X > left {
		left = other.X
	}
	right := b.Right()
	if other.Right() < right {
		right = other.Right()
	}
	return -(right - left)
}

// UnionBoxes returns the bounding box covering all provided boxes.
func UnionBoxes(boxes []BoundingBox) BoundingBox {
	var out BoundingBox
	for _, b := range boxes {
		out = out.Union(b)
	}
	return out
}

// ElementType identifies the semantic role of a structured document element.
type ElementType string

const (
	ElementSection   ElementType = "section"
	ElementHeading   ElementType = "heading"
	ElementParagraph ElementType = "paragraph"
	ElementCode      ElementType = "code"
	ElementList      ElementType = "list"
	ElementTable     ElementType = "table"
	ElementWarning   ElementType = "warning"
	ElementTerminal  ElementType = "terminal"
	ElementLink      ElementType = "link"
	ElementUnknown   ElementType = "unknown"
)

// TableCell represents a single cell in a reconstructed table.
type TableCell struct {
	Text       string      `json:"text"`
	BBox       BoundingBox `json:"bbox"`
	Row        int         `json:"row"`
	Col        int         `json:"col"`
	Confidence float64     `json:"confidence"`
}

// TableData holds structured rows and columns for a table element.
type TableData struct {
	HasHeader bool          `json:"has_header"`
	Rows      [][]TableCell `json:"rows"`
	NumRows   int           `json:"num_rows"`
	NumCols   int           `json:"num_cols"`
	Uncertain bool          `json:"uncertain,omitempty"`
}

// Element represents a node in the hierarchical structured document.
type Element struct {
	ID         string         `json:"id"`
	Type       ElementType    `json:"type"`
	Text       string         `json:"text"`
	BBox       BoundingBox    `json:"bbox"`
	Confidence float64        `json:"confidence"`
	Children   []*Element     `json:"children,omitempty"`
	Table      *TableData     `json:"table,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

// SetMeta sets a metadata key on the element, initializing the map if needed.
func (e *Element) SetMeta(key string, val any) {
	if e.Metadata == nil {
		e.Metadata = make(map[string]any)
	}
	e.Metadata[key] = val
}

// GetMetaString returns a string metadata value or "" if absent or non-string.
func (e *Element) GetMetaString(key string) string {
	if e.Metadata == nil {
		return ""
	}
	s, _ := e.Metadata[key].(string)
	return s
}

// GetMetaInt returns an int metadata value or 0 if absent or non-numeric.
func (e *Element) GetMetaInt(key string) int {
	if e.Metadata == nil {
		return 0
	}
	switch v := e.Metadata[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	default:
		return 0
	}
}

// OCRWord is an individual word returned by an OCR engine, in original image coordinates.
type OCRWord struct {
	Text       string      `json:"text"`
	BBox       BoundingBox `json:"bbox"`
	Confidence float64     `json:"confidence"`
}

// OCRLine is a single line of text returned by an OCR engine.
type OCRLine struct {
	Text       string      `json:"text"`
	BBox       BoundingBox `json:"bbox"`
	Confidence float64     `json:"confidence"`
	Words      []OCRWord   `json:"words,omitempty"`
}

// OCRResult holds immutable raw OCR output before layout analysis or enhancement.
type OCRResult struct {
	Engine             string      `json:"engine"`
	EngineVersion      string      `json:"engine_version,omitempty"`
	Language           string      `json:"language,omitempty"`
	ExecutionProvider  string      `json:"execution_provider,omitempty"` // "cpu", "gpu", "native"
	ImageWidth         int         `json:"image_width"`
	ImageHeight        int         `json:"image_height"`
	FullText           string      `json:"full_text"`
	BBox               BoundingBox `json:"bbox,omitempty"`
	Lines              []OCRLine   `json:"lines"`
	TextAngle          float64     `json:"text_angle,omitempty"`
	Confidence         float64     `json:"confidence"`
	ConfidenceReported bool        `json:"confidence_reported"`
	DurationMs         int64       `json:"duration_ms"`
}

// SourceInfo records where a document originated without storing image bytes.
type SourceInfo struct {
	Kind          string       `json:"kind"` // e.g. "screen_capture", "image_file"
	ScreenRegion  *BoundingBox `json:"screen_region,omitempty"`
	FilePath      string       `json:"file_path,omitempty"`
	DPIScale      float64      `json:"dpi_scale,omitempty"`
	CapturedAt    time.Time    `json:"captured_at"`
	PersistedFile bool         `json:"persisted_file"`
}

// ProcessingMetadata records how the document was processed.
type ProcessingMetadata struct {
	OCREngine          string    `json:"ocr_engine"`
	OCRLanguage        string    `json:"ocr_language,omitempty"`
	PreprocessingSteps []string  `json:"preprocessing_steps,omitempty"`
	DeveloperMode      bool      `json:"developer_mode"`
	AIEnhanced         bool      `json:"ai_enhanced"`
	AIProvider         string    `json:"ai_provider,omitempty"`
	OCRDurationMs      int64     `json:"ocr_duration_ms"`
	LayoutDurationMs   int64     `json:"layout_duration_ms"`
	TotalDurationMs    int64     `json:"total_duration_ms"`
	AverageConfidence  float64   `json:"average_confidence"`
	ProcessedAt        time.Time `json:"processed_at"`
	Warnings           []string  `json:"warnings,omitempty"`
}

// EnhancedDocument stores optional AI-enhanced output separately from original OCR.
type EnhancedDocument struct {
	Provider    string     `json:"provider"`
	Model       string     `json:"model,omitempty"`
	Markdown    string     `json:"markdown,omitempty"`
	Elements    []*Element `json:"elements,omitempty"`
	Notes       []string   `json:"notes,omitempty"`
	GeneratedAt time.Time  `json:"generated_at"`
}

// Document is the top-level structured representation of a captured region.
type Document struct {
	SchemaVersion string             `json:"schema_version"`
	Width         int                `json:"width"`
	Height        int                `json:"height"`
	Elements      []*Element         `json:"elements"`
	RawOCR        *OCRResult         `json:"raw_ocr,omitempty"`
	Metadata      ProcessingMetadata `json:"metadata"`
	Source        *SourceInfo        `json:"source,omitempty"`
	Enhanced      *EnhancedDocument  `json:"enhanced,omitempty"`
}

// WalkElements traverses a hierarchical element slice in depth-first pre-order,
// invoking fn with each non-nil element and its nesting depth (0 for top-level).
func WalkElements(elements []*Element, fn func(el *Element, depth int)) {
	var walk func([]*Element, int)
	walk = func(list []*Element, depth int) {
		for _, el := range list {
			if el == nil {
				continue
			}
			fn(el, depth)
			if len(el.Children) > 0 {
				walk(el.Children, depth+1)
			}
		}
	}
	walk(elements, 0)
}

// FlattenElements returns all non-nil elements in depth-first pre-order.
func FlattenElements(elements []*Element) []*Element {
	var out []*Element
	WalkElements(elements, func(el *Element, _ int) {
		out = append(out, el)
	})
	return out
}

// CurrentSchemaVersion identifies the current JSON schema version.
const CurrentSchemaVersion = "1.0"
