@echo off
rem MMS Computers: start the Angular storefront on http://localhost:4200
rem Start start-mms.cmd first so the site can reach the API.
setlocal
echo MMS project folder: "%~dp0"
cd /d "%~dp0storefront-angular" || exit /b 1

set "PNPM=pnpm"
where pnpm >nul 2>&1
if errorlevel 1 set "PNPM=C:\Users\User\.cache\codex-runtimes\codex-primary-runtime\dependencies\bin\fallback\pnpm.cmd"

rem Install packages on the first run, and again when new packages were added
rem (@angular/ssr arrived with prerendering on 2026-10-27).
if not exist node_modules\@angular\cli\bin\ng.js goto :install
if exist node_modules\@angular\ssr\package.json goto :ready
:install
(
  echo Installing packages ...
  call "%PNPM%" install --frozen-lockfile
  if not exist node_modules\@angular\ssr\package.json goto :fail
  if not exist node_modules\@angular\cli\bin\ng.js goto :fail
)

:ready
echo Opening http://localhost:4200 when ready ...
start "" http://localhost:4200
call "%PNPM%" start --host 127.0.0.1
goto :end

:fail
echo.
echo Something went wrong. Copy the messages above and send them to Claude.
:end
pause
endlocal
