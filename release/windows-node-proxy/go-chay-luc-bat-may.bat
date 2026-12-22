@echo off
setlocal EnableExtensions
REM Go ban chay nen SYSTEM (tu tim dung thu muc da cai, du anh co doi ten/thu
REM muc luc cai hay khong - giu lai cau hinh va state trong thu muc do).
REM Can tai khoan Administrator MOT lan: Windows se hoi UAC (nhap tai khoan admin).
REM Tim file .exe node nam canh script nay (ten exe nao cung duoc).
set "EXE="
for %%F in ("%~dp0*.exe") do if not defined EXE set "EXE=%%~fF"
if not defined EXE (
  echo LOI: khong thay file .exe node canh script nay.
  pause
  exit /b 1
)
echo Go: "%EXE%" uninstall-service
echo Ket qua hien o cua so Administrator moi mo ra.
"%EXE%" uninstall-service
echo.
pause
