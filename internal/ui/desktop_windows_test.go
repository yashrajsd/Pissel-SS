package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestEdgeDesktopReuse(t *testing.T) {
	if os.Getenv("PISSEL_TEST_REUSE") != "1" {
		t.Skip("requires Windows Edge")
	}
	dir := t.TempDir()
	title := fmt.Sprintf("Pissel [test-%d]", os.Getpid())
	page := filepath.Join(dir, "window.html")
	if err := os.WriteFile(page, []byte("<title>"+title+"</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"), "--user-data-dir="+filepath.Join(dir, "profile"), "--no-first-run", "--disable-background-networking", "--disable-extensions", "--disable-background-mode", "--app=file:///"+filepath.ToSlash(page))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait(); time.Sleep(time.Second) }()
	var d desktop
	for i := 0; i < 100; i++ {
		d.window.attach(title)
		if d.window.hwnd != 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	w := d.window
	if w.pid != uint32(cmd.Process.Pid) {
		t.Fatal("could not identify the test app window")
	}
	defer desktopUser.NewProc("PostMessageW").Call(w.hwnd, 0x10, 0, 0)
	desktopUser.NewProc("ShowWindowAsync").Call(w.hwnd, 6)
	time.Sleep(350 * time.Millisecond)
	if minimized, _, _ := desktopUser.NewProc("IsIconic").Call(w.hwnd); minimized == 0 {
		t.Fatal("not minimized")
	}
	err := d.show("study_pending", w.focus, func() error { t.Fatal("duplicate window"); return nil }, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(450 * time.Millisecond)
	if minimized, _, _ := desktopUser.NewProc("IsIconic").Call(w.hwnd); minimized != 0 {
		t.Fatal("not restored")
	}
}
