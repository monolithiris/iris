; iris installer script for Inno Setup 6.
;
; Per-user install (lowest privileges, no admin required) into
;   {userdocs}\Overwatch\iris   (i.e. Documents\Overwatch\iris)
; which is also the launcher's runtime base directory (IRIS_HOME default).
; Installed layout:
;   iris.exe
;   openwatch\openwatch.exe, openwatch.dll, data\, LICENSE, NOTICE, CREDITS.md, LICENSES\
;   config.json (created by [Code] from the wizard/argument/build-time game path,
;                or a payload template; never tracked by the uninstaller)
;
; User runtime data (config.json, state\, data\, logs\) is created by the launcher and is
; NOT installed by this script, so the uninstaller leaves it in place.
;
; Build-time define:
;   GameExe       Default game executable path (also read from CT_GAME_EXE env var, set by
;                 release\build_installer.py --game-exe). May be empty.
; Install-time argument (case-insensitive):
;   /GAMEEXE=<path>   or /GAME_EXE=<path>
;   Overrides the wizard selection / existing config game_path. Example:
;     iris-Setup-1.0.0.exe /VERYSILENT /SUPPRESSMSGBOXES /GAMEEXE="C:\Overwatch\_retail_\Overwatch.exe"
;
; Normally compiled by release\build_installer.py, which stages the payload and sets the
; CT_* environment variables read below. It can also be compiled manually when
; release\staging\payload and release\staging\LICENSE.txt already exist:
;   ISCC.exe release\iris.iss
;   ISCC.exe /DGameExe="C:\Overwatch\_retail_\Overwatch.exe" release\iris.iss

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

#ifndef GameExe
  #define GameExe GetEnv("CT_GAME_EXE")
