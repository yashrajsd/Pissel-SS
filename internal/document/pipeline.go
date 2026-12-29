package document

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/yashrajsd/pissel/pkg/models"
)

// Pipeline executes OCR -> layout -> classification -> optional AI enhancement.
type Pipeline struct {
	OCR        OCREngine
	Layout     LayoutProcessor
	Classifier ElementClassifier
	AI         AIProvider
}

// PipelineOptions controls a single pipeline execution.
type PipelineOptions struct {
	OCR      OCROptions
	Classify ClassifyOptions
	EnableAI bool
	AI       AIRequest
	Source   *models.SourceInfo
}

// Run processes an in-memory image into a structured Document while keeping RawOCR immutable.
func (p *Pipeline) Run(ctx context.Context, img image.Image, opts PipelineOptions) (*models.Document, error) {
	if p == nil {
		return nil, fmt.Errorf("pipeline is nil")
	}
	if p.OCR == nil {
		return nil, fmt.Errorf("OCR engine is not configured")
	}
	if p.Layout == nil {
		return nil, fmt.Errorf("layout processor is not configured")
	}
	if img == nil {
		return nil, fmt.Errorf("input image is nil")
	}

	totalStart := time.Now()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	raw, err := p.OCR.Recognize(ctx, img, opts.OCR)
	if err != nil {
		return nil, fmt.Errorf("ocr failed: %w", err)
	}
	if raw == nil {
		bounds := img.Bounds()
		raw = &models.OCRResult{
			Engine:      p.OCR.Name(),
			Language:    opts.OCR.Language,
			ImageWidth:  bounds.Dx(),
			ImageHeight: bounds.Dy(),
		}
	}

	layoutStart := time.Now()
	doc, err := p.Layout.Process(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("layout analysis failed: %w", err)
	}
	layoutDur := time.Since(layoutStart)

	if doc.SchemaVersion == "" {
		doc.SchemaVersion = models.CurrentSchemaVersion
	}
	doc.RawOCR = cloneOCRResult(raw)
	doc.Source = opts.Source

	if p.Classifier != nil {
		if err := p.Classifier.Classify(ctx, doc, opts.Classify); err != nil {
			return nil, fmt.Errorf("classification failed: %w", err)
		}
	}

	doc.Metadata.OCREngine = raw.Engine
	doc.Metadata.OCRLanguage = raw.Language
	doc.Metadata.DeveloperMode = opts.Classify.DeveloperMode
	doc.Metadata.OCRDurationMs = raw.DurationMs
	doc.Metadata.LayoutDurationMs = layoutDur.Milliseconds()
	doc.Metadata.AverageConfidence = computeAverageConfidence(doc, raw)
	doc.Metadata.ProcessedAt = time.Now().UTC()

	if opts.EnableAI && p.AI != nil {
		if !p.AI.Available() {
			doc.Metadata.Warnings = append(doc.Metadata.Warnings,
				fmt.Sprintf("AI provider %q is not available; kept offline result", p.AI.Name()))
		} else if p.AI.IsExternal() && !opts.AI.AllowExternal {
			doc.Metadata.Warnings = append(doc.Metadata.Warnings,
				fmt.Sprintf("External AI provider %q skipped because user consent is not enabled", p.AI.Name()))
		} else {
			enhanced, err := p.AI.Enhance(ctx, CloneDocument(doc), opts.AI)
			if err != nil {
				doc.Metadata.Warnings = append(doc.Metadata.Warnings,
					fmt.Sprintf("AI enhancement failed: %v", err))
			} else if enhanced != nil {
				doc.Enhanced = enhanced
				doc.Metadata.AIEnhanced = true
				doc.Metadata.AIProvider = enhanced.Provider
			}
		}
	}

	doc.Metadata.TotalDurationMs = time.Since(totalStart).Milliseconds()
	return doc, nil
}

func computeAverageConfidence(doc *models.Document, raw *models.OCRResult) float64 {
	if raw != nil && raw.Confidence > 0 {
		return raw.Confidence
	}
	var sum float64
	var count int
	models.WalkElements(doc.Elements, func(el *models.Element, _ int) {
		if el.Type == models.ElementSection {
			return
		}
		if el.Confidence > 0 {
			sum += el.Confidence
			count++
		}
	})
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

func cloneOCRResult(src *models.OCRResult) *models.OCRResult {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Lines != nil {
		cp.Lines = make([]models.OCRLine, len(src.Lines))
		for i, line := range src.Lines {
			lcp := line
			if line.Words != nil {
				lcp.Words = make([]models.OCRWord, len(line.Words))
				copy(lcp.Words, line.Words)
			}
			cp.Lines[i] = lcp
		}
	}
	return &cp
}

// CloneDocument returns a deep copy of doc so enhancement passes cannot mutate the original.
func CloneDocument(src *models.Document) *models.Document {
	if src == nil {
		return nil
	}
	cp := *src
	cp.RawOCR = cloneOCRResult(src.RawOCR)
	if src.Elements != nil {
		cp.Elements = make([]*models.Element, len(src.Elements))
		for i, el := range src.Elements {
			cp.Elements[i] = cloneElement(el)
		}
	}
	if src.Source != nil {
		s := *src.Source
		if s.ScreenRegion != nil {
			r := *s.ScreenRegion
			s.ScreenRegion = &r
		}
		cp.Source = &s
	}
	if src.Metadata.PreprocessingSteps != nil {
		cp.Metadata.PreprocessingSteps = append([]string(nil), src.Metadata.PreprocessingSteps...)
	}
	if src.Metadata.Warnings != nil {
		cp.Metadata.Warnings = append([]string(nil), src.Metadata.Warnings...)
	}
	return &cp
}

func cloneElement(src *models.Element) *models.Element {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Metadata != nil {
		cp.Metadata = make(map[string]any, len(src.Metadata))
		for k, v := range src.Metadata {
			cp.Metadata[k] = v
		}
	}
	if src.Children != nil {
		cp.Children = make([]*models.Element, len(src.Children))
		for i, ch := range src.Children {
			cp.Children[i] = cloneElement(ch)
		}
	}
	if src.Table != nil {
		t := *src.Table
		if src.Table.Rows != nil {
			t.Rows = make([][]models.TableCell, len(src.Table.Rows))
			for r, row := range src.Table.Rows {
				rcp := make([]models.TableCell, len(row))
				copy(rcp, row)
				t.Rows[r] = rcp
			}
		}
		cp.Table = &t
	}
	return &cp
}
