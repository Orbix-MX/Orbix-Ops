; Orbix Deploy Windows Installer (Inno Setup 6)
; Installs orbixd (Windows Service), orbix-desktop (GUI), and optional orbix CLI in PATH.
; Persistent data lives under C:\ProgramData\OrbixDeploy and is NEVER deleted automatically on uninstall.

#define MyAppName "Orbix Deploy"
#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif
#define MyAppPublisher "Orbix Deploy"
#define MyAppExeName "orbix-desktop.exe"

[Setup]
AppId={{7E8B4D21-9A14-4F03-B6A2-5D4C1B2A90F1}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\..\dist
OutputBaseFilename=OrbixDeploy-Setup-{#MyAppVersion}-windows-amd64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut for Orbix Deploy"; GroupDescription: "Additional icons:"
Name: "addtopath"; Description: "Add orbix CLI to system PATH"; GroupDescription: "CLI & Automation:"
Name: "installservice"; Description: "Register and start orbixd as an automatic Windows Service"; GroupDescription: "Background Daemon:"

[Dirs]
Name: "{commonappdata}\OrbixDeploy"
Name: "{commonappdata}\OrbixDeploy\releases"
Name: "{commonappdata}\OrbixDeploy\logs"
Name: "{commonappdata}\OrbixDeploy\bin"
Name: "{commonappdata}\OrbixDeploy\backups"

[Files]
Source: "..\..\bin\orbixd.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\bin\orbix.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\bin\orbix-desktop.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Registry]
; Configure default ORBIX_DATA_DIR for both CLI and Desktop to match the Windows Service directory.
Root: HKLM; Subkey: "SYSTEM\CurrentControlSet\Control\Session Manager\Environment"; ValueType: string; ValueName: "ORBIX_DATA_DIR"; ValueData: "{commonappdata}\OrbixDeploy"; Flags: uninsdeletevalue
; Optionally append {app} to System PATH for orbix CLI.
Root: HKLM; Subkey: "SYSTEM\CurrentControlSet\Control\Session Manager\Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}"; Tasks: addtopath; Check: NeedsAddPath(ExpandConstant('{app}'))

[Run]
Filename: "{app}\orbixd.exe"; Parameters: "service install --data-dir ""{commonappdata}\OrbixDeploy"""; StatusMsg: "Registering Orbix Deploy Windows Service..."; Flags: runhidden waituntilterminated; Tasks: installservice
Filename: "{app}\orbixd.exe"; Parameters: "service start"; StatusMsg: "Starting Orbix Deploy Windows Service..."; Flags: runhidden waituntilterminated; Tasks: installservice
Filename: "{app}\{#MyAppExeName}"; Description: "Launch {#MyAppName}"; Flags: nowait postinstall skipifsilent runasoriginaluser

[UninstallRun]
Filename: "{app}\orbixd.exe"; Parameters: "service stop"; Flags: runhidden waituntilterminated; RunOnceId: "StopOrbixService"
Filename: "{app}\orbixd.exe"; Parameters: "service uninstall"; Flags: runhidden waituntilterminated; RunOnceId: "UninstallOrbixService"

[Code]
function NeedsAddPath(Param: string): boolean;
var
  OrigPath: string;
begin
  if not RegQueryStringValue(HKEY_LOCAL_MACHINE,
    'SYSTEM\CurrentControlSet\Control\Session Manager\Environment',
    'Path', OrigPath)
  then begin
    Result := True;
    exit;
  end;
  Result := Pos(';' + Uppercase(Param) + ';', ';' + Uppercase(OrigPath) + ';') = 0;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  // Stop existing OrbixDeploy service cleanly during upgrades so orbixd.exe can be replaced.
  Exec(ExpandConstant('{sys}\sc.exe'), 'stop OrbixDeploy', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1200);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    MsgBox('Orbix Deploy has been uninstalled.' + #13#10 +
           'Your persistent data (SQLite database, encrypted secrets, and releases) was preserved at:' + #13#10 +
           ExpandConstant('{commonappdata}\OrbixDeploy'), mbInformation, MB_OK);
  end;
end;
