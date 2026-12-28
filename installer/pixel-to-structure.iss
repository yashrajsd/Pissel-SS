; Inno Setup 6 installer script for Pixel to Structure
; Compile with: iscc installer\pixel-to-structure.iss

#define MyAppName "Pixel to Structure"
#define MyAppVersion "0.1.0"
#define MyAppExeName "pixel.exe"

[Setup]
AppId={{8D64A6C1-43D9-4F02-9B2C-1E2F3A4B5C6D}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
DefaultDirName={autopf}\PixelToStructure
DefaultGroupName={#MyAppName}
OutputDir=..\dist
OutputBaseFilename=PixelToStructure-Setup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=lowest

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "autostart"; Description: "Launch automatically at Windows sign-in"; GroupDescription: "Startup:"

[Files]
Source: "..\bin\pixel.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\bin\pixel-cli.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion isreadme

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "PixelToStructure"; ValueData: """{app}\{#MyAppExeName}"""; Flags: uninsdeletevalue; Tasks: autostart

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent
