@echo off
chcp 65001 >nul
cd /d "%~dp0"

echo [1/3] 停止旧服务...
for /f "tokens=5" %%a in ('netstat -ano ^| findstr :8080 ^| findstr LISTENING') do (
    taskkill /F /PID %%a >nul 2>&1
    echo   已终止 PID: %%a
)
timeout /t 1 /nobreak >nul

echo [2/3] 启动 dbops...
start "dbops" /B dbops.exe

echo [3/3] 等待就绪...
timeout /t 2 /nobreak >nul
curl -s -o NUL http://localhost:8080/ping && echo   服务已启动: http://localhost:8080 || echo   启动中，请稍后访问...
echo.
pause
