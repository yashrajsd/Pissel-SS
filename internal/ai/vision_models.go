package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Use the same trusted origins as inference. Never follow a catalog redirect
// with a provider key (including Google's custom authentication header).
var visionClient = &http.Client{
	Timeout:       90 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type catalogModel struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Methods      []string `json:"supportedGenerationMethods"`
	Architecture struct {
		Inputs  []string `json:"input_modalities"`
		Outputs []string `json:"output_modalities"`
	} `json:"architecture"`
}

type modelPage struct {
	Data   []catalogModel `json:"data"`
	Models []catalogModel `json:"models"`
	Next   string         `json:"nextPageToken"`
	More   bool           `json:"has_more"`
	Last   string         `json:"last_id"`
}

// The OpenAI and Gemini catalogs don't consistently include input modalities.
// Restrict candidates to image-capable chat families, excluding specialized endpoints.
var openAIChat = regexp.MustCompile(`^((gpt-4o|gpt-4[.]1|gpt-5([.][0-9]+)?)(-mini|-nano|-chat-latest)?|gpt-4-turbo|o1|o3|o4-mini)(-[0-9]{4}-[0-9]{2}-[0-9]{2})?$`)
var geminiChat = regexp.MustCompile(`^gemini-([23]([.][0-9]+)?-)?(flash|pro)(-lite)?(-(latest|preview|[0-9]+|[a-z]{3}))*(-[0-9]+)?$`)

func catalogRequest(ctx context.Context, client *http.Client, provider, key, endpoint string, body []byte, dst any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid model catalog endpoint")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch provider {
	case "gemini":
		req.Header.Set("x-goog-api-key", key)
	case "openai", "openrouter":
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("model lookup timed out or was cancelled")
		}
		if provider == "ollama" {
			return errors.New("start Ollama locally, then refresh the model list")
		}
		return errors.New("could not reach the provider. Check your network and retry")
	}
	defer resp.Body.Close()
	if provider == "gemini" && resp.StatusCode == 400 {
		return errors.New("check your Gemini API key")
	}
	if err := visionStatus(resp.StatusCode); err != nil {
		return err
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst); err != nil {
		return errors.New("invalid model catalog response")
	}
	return nil
}

func VisionModels(ctx context.Context, provider, key string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	return listVisionModels(ctx, visionClient, provider, key)
}

func listVisionModels(ctx context.Context, client *http.Client, provider, key string) ([]string, error) {
	if provider != "ollama" && key == "" {
		return nil, errors.New("enter an API key")
	}
	base := strings.TrimSuffix(visionURLs[provider], "/chat/completions")
	endpoint := base + "/models"
	switch provider {
	case "openai":
	case "gemini":
		endpoint = strings.TrimSuffix(base, "/openai") + "/models?pageSize=100"
	case "openrouter":
		endpoint = base + "/models/user?input_modalities=image&output_modalities=text"
	case "ollama":
		base = strings.TrimSuffix(base, "/v1")
		endpoint = base + "/api/tags"
	default:
		return nil, errors.New("unknown vision provider")
	}
	ids := []string{}
	next := endpoint
	for page := 0; next != ""; page++ {
		if page >= 40 {
			return nil, errors.New("model catalog pagination limit reached")
		}
		var result modelPage
		if err := catalogRequest(ctx, client, provider, key, next, nil, &result); err != nil {
			return nil, err
		}
		next = ""
		if provider == "gemini" && result.Next != "" {
			next = endpoint + "&pageToken=" + url.QueryEscape(result.Next)
		}
		if provider == "openai" && result.More && result.Last != "" {
			next = endpoint + "?after=" + url.QueryEscape(result.Last)
		}
		for _, m := range append(result.Data, result.Models...) {
			id := m.ID
			switch provider {
			case "openai":
				if !openAIChat.MatchString(id) {
					continue
				}
			case "gemini":
				id = strings.TrimPrefix(m.Name, "models/")
				if !slices.Contains(m.Methods, "generateContent") || !geminiChat.MatchString(id) {
					continue
				}
			case "openrouter":
				if !slices.Contains(m.Architecture.Inputs, "image") || !slices.Contains(m.Architecture.Outputs, "text") {
					continue
				}
			case "ollama":
				id = m.Name
				payload, _ := json.Marshal(map[string]string{"model": id})
				var info struct{ Capabilities []string }
				if err := catalogRequest(ctx, client, provider, "", base+"/api/show", payload, &info); err != nil {
					return nil, err
				}
				if !slices.Contains(info.Capabilities, "vision") {
					continue
				}
			}
			if id != "" && len(id) <= 180 && !strings.ContainsAny(id, "\r\n\x00") {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// TestVision uses an artificial image, never a desktop capture. It doesn't
// enable Screen Explain, store credentials, or return provider text to the UI.
func TestVision(ctx context.Context, provider, model, key string) error {
	return testVision(ctx, visionClient, provider, model, key)
}

func testVision(ctx context.Context, client *http.Client, provider, model, key string) error {
	cfg := ExplainConfig{Enabled: true, Provider: provider, Model: model}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if provider != "ollama" && key == "" {
		return errors.New("enter an API key")
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	answer, err := cfg.sendImage(ctx, client, img, key, "Answer in English with one word.", "What color is the square?")
	if err != nil {
		return err
	}
	if !strings.Contains(strings.ToLower(answer), "blue") {
		return errors.New("connected, but the model did not identify the test image. Try another vision model")
	}
	return nil
}
