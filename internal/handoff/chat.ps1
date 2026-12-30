# Scope interaction to the selected window, its identified composer and submit button.
# Never send global keystrokes or use the clipboard.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$reader = [IO.StreamReader]::new([Console]::OpenStandardInput(), [Text.Encoding]::UTF8)
$payload = $reader.ReadToEnd() | ConvertFrom-Json
$root = [Windows.Automation.AutomationElement]::FromHandle([IntPtr][long]$payload.window)
function Test-Window {
    return ($root.Current.ProcessId -eq $payload.pid -and $root.Current.Name -ceq $payload.title -and !$root.Current.IsOffscreen)
}
if (!(Test-Window)) { return 'changed' }

function Find-Controls($parent, $kind) {
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty,$kind)
    $parent.FindAll([Windows.Automation.TreeScope]::Descendants,$condition)
}
function Read-Value($control) {
    return $control.GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).Current.Value.Replace("`r`n","`n").TrimEnd([char]10)
}
$fields = @(Find-Controls $root ([Windows.Automation.ControlType]::Edit))
$fields += @(Find-Controls $root ([Windows.Automation.ControlType]::Document))
$inputs = @($fields | Where-Object {
    $info = $_.Current
    $name = $info.Name + ' ' + $info.AutomationId + ' ' + $info.HelpText
    !$info.IsOffscreen -and !$info.IsPassword -and $info.IsEnabled -and $info.IsKeyboardFocusable -and
    $name -match '(?i)\b(chat[ -]?(input|message|editor|request)|ask (anything|a question|copilot|codex|cursor|agent)|message (codex|agent|cursor|copilot)|send a message|describe what to build|type (a |your )?(message|prompt)|what do you want to build|ask a follow.up|ask for follow.up|ask antigravity|message antigravity|chat composer|chat text area|describe what to do next|send message|enter a prompt|follow.up (message|instructions)|plan,? @ for context)\b' -and
    $name -notmatch '(?i)\b(terminal|search|filter|rename|find|replace|password)\b' -and
    $_.GetCurrentPropertyValue([Windows.Automation.AutomationElement]::IsValuePatternAvailableProperty)
})
if ($inputs.Count -ne 1) { return 'input' }
$field = $inputs[0]
$value = $field.GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern)
if ($value.Current.IsReadOnly) { return 'input' }
if ($value.Current.Value.Length -ne 0) { return 'draft' }

function Find-Submit {
    $ancestor = $field
    $walker = [Windows.Automation.TreeWalker]::ControlViewWalker
    for ($i=0; $i -lt 8; $i++) {
        $ancestor = $walker.GetParent($ancestor)
        if (!$ancestor -or [Windows.Automation.Automation]::Compare($ancestor,$root)) { break }
        $buttons = @(Find-Controls $ancestor ([Windows.Automation.ControlType]::Button) | Where-Object {
            !$_.Current.IsOffscreen -and $_.Current.Name -match '^(Send|Submit|Send with Enter)( (message|prompt|chat|request|to agent|to chat|follow.up))?(\s*[\(\[].*[\)\]])?$' -and
            $_.GetCurrentPropertyValue([Windows.Automation.AutomationElement]::IsInvokePatternAvailableProperty)
        })
        if ($buttons.Count -gt 1) { break }
        if ($buttons.Count -eq 1) { return $buttons[0] }
    }
}
# Some web composers mount their submit control only after the first input.
$field.SetFocus()
Start-Sleep -Milliseconds 100
if (!(Test-Window) -or $field.Current.IsOffscreen -or $value.Current.Value.Length -ne 0) { return 'changed' }
$expected = $payload.prompt.Replace("`r`n","`n").TrimEnd([char]10)
# Chromium SetValue can skip input events. Insert the initial printable character
# via WM_CHAR on the verified window so its editor registers the change.
if ($field.Current.FrameworkId -eq 'Chrome' -and $payload.prompt -match '^[^\p{C}\s]') {
    Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class ChatInput {
 [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
 [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h, uint msg, int key, int data);
 [DllImport("user32.dll")] static extern IntPtr GetAncestor(IntPtr h, uint flags);
 public static bool Active(IntPtr hwnd) {return GetAncestor(GetForegroundWindow(),2)==hwnd;}
 public static bool Type(IntPtr hwnd, int key) {
    return Active(hwnd) && PostMessage(hwnd,0x102,key,1);
 }
}
"@
    $hwnd = [IntPtr][long]$payload.window
    if (!(Test-Window) -or ![ChatInput]::Active($hwnd)) {return 'inactive'}
    if (!$field.Current.HasKeyboardFocus) { $field.SetFocus(); Start-Sleep -Milliseconds 100 }
    if (!$field.Current.HasKeyboardFocus -or $value.Current.Value.Length -ne 0) {return 'input'}
    $value.SetValue($payload.prompt)
    Start-Sleep -Milliseconds 120
    # Replace the first character with itself so an interrupted operation
    # still leaves the complete draft. Never submit a partial edit.
    $range = $field.GetCurrentPattern([Windows.Automation.TextPattern]::Pattern).DocumentRange
    $range.MoveEndpointByRange([Windows.Automation.Text.TextPatternRangeEndpoint]::End,$range,[Windows.Automation.Text.TextPatternRangeEndpoint]::Start)
    $null = $range.MoveEndpointByUnit([Windows.Automation.Text.TextPatternRangeEndpoint]::End,[Windows.Automation.Text.TextUnit]::Character,1)
    $range.Select()
    Start-Sleep -Milliseconds 80
    if (!(Test-Window) -or (Read-Value $field) -cne $expected) { return 'mismatch' }
    for ($i=0; $i -lt 6 -and !$field.Current.HasKeyboardFocus; $i++) {Start-Sleep -Milliseconds 50}
    if (!(Test-Window) -or (Read-Value $field) -cne $expected -or !$field.Current.HasKeyboardFocus -or ![ChatInput]::Type($hwnd,[int]$payload.prompt[0])) {return 'focus'}
} else {
    $value.SetValue($payload.prompt)
}
for ($i=0; $i -lt 16; $i++) {
    Start-Sleep -Milliseconds 100
    if (!(Test-Window) -or $field.Current.IsOffscreen) { return 'filled' }
    if ((Read-Value $field) -cne $expected) { continue }
    $button = Find-Submit
    if (!$button -or !$button.Current.IsEnabled) { continue }
    if (!(Test-Window) -or $field.Current.IsOffscreen -or (Read-Value $field) -cne $expected) { return 'filled' }
    $button.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
    # A successful Invoke alone does not mean that the editor accepted the send.
    for ($j=0; $j -lt 24; $j++) {
        Start-Sleep -Milliseconds 100
        if ((Read-Value $field) -ceq '') { return 'submitted' }
    }
    return 'pending'
}
if ((Read-Value $field) -cne $expected) { return 'mismatch' }
return 'filled'
