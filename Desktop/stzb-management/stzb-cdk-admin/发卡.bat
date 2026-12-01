@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo ==========================================
echo        STZB v3 发卡工具
echo ==========================================
echo.
echo 可用功能：book battlecall chat mumu-automation ops-tools tile-info
echo （全部功能直接输入 all）
echo.
set /p FEATURES=功能(逗号分隔或 all)[默认 all]:
if "%FEATURES%"=="" set FEATURES=all
set /p DAYS=有效天数[默认 365]:
if "%DAYS%"=="" set DAYS=365
set /p COUNT=张数[默认 1]:
if "%COUNT%"=="" set COUNT=1
echo.
cdkgen.exe issue -features %FEATURES% -days %DAYS% -count %COUNT% -out cards.txt
echo.
echo （卡号同时已写入 cards.txt）
echo.
pause
