@echo off
chcp 65001 >nul
title Desinstalar Painel Carpa
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0desinstalar.ps1"
echo.
pause
