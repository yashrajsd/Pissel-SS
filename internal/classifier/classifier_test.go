package classifier

import (
	"context"
	"testing"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

func TestDetectLanguage_AllSupported(t *testing.T) {
	samples := map[string]string{
		"go":         "package main\nfunc main() {\n  err := run()\n  if err != nil { fmt.Println(err) }\n}",
		"python":     "def greet(self, name):\n    print(f'hi {name}')\n    return None",
		"javascript": "const handler = async () => {\n  console.log(window.location);\n};",
		"typescript": "export interface User {\n  readonly id: string;\n  name: string;\n}",
		"java":       "public class Main {\n  public static void main(String[] args) {\n    System.out.println(\"hi\");\n  }\n}",
		"cpp":        "#include <iostream>\nint main() { std::cout << \"hi\" << nullptr; }",
		"rust":       "use std::io;\npub fn main() {\n  let mut x = 1;\n  println!(\"{}\", x);\n}",
		"powershell": "Get-Process | Select-Object Name\nWrite-Host $env:PATH",
		"bash":       "#!/bin/bash\nchmod +x run.sh\nsudo apt-get update\necho done",
	}
	for want, code := range samples {
		if got := DetectLanguage(code); got != want {
			t.Errorf("DetectLanguage(%s) = %q, want %q", want, got, want)
		}
	}
}

func TestRuleClassifier_DeveloperMode(t *testing.T) {
	doc := &models.Document{
		Elements: []*models.Element{
			{ID: "1", Type: models.ElementParagraph, Text: "ERROR: connection refused at C:\\app\\server.go"},
			{ID: "2", Type: models.ElementParagraph, Text: "https://example.com/docs/getting-started"},
			{ID: "3", Type: models.ElementParagraph, Text: "go test -v ./internal/..."},
			{ID: "4", Type: models.ElementParagraph, Text: "goroutine 1 [running]:\npanic: nil pointer dereference"},
		},
	}
	err := NewRuleClassifier().Classify(context.Background(), doc, document.ClassifyOptions{DeveloperMode: true})
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if doc.Elements[0].Type != models.ElementWarning || doc.Elements[0].GetMetaString("severity") != "error" {
		t.Fatalf("expected error warning, got %+v", doc.Elements[0])
	}
	if paths, ok := doc.Elements[0].Metadata["file_paths"].([]string); !ok || len(paths) == 0 {
		t.Fatalf("expected Windows file path extracted, got %+v", doc.Elements[0].Metadata)
	}
	if doc.Elements[1].Type != models.ElementLink {
		t.Fatalf("expected link element, got %s", doc.Elements[1].Type)
	}
	if doc.Elements[2].Type != models.ElementTerminal {
		t.Fatalf("expected terminal element in developer mode, got %s", doc.Elements[2].Type)
	}
	if doc.Elements[3].Type != models.ElementWarning || doc.Elements[3].GetMetaString("kind") != "stack_trace" {
		t.Fatalf("expected stack_trace warning, got %+v", doc.Elements[3])
	}
}
