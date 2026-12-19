@echo off
pwsh -NoProfile -File "%~dp0dev-stop.ps1" %*
exit /b %ERRORLEVEL%
