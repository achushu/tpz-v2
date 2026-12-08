@echo off
rem make-update.bat [version]
rem
rem Builds a minimal update of the server install package, for an installation
rem that already has its dependencies in place (the Go toolchain, the module
rem cache, the portable Node and the web node_modules from a full package).
rem It runs the packager (tools/package) with -skip-toolchain -skip-node -zip,
rem so the update carries only what changes between builds: tpz.exe with the
rem client applications and rulesets embedded, the docs, examples, rulesets,
rem scripts and the source.
rem
rem The result is dist\tpz-<version>-windows-<arch>-update and the same name
rem with .zip. The "-update" suffix matters: the packager empties its output
rem folder first, and the default name is the full package's.
rem
rem version defaults to v2.0.0-<today>, the packager's own default.
setlocal EnableExtensions

set "RC=1"
set "DIST=%~dp0"
pushd "%~dp0.." || goto :done
set "ROOT=%CD%"

if not exist "%ROOT%\go.mod" (
  echo make-update: %ROOT% is not the repository: no go.mod
  goto :done
)
where go >nul 2>nul
if errorlevel 1 (
  echo make-update: go is not on the PATH
  goto :done
)

set "VERSION=%~1"
if not defined VERSION for /f %%d in ('powershell -NoProfile -Command "Get-Date -Format yyyyMMdd"') do set "VERSION=v2.0.0-%%d"
if not defined VERSION (
  echo make-update: could not work out today's date; pass the version as the first argument
  goto :done
)
set "ARCH="
for /f %%a in ('go env GOARCH') do set "ARCH=%%a"
if not defined ARCH set "ARCH=amd64"
set "OUT=%DIST%tpz-%VERSION%-windows-%ARCH%-update"

rem The packager only builds web\dist when it is missing, so build it here:
rem an update must not embed stale client applications.
if not exist "%ROOT%\tools\node\node.exe" (
  echo make-update: tools\node is missing - packaging web\dist as it stands
  goto :package
)
echo make-update: building the client applications
set "PATH=%ROOT%\tools\node;%PATH%"
pushd "%ROOT%\web"
"%ROOT%\tools\node\node.exe" build.mjs
if errorlevel 1 (
  popd
  echo make-update: the client build failed
  goto :done
)
popd

:package
rem Rebuilt every time (the Go build cache makes it quick) so that the packager
rem never lags behind tools/package.
echo make-update: building the packager
go build -o "%DIST%tpz-package.exe" ./tools/package
if errorlevel 1 (
  echo make-update: the packager did not build
  goto :done
)
"%DIST%tpz-package.exe" -skip-toolchain -skip-node -zip -version "%VERSION%" -out "%OUT%"
if errorlevel 1 (
  echo make-update: the packager failed
  goto :done
)

rem The update assumes the installation's dependencies still fit. Compare the
rem lock files with the newest full package here and say so when they differ.
set "BASE="
for /f "delims=" %%d in ('dir /b /ad /o-d "%DIST%tpz-*" 2^>nul') do if not defined BASE if exist "%DIST%%%d\toolchain\go" set "BASE=%%d"
if not defined BASE goto :report
set "CHANGED="
fc /b "%ROOT%\go.sum" "%DIST%%BASE%\src\go.sum" >nul 2>nul
if errorlevel 1 set "CHANGED= go.sum"
fc /b "%ROOT%\web\package-lock.json" "%DIST%%BASE%\src\web\package-lock.json" >nul 2>nul
if errorlevel 1 set "CHANGED=%CHANGED% web\package-lock.json"
if not defined CHANGED goto :report
echo.
echo WARNING: dependencies changed since the full package %BASE%:
echo    %CHANGED%
echo tpz.exe in the update runs as it is, but building from source or running the
echo scenarios on the installation needs a full package (run the packager with no
echo -skip flags).

:report
set "RC=0"
echo.
echo Update package: %OUT%
echo            zip: %OUT%.zip
echo.
echo To apply it: stop the server, unpack the zip and copy the contents of its
echo folder over the existing installation, for example
echo     robocopy UPDATE-FOLDER INSTALL-FOLDER /E
echo Copy over; do not mirror or replace the installation folder. The toolchain,
echo tools\node, src\web\node_modules and the competition data are not in the
echo update and must stay where they are.

:done
popd 2>nul
rem Keep the window open when started by a double-click: Explorer runs
rem cmd /c ""path" " and the trailing space tells that from a shell's own call.
set "CCL=%cmdcmdline:"=%"
if "%CCL:~-1%"==" " echo %CCL% | findstr /i /c:"%~nx0" >nul && pause
exit /b %RC%
