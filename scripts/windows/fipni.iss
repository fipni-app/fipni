; Inno Setup 6 script for building a single double-clickable Windows installer:
;   iscc /DFipniVersion=v0.1.0 /DBinDir=dist\fipni-v0.1.0-windows-amd64 scripts\windows\fipni.iss
;
; Inno Setup (iscc) is preinstalled on GitHub Actions windows-latest runners.
; Keep this file encoded as UTF-8 with BOM so Inno Setup 6 renders Spanish accents properly.

#ifndef FipniVersion
  #define FipniVersion "v0.1.0-dev"
#endif

#ifndef BinDir
  #define BinDir "..\.."
#endif

[Setup]
AppId={{8F9C3F1E-42F1-4E53-9B9A-6D84F1E72A01}
AppName=Fipni
AppVersion={#FipniVersion}
AppPublisher=Fipni
AppPublisherURL=https://github.com/fipni-app/fipni
AppSupportURL=https://github.com/fipni-app/fipni/issues
; Fixed install path: fipni service expects C:\Program Files\Fipni.
DefaultDirName={autopf}\Fipni
DisableDirPage=yes
DefaultGroupName=Fipni
DisableProgramGroupPage=yes
LicenseFile=..\..\LICENSE
SetupIconFile=..\..\logo\on.ico
UninstallDisplayIcon={app}\fipni-tray.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
OutputDir=..\..\dist
OutputBaseFilename=fipni-setup-{#FipniVersion}-windows-amd64

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[CustomMessages]
english.LaunchFipni=Launch Fipni taskbar icon
spanish.LaunchFipni=Iniciar el icono de Fipni en la barra de tareas
english.CreateDesktopIcon=Create a desktop shortcut
spanish.CreateDesktopIcon=Crear un acceso directo en el escritorio
english.ServiceOutputTitle=Fipni service setup
spanish.ServiceOutputTitle=Configuración del servicio de Fipni
english.ServiceOutputSub=Next steps reported by "fipni.exe service install":
spanish.ServiceOutputSub=Siguientes pasos mostrados por "fipni.exe service install":
english.ServiceOutputHint=Review the commands below (for example, setting your web password or inviting your first agent) before clicking Next.
spanish.ServiceOutputHint=Revisa los comandos de abajo (por ejemplo, crear tu contraseña web o invitar a tu primer agente) antes de pulsar Siguiente.
english.ServiceInstallFailed=Fipni files were copied, but "fipni.exe service install" failed (exit code %1). See the output on the next screen or run it in an Administrator PowerShell window.
spanish.ServiceInstallFailed=Se copiaron los archivos de Fipni, pero "fipni.exe service install" falló (código %1). Revisa la salida en la pantalla siguiente o ejecútalo en PowerShell como Administrador.
english.DeleteDataPrompt=Do you also want to delete all Fipni data, wiki pages, backups, and settings in %1?%n%nChoose No to keep your wiki.
spanish.DeleteDataPrompt=¿Quieres borrar también todos los datos, páginas del wiki, copias de seguridad y ajustes de Fipni en %1?%n%nElige No para conservar tu wiki.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#BinDir}\fipni.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BinDir}\fipni-tray.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\logo\on.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\NOTICES"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Fipni"; Filename: "{app}\fipni-tray.exe"; Parameters: "--open"; IconFilename: "{app}\on.ico"
Name: "{autodesktop}\Fipni"; Filename: "{app}\fipni-tray.exe"; Parameters: "--open"; IconFilename: "{app}\on.ico"; Tasks: desktopicon

[UninstallDelete]
; Ensure no leftover helper files, user shortcuts, or empty folders remain.
Type: files; Name: "{localappdata}\Programs\Fipni\fipni-tray.exe"
Type: files; Name: "{localappdata}\Programs\Fipni\fipni.ico"
Type: files; Name: "{userprograms}\Fipni.lnk"
Type: dirifempty; Name: "{localappdata}\Programs\Fipni"
Type: dirifempty; Name: "{app}"

[Run]
; Launch the tray icon as the normal signed-in user (never elevated!).
Filename: "{app}\fipni-tray.exe"; Description: "{cm:LaunchFipni}"; Flags: nowait postinstall skipifsilent runasoriginaluser

[Code]
var
  ServiceOutputPage: TOutputMsgMemoWizardPage;

procedure InitializeWizard;
begin
  ServiceOutputPage := CreateOutputMsgMemoPage(
    wpInstalling,
    CustomMessage('ServiceOutputTitle'),
    CustomMessage('ServiceOutputSub'),
    CustomMessage('ServiceOutputHint'),
    ''
  );
end;

procedure StopTrayProcess;
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/IM fipni-tray.exe /F', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ExistingFipni: String;
  ResultCode: Integer;
begin
  Result := '';
  StopTrayProcess;
  ExistingFipni := ExpandConstant('{app}\fipni.exe');
  if FileExists(ExistingFipni) then
    Exec(ExistingFipni, 'service stop', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  ResultCode: Integer;
  LogFile, CmdArgs, Msg: String;
  OutputText: AnsiString;
begin
  if CurStep = ssPostInstall then
  begin
    LogFile := ExpandConstant('{tmp}\fipni-service-install.txt');
    CmdArgs := '/c ""' + ExpandConstant('{app}\fipni.exe') + '" service install > "' + LogFile + '" 2>&1"';
    if not Exec(ExpandConstant('{sys}\cmd.exe'), CmdArgs, '', SW_HIDE, ewWaitUntilTerminated, ResultCode) then
      ResultCode := -1;

    if FileExists(LogFile) then
    begin
      if LoadStringFromFile(LogFile, OutputText) then
        ServiceOutputPage.RichEditViewer.Text := String(OutputText);
      DeleteFile(LogFile);
    end;

    if ResultCode <> 0 then
    begin
      Msg := FmtMessage(CustomMessage('ServiceInstallFailed'), [IntToStr(ResultCode)]);
      SuppressibleMsgBox(Msg, mbError, MB_OK, IDOK);
    end;
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  ResultCode: Integer;
  UserTray, UserIcon, UserShortcut, UserDir, DataDir, Prompt: String;
begin
  if CurUninstallStep = usUninstall then
  begin
    StopTrayProcess;
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', 'Fipni');
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run', 'Fipni');
    UserTray := ExpandConstant('{localappdata}\Programs\Fipni\fipni-tray.exe');
    if FileExists(UserTray) then
      DeleteFile(UserTray);
    UserIcon := ExpandConstant('{localappdata}\Programs\Fipni\fipni.ico');
    if FileExists(UserIcon) then
      DeleteFile(UserIcon);
    UserShortcut := ExpandConstant('{userprograms}\Fipni.lnk');
    if FileExists(UserShortcut) then
      DeleteFile(UserShortcut);
    UserDir := ExpandConstant('{localappdata}\Programs\Fipni');
    if DirExists(UserDir) then
      RemoveDir(UserDir);
    if FileExists(ExpandConstant('{app}\fipni.exe')) then
      Exec(ExpandConstant('{app}\fipni.exe'), 'service uninstall', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  end;

  if CurUninstallStep = usPostUninstall then
  begin
    DataDir := ExpandConstant('{commonappdata}\Fipni');
    if DirExists(DataDir) then
    begin
      Prompt := FmtMessage(CustomMessage('DeleteDataPrompt'), [DataDir]);
      if SuppressibleMsgBox(Prompt, mbConfirmation, MB_YESNO or MB_DEFBUTTON2, IDNO) = IDYES then
        DelTree(DataDir, True, True, True);
    end;
  end;
end;
