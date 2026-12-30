package handoff

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEdgeComposer(t *testing.T) {
	t.Run("rich", func(t *testing.T) { testComposer(t, false) })
	t.Run("plain", func(t *testing.T) { testComposer(t, true) })
}
func testComposer(t *testing.T, plain bool) {
	if os.Getenv("PIXEL_TEST_EDGE") != "1" {
		t.Skip("requires Edge")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	dir := t.TempDir()
	title := "SyntheticPixel" + strconv.Itoa(os.Getpid())
	page := filepath.Join(dir, "chat.html")
	html := `<!doctype html><meta charset=utf-8><title>` + title + `</title>
<section aria-label="Chat"><div role="textbox" aria-label="Ask anything" contenteditable="true" id="box" style="min-height:80px"></div>
<button id="btn" aria-label="Send message" hidden>Send</button></section>
<script>
box.oninput=()=>{btn.hidden=false}
btn.onclick=()=>{if(box.innerText.replace(/\r/g,"")==="Investigate this\n\n> TypeError at cart.js:20\n> second line\n\nVerify the fix."){box.innerText="";document.title="Delivered"+document.title}}
</script>`
	if plain {
		html = strings.Replace(html, "<div role=", "<textarea role=", 1)
		html = strings.Replace(html, "</div>", "</textarea>", 1)
		html = strings.ReplaceAll(html, "box.innerText", "box.value")
	}
	if err := os.WriteFile(page, []byte(html), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"), "--user-data-dir="+filepath.Join(dir, "profile"), "--no-first-run", "--disable-background-networking", "--disable-extensions", "--disable-background-mode", "--force-renderer-accessibility", "--app=file:///"+filepath.ToSlash(page))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait(); time.Sleep(time.Second) }()
	wait := func(prefix string) Destination {
		for i := 0; i < 110; i++ {
			for _, d := range List() {
				if strings.HasPrefix(d.Title, prefix) && int(d.pid) == cmd.Process.Pid {
					return d
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Fatal("missing window ", prefix)
		return Destination{}
	}
	d := wait(title)
	defer desktop.NewProc("PostMessageW").Call(d.handle, 0x10, 0, 0)
	// Allow first-run UI to settle before selecting the synthetic app.
	time.Sleep(1 * time.Second)
	Activate(d.ID)
	if err := automate(ctx, d, "Investigate this\n\n> TypeError at cart.js:20\n> second line\n\nVerify the fix."); err != nil {
		t.Fatal(err)
	}
	wait("Delivered" + title)
}
