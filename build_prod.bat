@echo off
setlocal
chcp 65001 >nul
set "BEEFTV_BUILD_ROOT=%~dp0"
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create([IO.File]::ReadAllText((Join-Path $env:BEEFTV_BUILD_ROOT 'scripts\build-prod.ps1'), [Text.Encoding]::UTF8)))" %*
set "BUILD_EXIT_CODE=%ERRORLEVEL%"
endlocal & exit /b %BUILD_EXIT_CODE%
