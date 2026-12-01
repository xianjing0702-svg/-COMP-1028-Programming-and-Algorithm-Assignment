@echo off
chcp 65001 >nul
cd /d "%~dp0"

REM ============================================================
REM  率土之滨助手 —— 客户安装包一键打包
REM  产物：build\bin\率土之滨助手-<版本>-setup.exe
REM  要求：已装 wails、Go、Node，以及 NSIS（makensis）
REM ============================================================

REM 把常见 NSIS 安装目录临时加进 PATH（wails -nsis 需要 makensis）
if exist "C:\Program Files (x86)\NSIS\makensis.exe" set "PATH=%PATH%;C:\Program Files (x86)\NSIS"
if exist "C:\Program Files\NSIS\makensis.exe" set "PATH=%PATH%;C:\Program Files\NSIS"

echo [1/2] 构建前端 + 主程序 + 安装器（production 正式包）...
echo.
REM -skipbindings -skipembedcreate 用来绕开 Go 1.27 与 wails 2.12 的兼容 bug
REM （go/packages 报 "internal error: package ... without types"）。
REM 绑定文件已在 frontend/wailsjs 里，跳过生成不影响结果。
REM 若将来把 Go 降到 1.26.x，可去掉这两个参数。
wails build -platform windows/amd64 -clean -tags production -nsis -skipbindings -skipembedcreate
if errorlevel 1 (
    echo.
    echo *** 构建失败，请看上面的报错 ***
    pause
    exit /b 1
)

echo.
echo [2/2] 完成！安装器在 build\bin\ 目录下：
echo.
for %%f in (build\bin\*setup*.exe) do echo     %%~ff
echo.
echo 把上面这个 setup.exe 发给客户即可。
echo.
pause
