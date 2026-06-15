@echo off
chcp 65001 >nul
cd /d "%~dp0"

echo 编译 dbops...
go build -o dbops.exe ./cmd/server
if %errorlevel% neq 0 (
    echo 编译失败!
    pause
    exit /b 1
)
echo 编译成功: dbops.exe
pause
