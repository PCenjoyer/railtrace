@echo off
setlocal
cd /d "%~dp0"
if exist "bin\railtrace.exe" (
  "bin\railtrace.exe" -addr 127.0.0.1:0 -open
) else (
  go run ./cmd/railtrace -addr 127.0.0.1:0 -open
)
if errorlevel 1 pause
