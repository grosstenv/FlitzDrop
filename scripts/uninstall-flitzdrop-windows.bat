@echo off
title FlitzDrop Tam Kaldirici (Uninstaller)
echo ==========================================
echo   FlitzDrop Windows Kaldirici Baslatiliyor
echo ==========================================

echo [1/5] Calisan FlitzDrop surecleri durduruluyor...
taskkill /F /IM flitzdrop.exe >nul 2>&1
taskkill /F /IM flitzdrop-windows-amd64.exe >nul 2>&1

if exist "%LocalAppData%\FlitzDrop\flitzdrop.exe" (
    "%LocalAppData%\FlitzDrop\flitzdrop.exe" uninstall >nul 2>&1
)

echo [2/5] Kayit defteri ve baslangic girdileri temizleniyor...
reg delete "HKCU\Software\Microsoft\Windows\CurrentVersion\Run" /v "FlitzDrop" /f >nul 2>&1
reg delete "HKCU\Software\Classes\*\shell\FlitzDrop" /f >nul 2>&1
reg delete "HKCU\Software\Classes\Directory\shell\FlitzDrop" /f >nul 2>&1
del /F /Q "%AppData%\Microsoft\Windows\SendTo\FlitzDrop.lnk" >nul 2>&1

echo [3/5] Program ve yapilandirma dosyalari siliniyor...
rmdir /S /Q "%LocalAppData%\FlitzDrop" >nul 2>&1
rmdir /S /Q "%AppData%\FlitzDrop" >nul 2>&1

echo [4/5] Guvenlik duvari kurallari temizleniyor...
netsh advfirewall firewall delete rule name="FlitzDrop" >nul 2>&1

echo [5/5] Tamamlandi! FlitzDrop sistemden tamamen kaldirildi.
echo.
pause
