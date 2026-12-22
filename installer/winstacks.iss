; WinStacks (桌面叠放) Inno Setup 6 安装脚本（简体中文向导）
#ifndef MyAppVersion
  #define MyAppVersion "1.6.0"
#endif

[Setup]
AppId={{9F4C2A6E-3B18-4D7A-8E5F-2C6A1B9D4E10}
AppName=WinStacks 桌面叠放
AppVersion={#MyAppVersion}
AppPublisher=hehao0020
AppPublisherURL=https://github.com/hehao0020/WinStacks
AppSupportURL=https://github.com/hehao0020/WinStacks/issues
DefaultDirName={localappdata}\WinStacks
DefaultGroupName=WinStacks 桌面叠放
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=..\dist
OutputBaseFilename=WinStacks-Setup
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\WinStacks.exe
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务："
Name: "autostart"; Description: "开机自动启动（推荐）"; GroupDescription: "附加任务："

[Files]
Source: "..\WinStacks.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\WinStacks 桌面叠放"; Filename: "{app}\WinStacks.exe"
Name: "{group}\卸载 WinStacks"; Filename: "{uninstallexe}"
Name: "{autodesktop}\WinStacks 桌面叠放"; Filename: "{app}\WinStacks.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "WinStacks"; ValueData: """{app}\WinStacks.exe"""; Flags: uninsdeletevalue; Tasks: autostart

[Run]
Filename: "{app}\WinStacks.exe"; Description: "立即启动 WinStacks 桌面叠放"; Flags: nowait postinstall skipifsilent
