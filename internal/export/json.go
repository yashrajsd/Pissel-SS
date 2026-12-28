package export

import (
	"encoding/json"
	"fmt"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// JSONExporter serializes a structured Document into formatted UTF-8 JSON.
type JSONExporter struct {
	Indent bool
}

func NewJSONExporter() *JSONExporter { return &JSONExporter{Indent: true} }

var _ document.DocumentExporter = (*JSONExporter)(nil)

func (*JSONExporter) Format() string        { return "json" }
func (*JSONExporter) FileExtension() string { return ".json" }

func (j *JSONExporter) Export(doc *models.Document) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("cannot export nil document")
	}
	var (
		data []byte
		err  error
	)
	if j.Indent {
		data, err = json.MarshalIndent(doc, "", "  ")
	} else {
		data, err = json.Marshal(doc)
	}
	if err != nil {
		return nil, fmt.Errorf("marshal document JSON: %w", err)
	}
	return append(data, '\n'), nil
}
