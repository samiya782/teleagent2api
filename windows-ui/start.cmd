@echo off
setlocal
pushd "%~dp0" || exit /b 1
set "TA_PY=python.exe"
set "TA_OPTION="
if /I "%~1"=="--no-browser" set "TA_OPTION=--no-browser"
if exist ".venv\Scripts\python.exe" set "TA_PY=.venv\Scripts\python.exe"
"%TA_PY%" -c "import sys;sys.exit(sys.version_info < (3,10))" >nul 2>&1
if errorlevel 1 (
  echo Windows Python 3.10 or later is required.
  goto failed
)
"%TA_PY%" -B -c "import uiautomation" >nul 2>&1
if errorlevel 1 (
  echo Preparing the local Python environment for TeleAgent...
  if not exist ".venv\Scripts\python.exe" python.exe -m venv .venv
  if errorlevel 1 goto failed
  if exist "wheels\*.whl" (
    ".venv\Scripts\python.exe" -m pip install --no-index --find-links=wheels --require-hashes -r requirements.txt
  ) else (
    ".venv\Scripts\python.exe" -m pip install --require-hashes -r requirements.txt
  )
  if errorlevel 1 goto failed
  set "TA_PY=.venv\Scripts\python.exe"
)
"%TA_PY%" -X utf8 -B app.py %TA_OPTION%
if errorlevel 1 goto failed
popd
exit /b 0
:failed
echo Startup failed. See README.md
pause
popd
exit /b 1
