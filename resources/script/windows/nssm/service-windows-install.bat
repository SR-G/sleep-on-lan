@echo off
rem Installs and starts the service : to be run as administrator
setlocal
rem nssm.exe : next to this script, otherwise found through the PATH
set "NSSM=%~dp0nssm.exe"
if not exist "%NSSM%" set "NSSM=nssm.exe"
rem sol.exe : in the parent folder
for %%I in ("%~dp0..\sol.exe") do set "SOL=%%~fI"

"%NSSM%" install SleepOnLan "%SOL%"
rem Needed by NSSM 2.24 on Windows 10 or later (https://github.com/SR-G/sleep-on-lan/issues/8)
"%NSSM%" set SleepOnLan AppNoConsole 1
"%NSSM%" start SleepOnLan
pause
