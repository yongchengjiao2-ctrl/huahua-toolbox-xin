@echo off
chcp 65001 >nul
title 花花工具箱 v6.2 一键本地联调体检 (5大支付渠道 + SQLite团队模式)
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0verify-local-link.ps1" -KeepRunning
if errorlevel 1 (
    echo.
    echo [提示] 联调体检存在失败项，请查看上方红色 FAIL 信息。
    pause
)
