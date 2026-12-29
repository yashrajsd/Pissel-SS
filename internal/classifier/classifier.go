package classifier

import (
	"context"
	"regexp"
	"strings"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	reURL         = regexp.MustCompile(`https?://[^\s<>()"']+`)
	reFullURL     = regexp.MustCompile(`^https?://\S+$`)
	reWindowsPath = regexp.MustCompile(`[A-Za-z]:\\(?:[^\\/:*?"<>|\r\n]+\\)*[^\\/:*?"<>|\r\n]*`)
	rePosixPath   = regexp.MustCompile(`(?:^|[\s'"])(/(?:usr|etc|var|opt|home|tmp|app|src|internal|cmd|pkg|bin)/[^\s'":,;]+)`)
	reWarning     = regexp.MustCompile(`(?i)^(?:\[?\s*(?:warning|warn|error|err|fatal|critical|caution|alert|panic|exception|traceback)\s*\]?[:!]|\b(?:warning|error|fatal|panic|caution)\s*:)`)
	reStackTrace  = regexp.MustCompile(`(?m)(?:^\s*at\s+[\w.$<>]+\([^)]*:\d+\)|Traceback \(most recent call last\):|^\s*File "[^"]+", line \d+|panic:\s|goroutine\s+\d+\s+\[|^\s*Caused by:|^\s*Exception in thread)`)
	reCLICommand  = regexp.MustCompile(`(?m)^(?:\$\s+|>\s+|PS\s+[A-Za-z]:\\|C:\\[^>]*>|git\s+(?:clone|pull|push|commit|status|checkout|diff)|go\s+(?:run|build|test|get|mod|vet)|npm\s+(?:install|run|test)|pnpm\s+(?:install|run)|pip\s+install|python3?\s+|docker\s+|cargo\s+|kubectl\s+|curl\s+)`)
)

// RuleClassifier applies deterministic semantic classification and optional
// developer-mode enrichment (language hints, stack traces, paths, URLs).
type RuleClassifier struct{}

// NewRuleClassifier creates the default deterministic element classifier.
func NewRuleClassifier() *RuleClassifier { return &RuleClassifier{} }

// Ensure RuleClassifier satisfies document.ElementClassifier.
var _ document.ElementClassifier = (*RuleClassifier)(nil)

