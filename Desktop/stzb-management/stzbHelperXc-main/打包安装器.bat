@echo off
chcp 65001 >nul
cd /d "%~dp0"

REM ============================================================
REM  STZB Helper - build customer installer (one click)
REM  Output: build\bin\<ProductName>-<Version>-setup.exe
REM  Needs: wails, Go, Node, and NSIS (makensis)
REM ============================================================

REM Add common NSIS install dir to PATH (wails -nsis needs makensis)
if exist "C:\Program Files (x86)\NSIS\makensis.exe" set "PATH=%PATH%;C:\Program Files (x86)\NSIS"
if exist "C:\Program Files\NSIS\makensis.exe" set "PATH=%PATH%;C:\Program Files\NSIS"

echo [1/2] Building frontend + app + installer (production)...
echo.
REM -skipbindings -skipembedcreate dodge the Go 1.27 / wails 2.12 bug
REM ("internal error: package ... without types"). Bindings already exist
REM in frontend/wailsjs, so skipping generation is safe.
REM If you downgrade Go to 1.26.x you can drop these two flags.
wails build -platform windows/amd64 -clean -tags production -nsis -skipbindings -skipembedcreate
if errorlevel 1 (
    echo.
    echo *** BUILD FAILED - see errors above ***
    pause
    exit /b 1
)

echo.
echo [2/2] Done. Installer is in build\bin\ :
echo.
for %%f in (build\bin\*setup*.exe) do echo     %%~ff
echo.
echo Send that setup.exe to your customer.
echo.
pause
