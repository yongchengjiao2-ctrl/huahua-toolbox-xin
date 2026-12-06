@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo 正在启动花花漫剧工作台...
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\start-local.ps1"
if errorlevel 1 (
    echo.
    echo 启动失败，请检查上方提示。
    pause
)
