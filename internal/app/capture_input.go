package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

const (
	inputAsk   = "ask"
	inputOCR   = "ocr"
	inputImage = "image"
)

// Use only the configured local recognizer. Bypass the capture history,
// clipboard, export pipeline and optional AI enhancement.
func (s *Service) selectionText(ctx context.Context, img image.Image) (string, error) {
	cfg := s.Config()
	result, err := s.pipeline.OCR.Recognize(ctx, img, document.OCROptions{Language: cfg.OCR.Language, Preprocess: cfg.Preprocess})
	if err != nil {
		return "", fmt.Errorf("local OCR failed. No image sent. %w", err)
	}
	return recognizedText(result)
}

func recognizedText(result *models.OCRResult) (string, error) {
	var text string
	if result != nil {
		text = strings.TrimSpace(result.FullText)
		if text == "" {
			lines := make([]string, 0, len(result.Lines))
			for _, line := range result.Lines {
				if strings.TrimSpace(line.Text) != "" {
					lines = append(lines, line.Text)
				}
			}
			text = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	if text == "" {
		return "", errors.New("no readable text found. Nothing sent. Select a clearer region")
	}
	return text, nil
}
