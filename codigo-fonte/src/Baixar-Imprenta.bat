@echo off
chcp 65001 >nul
title Baixar Imprenta LGCCC
powershell.exe -NoProfile -ExecutionPolicy Bypass -STA -File "%~dp0Baixar-Imprenta.ps1"
echo.
pause
