@echo off
rem make-package.bat [version]
rem
rem Builds the package: tpz.exe with the client applications and rulesets
rem embedded, the docs, examples, rulesets, scripts and the source (src.zip).
rem There is one package. Unpacked on a machine it is the installation, and
rem given to an installation it is its update. It carries nothing to build with.
rem
rem It builds the client applications first, so that the program never embeds
rem stale ones, then runs the packager (tools/package) with -zip.
rem
rem The result is dist\tpz-<version>-windows-<arch> and the same name with
rem .zip. Inside the zip everything is in one folder called tpz-v2, whatever
rem the version.
rem
rem The packager works out the version: the release and the next build number,
rem such as v2.0.2-b101. It keeps the last number in tools\package\BUILD, which
rem is committed with the changes the package was built from. A version given
rem here is used as it is and takes no number; the packager empties its output
rem folder first, so a second run with the same one replaces the first.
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
set "VERSIONARG="
if defined VERSION set VERSIONARG=-version "%VERSION%"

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
"%DIST%tpz-package.exe" -zip %VERSIONARG%
if errorlevel 1 (
  echo make-package: the packager failed
  goto :done
)

set "RC=0"
echo.
echo On a machine with no installation: unpack the zip and run tpz.exe serve.
echo.
echo On a machine that has one, either:
echo   - in the organizer application on the server machine's own browser, open
echo     System, Software update, and choose the zip: the server installs it and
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