// Classify inspects doc.Elements recursively and refines element types and metadata in place.
// RawOCR is never modified.
func (c *RuleClassifier) Classify(ctx context.Context, doc *models.Document, opts document.ClassifyOptions) error {
	if doc == nil {
		return nil
	}
	var walk func([]*models.Element) error
	walk = func(list []*models.Element) error {
		for _, el := range list {
			if err := ctx.Err(); err != nil {
				return err
			}
			if el == nil {
				continue
			}
			if el.Type == models.ElementSection {
				if err := walk(el.Children); err != nil {
					return err
				}
				continue
			}
			c.classifyElement(el, opts.DeveloperMode)
			if len(el.Children) > 0 && el.Type != models.ElementTable {
				if err := walk(el.Children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(doc.Elements)
}

func (c *RuleClassifier) classifyElement(el *models.Element, devMode bool) {
	text := strings.TrimSpace(el.Text)
	if text == "" {
		return
	}

	// Preserve structured tables as-is while still scanning URLs if desired.
	if el.Type == models.ElementTable {
		return
	}

	// Attach extracted URLs and file paths without altering original text.
	if urls := reURL.FindAllString(text, -1); len(urls) > 0 {
		el.SetMeta("urls", uniqueStrings(urls))
	}
	if paths := extractFilePaths(text); len(paths) > 0 {
		el.SetMeta("file_paths", paths)
	}

	// Standalone URL -> link.
	if reFullURL.MatchString(text) {
		el.Type = models.ElementLink
		el.SetMeta("url", text)
		return
	}

	// Error messages, warnings, and stack traces.
	if reStackTrace.MatchString(text) {
		el.Type = models.ElementWarning
		el.SetMeta("severity", "error")
		el.SetMeta("kind", "stack_trace")
		return
	}
	if reWarning.MatchString(text) {
		el.Type = models.ElementWarning
		lower := strings.ToLower(text)
		if strings.Contains(lower, "error") || strings.Contains(lower, "fatal") || strings.Contains(lower, "panic") || strings.Contains(lower, "exception") {
			el.SetMeta("severity", "error")
		} else {
			el.SetMeta("severity", "warning")
		}
		return
	}

	if el.Type == models.ElementTerminal || reCLICommand.MatchString(text) {
		if el.Type == models.ElementTerminal || devMode {
			el.Type = models.ElementTerminal
			lang := detectShellLanguage(text)
			el.SetMeta("language", lang)
			el.SetMeta("kind", "terminal")
			return
		}
	}

	if el.Type == models.ElementCode {
		if lang := DetectLanguage(text); lang != "" {
			el.SetMeta("language", lang)
		}
		return
	}

	if devMode && el.Type == models.ElementParagraph {
		if lang, score := detectLanguageScored(text); score >= 3 {
			el.Type = models.ElementCode
			el.SetMeta("language", lang)
			el.SetMeta("detected_by", "developer_mode")
		}
	}
}

func extractFilePaths(text string) []string {
	var out []string
	out = append(out, reWindowsPath.FindAllString(text, -1)...)
	for _, m := range rePosixPath.FindAllStringSubmatch(text, -1) {
		if len(m) >= 2 {
			out = append(out, m[1])
		}
	}
	return uniqueStrings(out)
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func detectShellLanguage(text string) string {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "ps ") || strings.Contains(lower, "get-") ||
		strings.Contains(lower, "set-") || strings.Contains(lower, "write-host") ||
		strings.Contains(text, "C:\\") || strings.Contains(lower, "$env:") {
		return "powershell"
	}
	return "bash"
}

// DetectLanguage returns the best-matching language hint for a code snippet
// among: go, python, javascript, typescript, java, cpp, rust, bash, powershell.
// Returns "" if confidence is too low.
func DetectLanguage(code string) string {
	lang, score := detectLanguageScored(code)
	if score < 2 {
		return ""
	}
	return lang
}

type langRule struct {
	token  string
	weight int
}

var languageSignatures = map[string][]langRule{
	"go": {
		{"package ", 3}, {"func ", 3}, {":=", 3}, {"fmt.", 3},
		{"defer ", 2}, {"go func", 3}, {"chan ", 2}, {"err != nil", 4},
		{"struct {", 2}, {"interface{}", 2}, {"map[", 2}, {"return ", 1},
	},
	"python": {
		{"def ", 3}, {"elif ", 3}, {"__init__", 4}, {"self.", 3},
		{"print(", 2}, {"import ", 1}, {"from ", 2}, {"None", 2},
		{"True", 1}, {"False", 1}, {"except ", 3}, {"lambda ", 3},
	},
	"typescript": {
		{"interface ", 3}, {"type ", 1}, {": string", 3}, {": number", 3},
		{": boolean", 3}, {"readonly ", 3}, {"as const", 4}, {"implements ", 2},
		{"export ", 2}, {"const ", 1}, {"=>", 2},
	},
	"javascript": {
		{"console.log", 4}, {"const ", 2}, {"let ", 2}, {"function ", 2},
		{"=>", 2}, {"require(", 3}, {"module.exports", 4}, {"async ", 2},
		{"await ", 2}, {"document.", 3}, {"window.", 3},
	},
	"java": {
		{"public class ", 4}, {"System.out.println", 5}, {"public static void main", 5},
		{"private ", 2}, {"protected ", 2}, {"extends ", 2}, {"@Override", 4},
		{"new ", 1}, {"ArrayList", 3}, {"HashMap", 3},
	},
	"cpp": {
		{"#include", 4}, {"std::", 4}, {"cout <<", 4}, {"cin >>", 4},
		{"nullptr", 3}, {"template<", 3}, {"namespace ", 2}, {"-> ", 2},
		{"int main(", 3}, {"vector<", 3},
	},
	"rust": {
		{"fn ", 3}, {"let mut ", 4}, {"println!", 5}, {"impl ", 3},
		{"pub fn ", 4}, {"match ", 2}, {"Result<", 3}, {"Option<", 3},
		{"&str", 3}, {"unwrap()", 3}, {"use std::", 4},
	},
	"powershell": {
		{"Write-Host", 4}, {"Get-ChildItem", 4}, {"Get-Process", 4},
		{"$env:", 4}, {"-ForegroundColor", 4}, {"param(", 2},
		{"Select-Object", 3}, {"Where-Object", 3}, {"Invoke-WebRequest", 4},
	},
	"bash": {
		{"#!/bin/bash", 5}, {"#!/bin/sh", 5}, {"#!/usr/bin/env bash", 5},
		{"export ", 2}, {"echo ", 2}, {"grep ", 2}, {"chmod ", 3},
		{"sudo ", 2}, {"apt-get", 3}, {"fi\n", 2}, {"done\n", 2},
	},
}

func detectLanguageScored(code string) (string, int) {
	bestLang := ""
	bestScore := 0
	for lang, rules := range languageSignatures {
		score := 0
		for _, r := range rules {
			if strings.Contains(code, r.token) {
				score += r.weight
			}
		}
		// Tie-break prefers more specific language (e.g. typescript over javascript).
		if score > bestScore || (score == bestScore && score > 0 && lang == "typescript" && bestLang == "javascript") {
			bestScore = score
			bestLang = lang
		}
	}
	return bestLang, bestScore
}
