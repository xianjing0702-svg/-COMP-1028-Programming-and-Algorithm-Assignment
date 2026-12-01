@echo off
chcp 65001 >nul
cd /d "%~dp0"
"%~dp0cdkgen.exe" help
echo.
pause
