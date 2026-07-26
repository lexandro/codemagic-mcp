@echo off
setlocal enabledelayedexpansion

REM Build codemagic-mcp and install it to a stable location that MCP clients point at.
REM
REM The point of a separate install location is that the binary a client runs must never be the
REM one you are rebuilding. On Windows a running MCP server holds an open handle on its
REM executable, so "go install" into that path fails with "Access is denied" the moment any
REM editor has the server loaded. Keeping the dev build inside the repo and installing
REM deliberately keeps the inner loop unblocked.
REM
REM Updating works even while a client is running the old binary: Windows refuses to overwrite
REM a running executable but allows renaming it, so the old one is moved aside first. The
REM client keeps using the renamed file until it restarts, then picks up the new one.

set "REPO=%~dp0.."
set "INSTALL_DIR=%LOCALAPPDATA%\Programs\codemagic-mcp"
set "TARGET=%INSTALL_DIR%\codemagic-mcp.exe"
set "BUILD=%REPO%\codemagic-mcp.exe"

echo Building...
pushd "%REPO%"
go build -o codemagic-mcp.exe .
if errorlevel 1 (
    echo Build failed.
    popd
    exit /b 1
)
popd

if not exist "%INSTALL_DIR%" mkdir "%INSTALL_DIR%"

REM Move the old binary aside so a running client cannot block the copy.
if exist "%TARGET%" (
    if exist "%TARGET%.old" del /q "%TARGET%.old" >nul 2>&1
    move /y "%TARGET%" "%TARGET%.old" >nul
    if errorlevel 1 (
        echo Could not move the installed binary aside: %TARGET%
        exit /b 1
    )
)

copy /y "%BUILD%" "%TARGET%" >nul
if errorlevel 1 (
    echo Copy failed. Restoring the previous binary.
    if exist "%TARGET%.old" move /y "%TARGET%.old" "%TARGET%" >nul
    exit /b 1
)

REM Only succeeds once every client that had it open has exited; harmless either way.
if exist "%TARGET%.old" del /q "%TARGET%.old" >nul 2>&1

echo Installed: %TARGET%
"%TARGET%" version
echo.
echo Restart your MCP client to pick this up.
endlocal

