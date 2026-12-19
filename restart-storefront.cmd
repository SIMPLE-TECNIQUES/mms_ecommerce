@echo off
setlocal
echo MMS project folder: "%~dp0"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0restart-storefront.ps1"
set "RESTART_EXIT=%ERRORLEVEL%"
if not "%RESTART_EXIT%"=="0" pause
exit /b %RESTART_EXIT%
