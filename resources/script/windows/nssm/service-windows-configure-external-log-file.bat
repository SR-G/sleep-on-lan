@echo off
rem Writes the logs of the service in sleep-on-lan.log, next to this script : to be run as administrator
setlocal
rem nssm.exe : next to this script, otherwise found through the PATH
set "NSSM=%~dp0nssm.exe"
if not exist "%NSSM%" set "NSSM=nssm.exe"

"%NSSM%" set SleepOnLan AppStdout "%~dp0sleep-on-lan.log"
"%NSSM%" set SleepOnLan AppStderr "%~dp0sleep-on-lan.log"
"%NSSM%" restart SleepOnLan
pause
