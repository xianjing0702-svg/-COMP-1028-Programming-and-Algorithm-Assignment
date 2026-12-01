@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo ==========================================
echo         STZB v3 License Card Generator
echo ==========================================
echo.
echo Features: book  battlecall  chat  mumu-automation  ops-tools  tile-info
echo (type "all" for every feature)
echo.
set /p FEATURES=Features (comma list or all) [default all]:
if "%FEATURES%"=="" set FEATURES=all
set /p DAYS=Valid days [default 365]:
if "%DAYS%"=="" set DAYS=365
set /p COUNT=Count [default 1]:
if "%COUNT%"=="" set COUNT=1
echo.
"%~dp0cdkgen.exe" issue -features %FEATURES% -days %DAYS% -count %COUNT% -out "%~dp0cards.txt"
echo.
echo (cards are also saved to cards.txt)
echo.
pause
