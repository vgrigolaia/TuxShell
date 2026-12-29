; TuxShell's Windows installer, built with Inno Setup 6:
;   iscc /DAppVersion=1.2.3 build\windows\installer\tuxshell.iss
; It packs bin\TuxShell.exe. It asks whether to install for all users (Program Files, needs an administrator) or only for
; the current one (%LOCALAPPDATA%\Programs). An update goes where TuxShell already is, without asking.
; Silent: /VERYSILENT /ALLUSERS or /VERYSILENT /CURRENTUSER.
; Each user's hosts and settings are in %LOCALAPPDATA%\TuxShell, never in the program's folder: updating and uninstalling keep them.

#ifndef AppVersion
  #error Pass the version: /DAppVersion=1.2.3
#endif

[Setup]
; Never change AppId: Windows and the installer know TuxShell by it.
AppId={{F30F8AEE-BAEC-4153-8B0D-DC01820683F5}
AppName=TuxShell
AppVersion={#AppVersion}
AppVerName=TuxShell {#AppVersion}
AppPublisher=vgrigolaia
AppPublisherURL=https://tuxshell.io
AppSupportURL=https://github.com/vgrigolaia/TuxShell/issues
AppUpdatesURL=https://github.com/vgrigolaia/TuxShell/releases
VersionInfoVersion={#AppVersion}
SourceDir=..\..\..
OutputDir=bin
OutputBaseFilename=TuxShell-{#AppVersion}-windows-x64-setup
PrivilegesRequired=admin
PrivilegesRequiredOverridesAllowed=dialog commandline
DefaultDirName={autopf}\TuxShell
DisableProgramGroupPage=yes
; Windows 10 1809 is the first with the terminal support TuxShell uses (ConPTY).
MinVersion=10.0.17763
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
SetupIconFile=build\windows\icon.ico
UninstallDisplayIcon={app}\TuxShell.exe
UninstallDisplayName=TuxShell
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
; An open TuxShell is closed for an update, after asking.
CloseApplications=yes
RestartApplications=no

[Tasks]
Name: desktopicon; Description: "Add a shortcut to the desktop"; Flags: unchecked

[Files]
Source: "bin\TuxShell.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "LICENSE"; DestDir: "{app}"; DestName: "LICENSE.txt"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\TuxShell"; Filename: "{app}\TuxShell.exe"; Comment: "SSH connection manager"
Name: "{autodesktop}\TuxShell"; Filename: "{app}\TuxShell.exe"; Comment: "SSH connection manager"; Tasks: desktopicon

[Run]
Filename: "{app}\TuxShell.exe"; Description: "Start TuxShell"; Flags: nowait postinstall skipifsilent

[Code]
const
  WebView2 = 'Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';

function HasWebView2: Boolean;
var
  Version: String;
begin
  Result := (RegQueryStringValue(HKLM32, 'SOFTWARE\' + WebView2, 'pv', Version) or
    RegQueryStringValue(HKCU, 'Software\' + WebView2, 'pv', Version)) and (Version <> '') and (Version <> '0.0.0.0');
end;

// Windows 11 has WebView2, and most Windows 10 computers do. TuxShell's window needs it.
procedure CurStepChanged(CurStep: TSetupStep);
var
  Code: Integer;
begin
  if (CurStep = ssPostInstall) and not WizardSilent and not HasWebView2 then
    if MsgBox('TuxShell needs the Microsoft Edge WebView2 Runtime, which this computer doesn''t have.' + #13#10#13#10 +
      'Open Microsoft''s download page?', mbConfirmation, MB_YESNO) = IDYES then
      ShellExec('open', 'https://developer.microsoft.com/microsoft-edge/webview2/', '', '', SW_SHOWNORMAL, ewNoWait, Code);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if (CurUninstallStep = usPostUninstall) and not UninstallSilent then
    MsgBox('Hosts and settings are kept in the AppData\Local\TuxShell folder of each user who ran TuxShell.' + #13#10#13#10 +
      'Delete that folder if you don''t need them. Saved passwords are in Windows Credential Manager.', mbInformation, MB_OK);
end;
