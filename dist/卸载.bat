@echo off
setlocal
taskkill /F /IM WinStacks.exe >nul 2>&1
powershell -NoProfile -ExecutionPolicy Bypass -Command "Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'WinStacks' -ErrorAction SilentlyContinue; Remove-Item (Join-Path ([Environment]::GetFolderPath('Desktop')) 'WinStacks.lnk') -Force -ErrorAction SilentlyContinue"
if exist "%LOCALAPPDATA%\WinStacks" rmdir /S /Q "%LOCALAPPDATA%\WinStacks"
echo WinStacks uninstalled.
pause