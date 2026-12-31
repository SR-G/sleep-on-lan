@echo off
rem Stops and removes the service : to be run as administrator
setlocal
rem nssm.exe : next to this script, otherwise found through the PATH
set "NSSM=%~dp0nssm.exe"
if not exist "%NSSM%" set "NSSM=nssm.exe"

"%NSSM%" stop SleepOnLan
"%NSSM%" remove SleepOnLan confirm
pause
