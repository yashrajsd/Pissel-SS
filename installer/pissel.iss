; Compile with ISCC installer\pissel.iss after assembling bin\Pixel-GPU.
[Setup]
AppId={{8D64A6C1-43D9-4F02-9B2C-1E2F3A4B5C6D}
AppName=Pissel
#ifndef PisselVersion
#define PisselVersion "0.2.15"
#endif
AppVersion={#PisselVersion}
VersionInfoVersion={#PisselVersion}.0
AppPublisher=Yashraj Deshmukh
AppPublisherURL=https://github.com/yashrajsd/Pissel-SS
DefaultDirName={localappdata}\Programs\Pissel
DefaultGroupName=Pissel
DisableProgramGroupPage=yes
DisableDirPage=auto
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
WizardStyle=modern
SetupIconFile=..\frontend\src\pissel.ico
OutputDir=..\bin
#ifndef SmokeTest
OutputBaseFilename=Pissel-Setup-x64
#endif
Compression=lzma2/fast
SolidCompression=yes
UninstallDisplayIcon={app}\Pixel.exe
RestartApplications=no
#ifdef SmokeTest
Uninstallable=no
UsePreviousAppDir=no
OutputBaseFilename=Pissel-Smoke
#endif

[Files]
Source: "..\bin\Pixel-GPU\Pixel.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\bin\Pixel-GPU\voices\*"; DestDir: "{app}\voices"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\LICENSE"; DestDir: "{app}"; DestName: "LICENSE.txt"; Flags: ignoreversion
Source: "..\MEMORY-NOTICES.txt"; DestDir: "{app}"; DestName: "MEMORY-NOTICES.txt"; Flags: ignoreversion

#ifndef SmokeTest
[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked

[Icons]
Name: "{group}\Pissel"; Filename: "{app}\Pixel.exe"; WorkingDir: "{app}"
Name: "{autodesktop}\Pissel"; Filename: "{app}\Pixel.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
Filename: "{app}\Pixel.exe"; WorkingDir: "{app}"; Flags: nowait; Check: IsUpdate
Filename: "{app}\Pixel.exe"; WorkingDir: "{app}"; Description: "Launch Pissel"; Flags: nowait postinstall skipifsilent
#endif


[Code]
function OpenProcess(Access: LongWord; Inherit: Boolean; PID: LongWord): THandle;
  external 'OpenProcess@kernel32.dll stdcall';
function WaitForSingleObject(ProcessHandle: THandle; Timeout: LongWord): LongWord;
  external 'WaitForSingleObject@kernel32.dll stdcall';
function CloseHandle(Handle: THandle): Boolean;
  external 'CloseHandle@kernel32.dll stdcall';

function IsUpdate: Boolean;
begin
  Result := StrToIntDef(ExpandConstant('{param:PISSELPID|0}'), 0) > 0;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ProcessHandle: THandle;
begin
  Result := '';
  if not IsUpdate then Exit;
  ProcessHandle := OpenProcess($00100000, False, StrToInt(ExpandConstant('{param:PISSELPID|0}')));
  if ProcessHandle <> 0 then
  begin
    if WaitForSingleObject(ProcessHandle, 60000) <> 0 then
      Result := 'Pissel is still closing. Exit Pissel and retry.';
    CloseHandle(ProcessHandle);
  end;
end;
