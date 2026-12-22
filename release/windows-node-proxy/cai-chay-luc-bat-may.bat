@echo off
setlocal EnableExtensions
REM Cai node chay nen bang SYSTEM tu luc bat may, KHONG can ai dang nhap.
REM Can tai khoan Administrator MOT lan: Windows se hoi UAC (nhap tai khoan admin).
REM Tim file .exe node nam canh script nay (ten exe nao cung duoc, VD da doi
REM ten thanh Anydesk.exe) - ten do duoc GIU NGUYEN luc cai, khong bi doi ten.
set "EXE="
for %%F in ("%~dp0*.exe") do if not defined EXE set "EXE=%%~fF"
if not defined EXE (
  echo LOI: khong thay file .exe node canh script nay.
  pause
  exit /b 1
)
REM Muon tu chon thu muc cai (va/hoac doi ten file luc cai), chay script nay
REM kem tham so:   cai-chay-luc-bat-may.bat "D:\ThuMucCuaToi" "tenfile.exe"
REM Khong cho tham so nao: cai vao %ProgramFiles%\TailscaleNode, giu nguyen
REM ten file hien tai (%EXE%).
echo Cai: "%EXE%" install-service %*
echo Ket qua hien o cua so Administrator moi mo ra.
"%EXE%" install-service %*
echo.
pause