#endif
#define GameExeEscaped StringChange(GameExe, "'", "''")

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
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
LicenseFile={#LicenseFile}
SetupLogging=yes
UninstallDisplayName=iris {#AppVersion}
UninstallDisplayIcon={app}\iris.exe
; Ask Restart Manager to close iris/openwatch if they are running during upgrade,
; but do not relaunch them automatically.
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
; Everything staged in the payload directory (iris.exe, openwatch\, docs\, ...).
; config.json is handled separately: it is never copied over an existing runtime config,
; and it is never registered with the uninstaller (so uninstall preserves it).
Source: "{#PayloadDir}\*"; DestDir: "{app}"; Excludes: "config.json"; Flags: ignoreversion recursesubdirs createallsubdirs
#if HasPayloadConfig
; Optional default-config template (from prepare_payload.py --game-exe / --payload-dir).
; Extracted to {tmp} only to read its game_path default when needed.
Source: "{#PayloadConfigPath}"; Flags: dontcopy
#endif

[Icons]
Name: "{group}\iris"; Filename: "{app}\iris.exe"; WorkingDir: "{app}"; Comment: "Launch iris"
Name: "{group}\Uninstall iris"; Filename: "{uninstallexe}"
Name: "{autodesktop}\iris"; Filename: "{app}\iris.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
Filename: "{app}\iris.exe"; Description: "{cm:LaunchProgram,iris}"; Flags: nowait postinstall skipifsilent

; No [UninstallDelete] entries on purpose: user runtime data under {app}
; (config.json, state\, data\replays, logs\) belongs to the user and is preserved
; across upgrades and uninstalls. Only files installed from the payload are removed.

[Code]
const
  ChBackspace = #8;
  ChTab = #9;
  ChLf = #10;
  ChFf = #12;
  ChCr = #13;

var
  GamePage: TInputFileWizardPage;
  GamePageInitialized: Boolean;
  LastAutoGameExe: String;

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

function FindCandidateInDir(const Dir: String): String;
var
  FindRec: TFindRec;
  LowName: String;
  Best: String;
begin
  Best := '';
  if FindFirst(Dir + '\*', FindRec) then
  begin
    repeat
      if (FindRec.Attributes and FILE_ATTRIBUTE_DIRECTORY) = 0 then
      begin
        LowName := LowerCase(FindRec.Name);
        if LowName = 'mygame.exe' then
        begin
          Best := Dir + '\' + FindRec.Name;
          Break;
        end
        else if (LowName = 'overwatch.exe') and (Best = '') then
          Best := Dir + '\' + FindRec.Name;
      end;
    until not FindNext(FindRec);
    FindClose(FindRec);
  end;
  Result := Best;
end;

function AutoDetectGameExe(): String;
var
  Dir, P: String;
begin
  Result := '';
  Dir := 'C:\Overwatch\_retail_';
  P := Dir + '\mygame.exe';
  if FileExists(P) then
  begin
    Result := P;
    Exit;
  end;
  P := Dir + '\Overwatch.exe';
  if FileExists(P) then
  begin
    Result := P;
    Exit;
  end;
  if DirExists(Dir) then
    Result := FindCandidateInDir(Dir);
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
    case C of
      '\': Result := Result + '\\';
      '"': Result := Result + '\"';
      ChBackspace: Result := Result + '\b';
      ChTab: Result := Result + '\t';
      ChLf: Result := Result + '\n';
      ChFf: Result := Result + '\f';
      ChCr: Result := Result + '\r';
    else
      if Ord(C) < 32 then
        Result := Result + '?'
      else
        Result := Result + C;
    end;
  end;
end;

function JsonUnescape(const S: String): String;
var
  i: Integer;
  C: Char;
begin
  Result := '';
  i := 1;
  while i <= Length(S) do
  begin
    C := S[i];
    if (C = '\') and (i < Length(S)) then
    begin
      Inc(i);
      C := S[i];
      case C of
        '"': Result := Result + '"';
        '\': Result := Result + '\';
        '/': Result := Result + '/';
        'b': Result := Result + ChBackspace;
        'f': Result := Result + ChFf;
        'n': Result := Result + ChLf;
        'r': Result := Result + ChCr;
        't': Result := Result + ChTab;
      else
        Result := Result + C;
      end;
    end
    else
      Result := Result + C;
    Inc(i);
  end;
end;

function LoadJsonText(const FileName: String; out Text: String): Boolean;
var
  Raw: AnsiString;
begin
  Result := False;
  Text := '';
  if not LoadStringFromFile(FileName, Raw) then
    Exit;
  try
    Text := UTF8Decode(Raw);
  except
    Text := Raw;
  end;
  if (Length(Text) > 0) and (Text[1] = #$FEFF) then
    Delete(Text, 1, 1);
  Result := True;
end;

function SaveJsonText(const FileName: String; const Text: String): Boolean;
var
  Raw: AnsiString;
begin
  Raw := UTF8Encode(Text);
  Result := SaveStringToFile(FileName, Raw, False);
end;

function ExtractJsonString(const Json, Key: String; out Value: String): Boolean;
var
  Needle, Raw: String;
  P, i, n, StartPos: Integer;
  C: Char;
begin
  Result := False;
  Value := '';
  Needle := '"' + Key + '"';
  P := Pos(Needle, Json);
  if P = 0 then
    Exit;
  n := Length(Json);
  i := P + Length(Needle);
  while (i <= n) and (Json[i] <= ' ') do
    Inc(i);
  if (i > n) or (Json[i] <> ':') then
    Exit;
  Inc(i);
  while (i <= n) and (Json[i] <= ' ') do
    Inc(i);
  if (i > n) or (Json[i] <> '"') then
    Exit;
  Inc(i);
  StartPos := i;
  while i <= n do
  begin
    C := Json[i];
    if C = '\' then
      i := i + 2
    else if C = '"' then
    begin
      Raw := Copy(Json, StartPos, i - StartPos);
      Value := JsonUnescape(Raw);
      Result := True;
      Exit;
    end
    else
      Inc(i);
  end;
end;

function PatchGamePathJson(const Json, NewPath: String): String;
var
  Needle, Escaped: String;
  P, i, ValStart, ValEnd: Integer;
begin
  Escaped := JsonEscape(NewPath);
  Needle := '"game_path"';
  P := Pos(Needle, Json);
  if P > 0 then
  begin
    i := P + Length(Needle);
    while (i <= Length(Json)) and (Json[i] <= ' ') do
      Inc(i);
    if (i <= Length(Json)) and (Json[i] = ':') then
    begin
      Inc(i);
      while (i <= Length(Json)) and (Json[i] <= ' ') do
        Inc(i);
      if (i <= Length(Json)) and (Json[i] = '"') then
      begin
        ValStart := i + 1;
        ValEnd := ValStart;
        while ValEnd <= Length(Json) do
        begin
          if Json[ValEnd] = '\' then
            ValEnd := ValEnd + 2
          else if Json[ValEnd] = '"' then
            Break
          else
            Inc(ValEnd);
        end;
        if ValEnd <= Length(Json) then
        begin
          Result := Copy(Json, 1, ValStart - 1) + Escaped +
                    Copy(Json, ValEnd, Length(Json) - ValEnd + 1);
          Exit;
        end;
      end;
    end;
  end;
  // Key missing: insert it as the first member of the root object.
  P := Pos('{', Json);
  if P = 0 then
  begin
    Result := Json;
    Exit;
  end;
  Result := Copy(Json, 1, P) + #13#10 + ' "game_path": "' + Escaped + '",' +
            Copy(Json, P + 1, Length(Json) - P);
end;

function PayloadConfigGameExe(): String;
var
  Tmp, Text, Val: String;
begin
  Result := '';
#if HasPayloadConfig
  ExtractTemporaryFile('config.json');
  Tmp := ExpandConstant('{tmp}\config.json');
  if LoadJsonText(Tmp, Text) and ExtractJsonString(Text, 'game_path', Val) then
    Result := Trim(Val);
#endif
end;

function BuildTimeGameExe(): String;
begin
  Result := Trim('{#GameExeEscaped}');
  if Result = '' then
    Result := PayloadConfigGameExe();
  if Result = '' then
    Result := AutoDetectGameExe();
end;

function ExistingConfigGamePath(): String;
var
  Text, Val: String;
begin
  Result := '';
  if LoadJsonText(ExpandConstant('{app}\config.json'), Text) then
    if ExtractJsonString(Text, 'game_path', Val) then
      Result := Trim(Val);
end;

function InitialGameExe(): String;
var
  Arg, Existing: String;
begin
  Arg := Trim(ParseGameExeParam());
  if Arg <> '' then
  begin
    Result := Arg;
    Exit;
  end;
  Existing := ExistingConfigGamePath();
  if Existing <> '' then
  begin
    Result := Existing;
    Exit;
  end;
  Result := BuildTimeGameExe();
end;

function DefaultConfigJson(const GamePath: String): String;
begin
  Result :=
    '{' + #13#10 +
    ' "game_path": "' + JsonEscape(GamePath) + '",' + #13#10 +
    ' "account": "Player",' + #13#10 +
    ' "replay_root": "http://127.0.0.1:13728/",' + #13#10 +
    ' "export_dir": "data\\replays",' + #13#10 +
    ' "repo_dir": "",' + #13#10 +
    ' "editor_exe": "",' + #13#10 +
    ' "auto_monitor": false,' + #13#10 +
    ' "poll_ms": 1000,' + #13#10 +
    ' "http_timeout_s": 15,' + #13#10 +
    ' "http_retries": 3,' + #13#10 +
    ' "http_retry_delay_s": 1.0,' + #13#10 +
    ' "openwatch_exe": "",' + #13#10 +
    ' "openwatch_dir": "",' + #13#10 +
    ' "openwatch_ports": {' + #13#10 +
    '  "bnet": 1119,' + #13#10 +
    '  "signon": 23726,' + #13#10 +
    '  "relay": 21119,' + #13#10 +
    '  "lobby": 23724,' + #13#10 +
    '  "game": 23730,' + #13#10 +
    '  "replays": 23728,' + #13#10 +
    '  "ingest": 23727' + #13#10 +
    ' },' + #13#10 +
    ' "log_dir": "logs\\openwatch-dll"' + #13#10 +
    '}' + #13#10;
end;

procedure ApplyGameConfig();
var
  ConfigPath, ArgPath, Desired, Existing, Current, NewText: String;
begin
  ConfigPath := ExpandConstant('{app}\config.json');
  ArgPath := Trim(ParseGameExeParam());

  if FileExists(ConfigPath) then
  begin
    // Upgrade/existing install: PRESERVE config.json unless the user explicitly supplied
    // /GAMEEXE= or changed the wizard page's pre-filled value.
    Desired := '';
    if ArgPath <> '' then
      Desired := ArgPath
    else if (not WizardSilent) and (GamePage <> nil) then
      Desired := Trim(GamePage.Values[0]);
    if Desired = '' then
      Exit;
    if not LoadJsonText(ConfigPath, Current) then
      Exit;
    if not ExtractJsonString(Current, 'game_path', Existing) then
      Existing := '';
    if (ArgPath = '') and (Desired = Existing) then
      Exit;
    NewText := PatchGamePathJson(Current, Desired);
    SaveJsonText(ConfigPath, NewText);
    Log('iris: updated game_path in existing config.json to "' + Desired + '"');
    Exit;
  end;

  // New install: create full default config.json. Empty game_path lets the launcher
  // auto-detect the game executable.
  Desired := ArgPath;
  if (Desired = '') and (not WizardSilent) and (GamePage <> nil) then
    Desired := Trim(GamePage.Values[0]);
  if Desired = '' then
    Desired := BuildTimeGameExe();
  SaveJsonText(ConfigPath, DefaultConfigJson(Desired));
  Log('iris: created config.json (game_path="' + Desired + '")');
end;

procedure InitializeWizard();
begin
  GamePageInitialized := False;
  LastAutoGameExe := '';
  if WizardSilent then
    Exit;
  GamePage := CreateInputFilePage(
    wpSelectDir,
    'Game installation',
    'Where is the Overwatch game executable?',
    'Select the Overwatch game executable (Overwatch.exe or mygame.exe). ' +
    'Leave this empty to let iris auto-detect the game at startup.');
  GamePage.Add(
    'Game executable:',
    'Executable files|*.exe|All files|*.*',
    '.exe');
end;

procedure CurPageChanged(CurPageID: Integer);
var
  Val: String;
begin
  if (GamePage <> nil) and (CurPageID = GamePage.ID) then
  begin
    if (not GamePageInitialized) or (Trim(GamePage.Values[0]) = LastAutoGameExe) then
    begin
      Val := InitialGameExe();
      GamePage.Values[0] := Val;
      LastAutoGameExe := Val;
    end;
    GamePageInitialized := True;
  end;
end;

function NextButtonClick(CurPageID: Integer): Boolean;
var
  Val: String;
begin
  Result := True;
  if (GamePage <> nil) and (CurPageID = GamePage.ID) then
  begin
    Val := Trim(GamePage.Values[0]);
    if (Val <> '') and (not FileExists(Val)) then
    begin
      if MsgBox('The game executable was not found:' + #13#10 + Val + #13#10#13#10 +
                'iris can still continue and auto-detect the game at startup. ' +
                'Continue anyway?', mbConfirmation, MB_YESNO) = IDNO then
        Result := False;
    end;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    ApplyGameConfig();
end;
