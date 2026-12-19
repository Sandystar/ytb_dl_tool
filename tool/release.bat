@echo off
setlocal enabledelayedexpansion

pushd "%~dp0.."
set "ROOT_DIR=%CD%"
set "SRC_DIR=%ROOT_DIR%\src"
set "VERSION_FILE=%SRC_DIR%\internal\version\version.go"
set "WAILS_FILE=%SRC_DIR%\wails.json"

echo ==================================================
echo   Youtube DL Git Commit, Push, Release ^& Docker
echo ==================================================

for /f "tokens=1,* delims==" %%a in ('findstr /r /c:"^[	 ]*Version[	 ]*=" "%VERSION_FILE%"') do for %%v in (%%b) do set "CUR_VERSION=%%~v"
if "%CUR_VERSION%"=="" goto :err_read_ver

echo [INFO] Current version: %CUR_VERSION%
set /p "NEW_VERSION=Enter release version [Enter to keep %CUR_VERSION%]: "
if "%NEW_VERSION%"=="" set "NEW_VERSION=%CUR_VERSION%"
set "TAG_NAME=v%NEW_VERSION%"

if "%NEW_VERSION%"=="%CUR_VERSION%" goto :skip_version_bump

echo [STEP 1/5] Updating version to %NEW_VERSION%...
powershell -NoProfile -Command "$v = Get-Content -Raw '%VERSION_FILE%'; $v = $v -replace '(Version\s*=\s*)\"[^\"]+\"', ('$1\"%NEW_VERSION%\"'); [System.IO.File]::WriteAllText('%VERSION_FILE%', $v, [System.Text.UTF8Encoding]::new($false)); $w = Get-Content -Raw '%WAILS_FILE%'; $w = $w -replace '\"productVersion\": \"[^\"]+\"', '\"productVersion\": \"%NEW_VERSION%\"'; [System.IO.File]::WriteAllText('%WAILS_FILE%', $w, [System.Text.UTF8Encoding]::new($false))"
if errorlevel 1 goto :err_update_ver
goto :preflight

:skip_version_bump
echo [STEP 1/5] Keeping version %NEW_VERSION%.

:preflight
echo [STEP 2/5] Running local preflight checks (frontend build + Go tests)...
pushd "%SRC_DIR%\frontend"
if exist node_modules goto :skip_npm_install
call npm install
if errorlevel 1 goto :err_preflight_pop2
:skip_npm_install
call npm run build
if errorlevel 1 goto :err_preflight_pop2
popd

pushd "%SRC_DIR%"
go test -count=1 ./...
if errorlevel 1 goto :err_preflight_pop2
go vet ./...
if errorlevel 1 goto :err_preflight_pop2
go vet -tags server ./cmd/server
if errorlevel 1 goto :err_preflight_pop2
popd

echo.
echo [STEP 3/5] Current Git status:
git status --short
echo.

set /p "COMMIT_MSG=Enter commit message [Enter for 'release: %TAG_NAME%']: "
if "%COMMIT_MSG%"=="" set "COMMIT_MSG=release: %TAG_NAME%"

set /p "CONFIRM=Commit, tag %TAG_NAME%, and push to trigger Release + Docker? [y/N]: "
if /i not "%CONFIRM%"=="y" goto :abort_release

echo [STEP 4/5] Committing changes...
git add -A
git diff --cached --quiet
if not errorlevel 1 goto :skip_commit

git commit -m "%COMMIT_MSG%"
if errorlevel 1 goto :err_commit
goto :create_tag

:skip_commit
echo [INFO] No staged file changes to commit; proceeding to tag and push.

:create_tag
git rev-parse "%TAG_NAME%" >nul 2>&1
if errorlevel 1 goto :do_tag
echo [WARN] Tag %TAG_NAME% already exists locally. Replacing local tag...
git tag -d "%TAG_NAME%"
:do_tag
git tag -a "%TAG_NAME%" -m "Release %TAG_NAME%"
if errorlevel 1 goto :err_tag

echo [STEP 5/5] Pushing branch and tag %TAG_NAME% to origin...
git push origin HEAD
if errorlevel 1 goto :err_push
git push origin "%TAG_NAME%" --force
if errorlevel 1 goto :err_push

echo.
echo [SUCCESS] Release %TAG_NAME% pushed. GitHub Actions will build Windows ZIP and Docker images.
popd
endlocal
exit /b 0

:abort_release
echo [ABORTED] Release cancelled by user.
popd
endlocal
exit /b 0

:err_read_ver
echo [ERROR] Failed to read current version from src\internal\version\version.go
popd
endlocal
exit /b 1

:err_update_ver
echo [ERROR] Failed to update version files.
popd
endlocal
exit /b 1

:err_preflight_pop2
echo [ERROR] Preflight check failed.
popd
popd
endlocal
exit /b 1

:err_commit
echo [ERROR] git commit failed.
popd
endlocal
exit /b 1

:err_tag
echo [ERROR] Failed to create git tag %TAG_NAME%.
popd
endlocal
exit /b 1

:err_push
echo [ERROR] git push failed.
popd
endlocal
exit /b 1
