@echo off
setlocal
chcp 65001 >nul
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\build_release.ps1"
if %ERRORLEVEL% neq 0 (
    echo [ERROR] Release build failed with exit code %ERRORLEVEL%.
    exit /b %ERRORLEVEL%
)
exit /b 0
