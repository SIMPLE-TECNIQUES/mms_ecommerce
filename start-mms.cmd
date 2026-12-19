@echo off
rem ---------------------------------------------------------------------------
rem MMS Electronics: start PostgreSQL (D:\pgsql) and the Go API on port 8080.
rem Double-click this file, or run it from Command Prompt. Close the window
rem (or press Ctrl+C) to stop the API. PostgreSQL keeps running until you run
rem   "D:\pgsql\bin\pg_ctl.exe" -D "D:\pgsql\data" stop
rem ---------------------------------------------------------------------------
setlocal
echo MMS project folder: "%~dp0"
set "PGBIN=D:\pgsql\bin"
set "PGDATA=D:\pgsql\data"
set "PGLOG=D:\pgsql\postgres.log"
set "PGUSER=postgres"
set "PGPASSWORD=postgres"
set "PGHOST=localhost"

if not exist "%PGBIN%\pg_ctl.exe" (
  echo PostgreSQL was not found in %PGBIN%. Edit PGBIN at the top of this file.
  goto :fail
)

where go >nul 2>&1
if errorlevel 1 (
  echo Go is not installed or not on PATH. Install Go 1.26 from https://go.dev/dl/ and try again.
  goto :fail
)

rem 1. Create the database storage the first time.
if exist "%PGDATA%\PG_VERSION" goto :haveData
echo [1/4] Creating PostgreSQL data folder %PGDATA% ...
>"%TEMP%\mms-pgpass.txt" echo postgres
"%PGBIN%\initdb.exe" -D "%PGDATA%" -U postgres --pwfile="%TEMP%\mms-pgpass.txt" -E UTF8 --locale=C
if errorlevel 1 (
  del "%TEMP%\mms-pgpass.txt" >nul 2>&1
  goto :fail
)
del "%TEMP%\mms-pgpass.txt" >nul 2>&1
goto :dataReady
:haveData
echo [1/4] PostgreSQL data folder found: %PGDATA%
:dataReady

rem 2. Start PostgreSQL if it is not running.
"%PGBIN%\pg_ctl.exe" -D "%PGDATA%" status >nul 2>&1
if errorlevel 1 (
  echo [2/4] Starting PostgreSQL ...
  "%PGBIN%\pg_ctl.exe" -D "%PGDATA%" -l "%PGLOG%" -w start
  if errorlevel 1 (
    echo PostgreSQL did not start. See %PGLOG%
    goto :fail
  )
) else (
  echo [2/4] PostgreSQL is already running.
)

rem 3. Create the databases if they are missing.
for %%D in (mms_commerce mms_test) do (
  "%PGBIN%\psql.exe" -d postgres -tAc "select 1 from pg_database where datname='%%D'" | findstr "1" >nul
  if errorlevel 1 (
    echo [3/4] Creating database %%D ...
    "%PGBIN%\createdb.exe" %%D
    if errorlevel 1 goto :fail
  ) else (
    echo [3/4] Database %%D exists.
  )
)

rem 4. Start the API connected to mms_commerce.
set "DATABASE_URL=postgres://postgres:postgres@localhost:5432/mms_commerce?sslmode=disable"
set "APP_ENV=local"
set "HTTP_ADDR=127.0.0.1:8080"
rem Require a verified Google staff or admin session. Never enable shared-token access here.
set "ADMIN_TOKEN="
if not defined ADMIN_EMAILS (
  echo Set ADMIN_EMAILS to the owner Google email before starting MMS.
  goto :fail
)
set "STAFF_EMAILS="
if not defined GOOGLE_CLIENT_ID set "GOOGLE_CLIENT_ID=631948693021-3ebnhn3m0mltktadjgde0op4u4fcmpop.apps.googleusercontent.com"
rem Razorpay test keys (optional). Remove "rem " and fill in to enable online payment:
rem set "RAZORPAY_KEY_ID=rzp_test_xxxxxxxxxxxx"
rem set "RAZORPAY_KEY_SECRET=your_key_secret"

echo [4/4] Starting the MMS API on http://127.0.0.1:8080 in local mode
cd /d "%~dp0backend-api" || exit /b 1
go run ./cmd/api
goto :end

:fail
echo.
echo Something went wrong. Copy the messages above and send them to Claude.
:end
echo.
pause
endlocal
