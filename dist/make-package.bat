@echo off
rem make-package.bat [version]
rem
rem Builds the package: tpz.exe with the client applications and rulesets
rem embedded, the docs, examples, rulesets, scripts and the source. There is
rem one package. Unpacked on a machine it is the installation, and given to an
rem installation it is its update. It carries nothing to build with.
rem
rem It builds the client applications first, so that the program never embeds
rem stale ones, then runs the packager (tools/package) with -zip.
rem
rem The result is dist\tpz-<version>-windows-<arch> and the same name with
rem .zip. Inside the zip everything is in one folder called tpz-v2, whatever
rem the version. The packager empties its output folder first, so a second run with the
rem same version replaces the first.
rem
rem version defaults to v2.0.2-<today>, the packager's own default (release in tools\package\main.go).
setlocal EnableExtensions

set "RC=1"
set "DIST=%~dp0"
pushd "%~dp0.." || goto :done
set "ROOT=%CD%"

if not exist "%ROOT%\go.mod" (
  echo make-package: %ROOT% is not the repository: no go.mod
  goto :done
)
where go >nul 2>nul
if errorlevel 1 (
  echo make-package: go is not on the PATH
  goto :done
)

set "VERSION=%~1"
if not defined VERSION for /f %%d in ('powershell -NoProfile -Command "Get-Date -Format yyyyMMdd"') do set "VERSION=v2.0.2-%%d"
if not defined VERSION (
  echo make-package: could not work out today's date; pass the version as the first argument
  goto :done
)
set "ARCH="
for /f %%a in ('go env GOARCH') do set "ARCH=%%a"
if not defined ARCH set "ARCH=amd64"
set "OUT=%DIST%tpz-%VERSION%-windows-%ARCH%"

rem A folder of this name with a toolchain in it is a full install package of
rem the kind built before there was one package. Leave it alone.
if exist "%OUT%\toolchain" (
  echo make-package: %OUT% is an older full install package.
  echo Pass another version as the first argument, or move that folder away.
  goto :done
)

rem The packager only builds web\dist when it is missing, so build it here.
if not exist "%ROOT%\tools\node\node.exe" (
  echo make-package: tools\node is missing - packaging web\dist as it stands
  goto :package
)
echo make-package: building the client applications
set "PATH=%ROOT%\tools\node;%PATH%"
pushd "%ROOT%\web"
"%ROOT%\tools\node\node.exe" build.mjs
if errorlevel 1 (
  popd
  echo make-package: the client build failed
  goto :done
)
popd

:package
rem Rebuilt every time (the Go build cache makes it quick) so that the packager
rem never lags behind tools/package.
echo make-package: building the packager
go build -o "%DIST%tpz-package.exe" ./tools/package
if errorlevel 1 (
  echo make-package: the packager did not build
  goto :done
)
"%DIST%tpz-package.exe" -zip -version "%VERSION%" -out "%OUT%"
if errorlevel 1 (
  echo make-package: the packager failed
  goto :done
)

set "RC=0"
echo.
echo Package: %OUT%
echo     zip: %OUT%.zip
echo.
echo On a machine with no installation: unpack the zip and run tpz.exe serve.
echo.
echo On a machine that has one, either:
echo   - in the organizer application on the server machine's own browser, open
echo     Setup, Software update, and choose the zip: the server installs it and
echo     restarts by itself; or
echo   - stop the server, unpack the zip and run update.bat in it, which asks
echo     for the installation's folder.
echo Both replace only the files the package lists, keep the version the
echo installation had and leave the competition data alone. An installation
echo older than v2.0.0-20261209 takes its first update the second way.

:done
popd 2>nul
rem Keep the window open when started by a double-click: Explorer runs
rem cmd /c ""path" " and the trailing space tells that from a shell's own call.
set "CCL=%cmdcmdline:"=%"
if "%CCL:~-1%"==" " echo %CCL% | findstr /i /c:"%~nx0" >nul && pause
exit /b %RC%
