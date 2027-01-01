; iris installer script for Inno Setup 6.
;
; Minimal, per-user installer (lowest privileges, no admin, no services, no
; drivers, no registry entries other than Inno Setup's own uninstall key).
;
; Installs into {userdocs}\Overwatch\iris (Documents\Overwatch\iris), which is
; also the launcher's runtime base directory (IRIS_HOME default).
;
; Installed layout:
;   iris.exe
;   openwatch\openwatch.exe, openwatch.dll, data\, LICENSE, NOTICE, CREDITS.md, LICENSES\
;   config.json (optional; created only if missing — see below)
;
; config.json handling:
;   - An existing config.json is NEVER overwritten or modified (upgrades preserve it).
;     Change the game path from the launcher side with: iris.exe --set-game PATH
;   - If config.json does not exist and /GAMEEXE=<path> (or /GAME_EXE=<path>),
;     case-insensitive, is passed on the setup command line, a minimal
;     {"game_path": "<escaped>"} is written from [Code].
;   - Otherwise, if the payload contains a config.json (built with --game-exe),
;     it is installed as config.json when none exists yet.
;   - If neither applies, no config.json is created and the launcher auto-detects
;     the game executable under C:\Overwatch\_retail_.
;   - config.json is never registered for removal, and there is no
;     [UninstallDelete] entry, so config.json and user runtime data (state\,
;     data\, logs\) survive upgrades and uninstalls.
;   - config.json is always placed at {app}\config.json beside iris.exe,
;     including custom /DIR= installs. The launcher reads <exe_dir>\config.json
;     when no runtime-home env override (IRIS_HOME/IRIS_HOME) is set, so
;     /GAMEEXE= applies to custom install paths too. The default {app} is
;     Documents\Overwatch\iris, which is also the launcher's default home.
;
; Install-time argument (case-insensitive):
;   /GAMEEXE=<path>   or /GAME_EXE=<path>
;   Example:
;     iris-Setup-1.0.0.exe /VERYSILENT /SUPPRESSMSGBOXES /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
;
; No custom wizard page, no helper processes, and no post-install launch of
; iris.exe ([Run] is intentionally absent). Shortcuts are created via [Icons].
;
; Normally compiled by release\build_installer.py, which stages the payload and
; sets the CT_* environment variables read below. It can also be compiled
; manually when release\staging\payload and release\staging\LICENSE.txt exist:
;   ISCC.exe release\iris.iss

#ifndef AppVersion
  #define AppVersion GetEnv("CT_APP_VERSION")
#endif
#if AppVersion == ""
  #define AppVersion "0.0.0-dev"
#endif

#ifndef NumericVersion
  #define NumericVersion GetEnv("CT_NUMERIC_VERSION")
#endif
#if NumericVersion == ""
  #define NumericVersion "0.0.0.0"
#endif

#ifndef PayloadDir
  #define PayloadDir GetEnv("CT_PAYLOAD_DIR")
#endif
#if PayloadDir == ""
  #define PayloadDir "staging\payload"
#endif

#ifndef LicenseFile
  #define LicenseFile GetEnv("CT_LICENSE_FILE")
#endif
#if LicenseFile == ""
  #define LicenseFile "staging\LICENSE.txt"
#endif

#ifndef OutputDir
  #define OutputDir GetEnv("CT_OUTPUT_DIR")
#endif
#if OutputDir == ""
  #define OutputDir "dist"
#endif

#define PayloadConfigPath AddBackslash(PayloadDir) + "config.json"
#if FileExists(PayloadConfigPath)
  #define HasPayloadConfig 1
#else
  #define HasPayloadConfig 0
#endif

[Setup]
; Stable application id: keep unchanged so upgrades replace the same installation.
AppId={{F0C26860-D236-4BF7-B7AA-C226F394D5BC}
AppName=iris
AppVersion={#AppVersion}
AppVerName=iris {#AppVersion}
AppPublisher=iris
VersionInfoVersion={#NumericVersion}
VersionInfoProductVersion={#NumericVersion}
VersionInfoTextVersion={#AppVersion}
VersionInfoProductTextVersion={#AppVersion}
VersionInfoDescription=iris Setup
VersionInfoProductName=iris
DefaultDirName={userdocs}\Overwatch\iris
DefaultGroupName=iris
DisableProgramGroupPage=yes
DisableDirPage=auto
AllowNoIcons=yes
; Per-user installation only: never request elevation.
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputDir={#OutputDir}
OutputBaseFilename=iris-Setup-{#AppVersion}
; Low-memory, robust compression: zip uses a small fixed window (no large LZMA
; dictionary allocation) and non-solid blocks keep decompression memory flat.
Compression=zip
SolidCompression=no
WizardStyle=modern
SetupIconFile=iris.ico
LicenseFile={#LicenseFile}
SetupLogging=yes
UninstallDisplayName=iris {#AppVersion}
UninstallDisplayIcon={app}\iris.exe
; Never ask Restart Manager to close running applications, and never relaunch
; anything automatically. If iris is running during an upgrade, setup reports
; the in-use files instead of touching other processes.
CloseApplications=no
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
; Everything staged in the payload directory (iris.exe, openwatch\, docs\, ...).
; config.json is excluded here and handled separately below.
Source: "{#PayloadDir}\*"; DestDir: "{app}"; Excludes: "config.json"; Flags: ignoreversion notimestamp recursesubdirs createallsubdirs
#if HasPayloadConfig
; Optional default config from prepare_payload.py --game-exe / --payload-dir.
; Installed only when {app}\config.json does not already exist, skipped when
; /GAMEEXE= is given (so [Code] writes the requested path), and never removed
; by the uninstaller.
Source: "{#PayloadConfigPath}"; DestDir: "{app}"; DestName: "config.json"; Flags: onlyifdoesntexist notimestamp uninsneveruninstall; Check: AllowPayloadConfig
#endif

[Icons]
Name: "{group}\iris"; Filename: "{app}\iris.exe"; WorkingDir: "{app}"; Comment: "Launch iris"
Name: "{group}\Uninstall iris"; Filename: "{uninstallexe}"
Name: "{autodesktop}\iris"; Filename: "{app}\iris.exe"; WorkingDir: "{app}"; Tasks: desktopicon

; No [Run] entry on purpose: the installer never launches iris.exe.
; No [UninstallDelete] entries on purpose: user runtime data under {app}
; (config.json, state\, data\replays, logs\) belongs to the user and is preserved
; across upgrades and uninstalls. Only files installed from the payload are removed.

[Code]
function StripQuotes(const S: String): String;
begin
  Result := Trim(S);
  if (Length(Result) >= 2) and (Result[1] = '"') and (Result[Length(Result)] = '"') then
    Result := Trim(Copy(Result, 2, Length(Result) - 2));
end;

function ParseGameExeParam(): String;
var
  i, P: Integer;
  Arg, Name, Value: String;
begin
  Result := '';
  for i := 1 to ParamCount do
  begin
    Arg := StripQuotes(Trim(ParamStr(i)));
    if (Length(Arg) > 0) and ((Arg[1] = '/') or (Arg[1] = '-')) then
    begin
      Delete(Arg, 1, 1);
      if (Length(Arg) > 0) and (Arg[1] = '-') then
        Delete(Arg, 1, 1);
      P := Pos('=', Arg);
      if P > 0 then
      begin
        Name := Copy(Arg, 1, P - 1);
        Value := Copy(Arg, P + 1, Length(Arg) - P);
        if (CompareText(Name, 'GAMEEXE') = 0) or (CompareText(Name, 'GAME_EXE') = 0) then
          Result := StripQuotes(Value);
      end;
    end;
  end;
end;

function HasControlChar(const S: String): Boolean;
var
  i: Integer;
begin
  Result := True;
  for i := 1 to Length(S) do
    if Ord(S[i]) < 32 then
      Exit;
  Result := False;
end;

function ValidGameExeParam(): String;
var
  S: String;
begin
  S := Trim(ParseGameExeParam());
  if (S <> '') and HasControlChar(S) then
  begin
    Log('iris: ignoring /GAMEEXE= value containing control characters');
    S := '';
  end;
  Result := S;
end;

function AllowPayloadConfig(): Boolean;
begin
  Result := ValidGameExeParam() = '';
end;

function JsonEscape(const S: String): String;
var
  i: Integer;
  C: Char;
begin
  Result := '';
  for i := 1 to Length(S) do
  begin
    C := S[i];
    if C = '\' then
      Result := Result + '\\'
    else if C = '"' then
      Result := Result + '\"'
    else
      Result := Result + C;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  ConfigPath, GamePath: String;
  Json: AnsiString;
begin
  if CurStep <> ssPostInstall then
    Exit;
  // Never overwrite or modify an existing config.json (upgrades preserve it).
  ConfigPath := ExpandConstant('{app}\config.json');
  if FileExists(ConfigPath) then
    Exit;
  // Only an explicit /GAMEEXE= (or /GAME_EXE=) creates a config.json here.
  GamePath := ValidGameExeParam();
  if GamePath = '' then
    Exit;
  Json := UTF8Encode('{"game_path": "' + JsonEscape(GamePath) + '"}' + #13#10);
  if SaveStringToFile(ConfigPath, Json, False) then
    Log('iris: created minimal config.json from /GAMEEXE=')
  else
    Log('iris: could not write ' + ConfigPath);
end;
