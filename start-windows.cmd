@echo off
setlocal
cd /d "%~dp0"
rem Keep manual proxy tests from triggering the daily token rotation.
if not defined TELEAGENT_REFRESH set "TELEAGENT_REFRESH=0"
teleagent2api.exe -addr 127.0.0.1:8787
endlocal
