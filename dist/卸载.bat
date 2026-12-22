@echo off
chcp 65001 >nul
echo 正在卸载 WinStacks 桌面叠放...
taskkill /F /IM WinStacks.exe >nul 2>&1
powershell -NoProfile -ExecutionPolicy Bypass -Command "Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'WinStacks' -ErrorAction SilentlyContinue; Remove-Item ([Environment]::GetFolderPath('Desktop') + '\WinStacks 桌面叠放.lnk') -Force -ErrorAction SilentlyContinue"
if exist "%LOCALAPPDATA%\WinStacks" rmdir /S /Q "%LOCALAPPDATA%\WinStacks"
echo 卸载完成！
pause
