@echo off
chcp 65001 >nul
echo 正在安装 WinStacks 桌面叠放 v1.5.0 ...
set "TARGET=%LOCALAPPDATA%\WinStacks"
if not exist "%TARGET%" mkdir "%TARGET%"
taskkill /F /IM WinStacks.exe >nul 2>&1
copy /Y "%~dp0WinStacks.exe" "%TARGET%\WinStacks.exe" >nul
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ws = New-Object -ComObject WScript.Shell; $s = $ws.CreateShortcut([Environment]::GetFolderPath('Desktop') + '\WinStacks 桌面叠放.lnk'); $s.TargetPath = '%TARGET%\WinStacks.exe'; $s.WorkingDirectory = '%TARGET%'; $s.Save(); Set-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'WinStacks' -Value '\"%TARGET%\WinStacks.exe\"'"
echo 安装完成！正在启动 WinStacks 桌面叠放...
start "" "%TARGET%\WinStacks.exe"
timeout /t 2 >nul
