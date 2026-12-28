package export

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// SaveToFile exports doc using exporter and writes it atomically to path.
func SaveToFile(path string, exporter document.DocumentExporter, doc *models.Document) error {
	if path == "" {
		return fmt.Errorf("output path is empty")
	}
	if exporter == nil {
		return fmt.Errorf("exporter is nil")
	}
	data, err := exporter.Export(doc)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create export directory: %w", err)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp export file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace export file: %w", err)
	}
	return nil
}
