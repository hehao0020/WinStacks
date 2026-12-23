@echo off
setlocal
set "TARGET=%LOCALAPPDATA%\WinStacks"
if not exist "%TARGET%" mkdir "%TARGET%"
taskkill /F /IM WinStacks.exe >nul 2>&1
copy /Y "%~dp0WinStacks.exe" "%TARGET%\WinStacks.exe" >nul
if errorlevel 1 (
  echo [ERROR] Failed to copy WinStacks.exe. Please extract the zip first.
  pause
  exit /b 1
)
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ws = New-Object -ComObject WScript.Shell; $d = [Environment]::GetFolderPath('Desktop'); $s = $ws.CreateShortcut((Join-Path $d 'WinStacks.lnk')); $s.TargetPath = Join-Path $env:LOCALAPPDATA 'WinStacks\WinStacks.exe'; $s.WorkingDirectory = Join-Path $env:LOCALAPPDATA 'WinStacks'; $s.Save(); $run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'; Set-ItemProperty -Path $run -Name 'WinStacks' -Value ('\"' + (Join-Path $env:LOCALAPPDATA 'WinStacks\WinStacks.exe') + '\"')"
echo WinStacks installed successfully! Starting now...
start "" "%TARGET%\WinStacks.exe"
timeout /t 2 >nul