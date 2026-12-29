package handoff

import (
	"bufio"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// Uses an isolated mock composer, never a real assistant or the clipboard.
func TestChatComposer(t *testing.T) {
	if os.Getenv("PIXEL_TEST_CHAT") != "1" {
		t.Skip("interactive Windows test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const mock = `
 Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase
 $f=New-Object Windows.Window
 $f.Title="Pixel synthetic test"
 $f.Width=320
 $f.Height=200
 $panel=New-Object Windows.Controls.GroupBox
 $panel.Header="Chat"
 $outer=New-Object Windows.Controls.Grid
 $outer.Children.Add($panel) | Out-Null
 $f.Content=$outer
 [Windows.Automation.AutomationProperties]::SetName($f,"Pixel synthetic test")
 $layout=New-Object Windows.Controls.StackPanel
 $panel.Content=$layout
 $box=New-Object Windows.Controls.TextBox
 $box.AcceptsReturn=$true
 [Windows.Automation.AutomationProperties]::SetName($box,"Chat input")
 $box.Text="unfinished draft"
 $box.Height=80
 $layout.Children.Add($box) | Out-Null
 $b=New-Object Windows.Controls.Button
 $b.Content="Send"
 $layout.Children.Add($b) | Out-Null
 $b.Add_Click({if ($box.Text -eq "ignored") {return};[Console]::WriteLine([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($box.Text)));$box.Clear()})
 $f.Add_Loaded({[Console]::WriteLine([Windows.Interop.WindowInteropHelper]::new($f).Handle.ToInt64());[Console]::Out.Flush()})
 $timer=New-Object Windows.Threading.DispatcherTimer
 $timer.Interval=[TimeSpan]::FromMilliseconds(100)
 $timer.Add_Tick({if (($box.Text -eq "unfinished draft" -or $box.Text -eq "ignored") -and [IO.File]::Exists($env:PIXEL_TEST_READY)) {[IO.File]::Delete($env:PIXEL_TEST_READY);$box.Clear()}})
 $timer.Start()
 $f.ShowDialog() | Out-Null`
	cmd := exec.CommandContext(ctx, powershellPath(), "-NoProfile", "-NonInteractive", "-STA", "-Command", mock)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	ready := t.TempDir() + "\\ready"
	cmd.Env = append(os.Environ(), "PIXEL_TEST_READY="+ready)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	scan := bufio.NewScanner(pipe)
	if !scan.Scan() {
		t.Fatal("mock was not created")
	}
	handle, err := strconv.ParseUint(scan.Text(), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	target := Destination{Title: "Pixel synthetic test", pid: uint32(cmd.Process.Pid), handle: uintptr(handle)}
	const prompt = "diagnose this error\r\n\u2192 \"test\" $env:USERNAME"
	if err := automate(ctx, target, prompt); err == nil || err.Error() != "Existing draft. Clear it before sending." {
		t.Fatal("draft guard", err)
	}
	if err := os.WriteFile(ready, nil, 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := automate(ctx, target, "ignored"); err == nil || err.Error() != "Chat did not clear. Check the draft before retrying." {
		t.Fatal("false success guard", err)
	}
	if err := os.WriteFile(ready, nil, 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := automate(ctx, target, prompt); err != nil {
		t.Fatal(err)
	}
	if !scan.Scan() || scan.Text() != base64.StdEncoding.EncodeToString([]byte(prompt)) {
		t.Fatal("prompt not delivered")
	}
}
