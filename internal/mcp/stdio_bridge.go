package mcp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// RunStdioBridge bridges newline-delimited JSON-RPC over stdin/stdout to the
// running Pixel to Structure localhost MCP HTTP server.
// This lets stdio-only MCP clients connect safely without running a second server.
func RunStdioBridge(ctx context.Context, endpoint string, in io.Reader, out io.Writer) error {
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") && !strings.HasPrefix(endpoint, "http://localhost:") {
		return fmt.Errorf("refusing non-localhost MCP endpoint %q", endpoint)
	}
	client := &http.Client{Timeout: 90 * time.Second}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	var sessionID string

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(line))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("bridge request to %s failed: %w (is Pixel to Structure running with AI Integration enabled?)", endpoint, err)
		}
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			sessionID = sid
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(body)) == 0 {
			continue
		}
		if _, err := out.Write(append(bytes.TrimSpace(body), '\n')); err != nil {
			return err
		}
	}
	return scanner.Err()
}
