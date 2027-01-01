@echo off
setlocal EnableExtensions
set "SRC=%~dp0"
for %%I in ("%SRC%..\..") do set "BASE=%%~fI"
set "OUT=%BASE%\bin"
set "OBJ=%OUT%\obj"
if not exist "%OUT%" mkdir "%OUT%"
if not exist "%OBJ%" mkdir "%OBJ%"

call "C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat" >nul
if errorlevel 1 (
  echo ERROR: vcvars64.bat not found or failed
  exit /b 1
)

pushd "%SRC%"
rc /nologo /fo "%OBJ%\app.res" app.rc
if errorlevel 1 (
  echo BUILD FAILED: resource compile
  popd
  exit /b 1
)
cl /nologo /std:c++17 /O2 /MT /EHsc /Brepro /DUNICODE /D_UNICODE /DWIN32_LEAN_AND_MEAN /DNOMINMAX /utf-8 /W3 /Gy /Fe:"%OUT%\iris.exe" /Fo:"%OBJ%\\" util.cpp sha256.cpp zstdraw.cpp json.cpp prp.cpp http.cpp memory.cpp capture.cpp preferences.cpp activity_log.cpp jobs.cpp library_view.cpp map_names.cpp bulk_ops.cpp staged_import.cpp undo_stack.cpp shortcuts.cpp theme.cpp text_layout.cpp window_layout.cpp replaymeta.cpp editdraft.cpp library.cpp live.cpp harvest.cpp overlay.cpp import.cpp selftest.cpp gui.cpp main.cpp "%OBJ%\app.res" /link /SUBSYSTEM:WINDOWS /OPT:REF /OPT:ICF /INCREMENTAL:NO user32.lib gdi32.lib shell32.lib comdlg32.lib advapi32.lib ole32.lib winhttp.lib ws2_32.lib
set "RC=%ERRORLEVEL%"
popd
if not "%RC%"=="0" (
  echo BUILD FAILED (%RC%)
  exit /b %RC%
)
echo BUILD OK: %OUT%\iris.exe
exit /b 0
