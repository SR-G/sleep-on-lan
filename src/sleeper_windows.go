package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Used when an external command is configured without any command line
const fallbackCommandWindows = "C:\\Windows\\System32\\rundll32.exe powrprof.dll,SetSuspendState 0,1,1"

// How long releaseConsole waits for the program that has started the daemon to leave the console
const (
	consoleReleaseTimeout  = 10 * time.Second
	consoleReleaseInterval = 100 * time.Millisecond
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
)

func (conf *Configuration) RegisterDefaultCommand() {
	defaultSleepCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SLEEP, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: true}
	defaultHibernateCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_HIBERNATE, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: false}
	defaultShutdownCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SHUTDOWN, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: false, Sensitive: true}
	conf.Commands = []CommandConfiguration{defaultSleepCommand, defaultHibernateCommand, defaultShutdownCommand}
}

func RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename {
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	return possibleConfigurationFileNames
}

func ExecuteCommand(command CommandConfiguration) error {
	switch command.CommandType {
	case COMMAND_TYPE_INTERNAL_DLL:
		logger.Infof("Executing operation [%s], type [%s]", command.Operation, command.CommandType)
		switch command.Operation {
		case DEFAULT_COMMAND_SLEEP:
			return sleepDLLImplementation(0)
		case DEFAULT_COMMAND_HIBERNATE:
			return sleepDLLImplementation(1)
		case DEFAULT_COMMAND_SHUTDOWN:
			return shutdownDLLImplementation()
		}
		return fmt.Errorf("unknown operation [%s] for type [%s]", command.Operation, command.CommandType)
	case COMMAND_TYPE_EXTERNAL:
		return executeExternalCommand(command, fallbackCommandWindows)
	case COMMAND_TYPE_SHELL:
		return executeShellCommand(command)
	}
	return fmt.Errorf("unknown command type [%s]", command.CommandType)
}

// shellCommand uses the full path of cmd.exe, in order to not depend on the PATH of the service.
// CmdLine is needed because cmd.exe does not understand the way go escapes quotes in the arguments
func shellCommand(commandLine string) (*exec.Cmd, error) {
	folder, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	shell := filepath.Join(folder, "cmd.exe")
	cmd := exec.Command(shell)
	// /D : ignores the AutoRun commands of the registry, /S : only removes the first and the last quotes, thus the ones added here
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + shell + `" /D /S /C "` + commandLine + `"`}
	return cmd, nil
}

func sleepDLLImplementation(state int) error {
	var mod = syscall.NewLazyDLL("Powrprof.dll")
	var proc = mod.NewProc("SetSuspendState")

	// DLL API : public static extern bool SetSuspendState(bool hiberate, bool forceCritical, bool disableWakeEvent);
	// ex. : uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Done Title"))),
	ret, _, lastErr := proc.Call(
		uintptr(state), // hibernate
		uintptr(0),     // forceCritical
		uintptr(0))     // disableWakeEvent

	// The result is a BOOLEAN (= only one byte, the other ones are undefined), 0 = failure
	if byte(ret) == 0 {
		return dllError("SetSuspendState", lastErr)
	}
	return nil
}

// dllError describes a failed DLL call. lastErr is the last error returned by Call(), which is never nil, even if windows gave no reason
func dllError(function string, lastErr error) error {
	if errno, ok := lastErr.(syscall.Errno); ok && errno != 0 {
		return fmt.Errorf("%s failed : %w (error code %d)", function, errno, uint32(errno))
	}
	return fmt.Errorf("%s failed, without any reason given by windows", function)
}

func shutdownDLLImplementation() error {
	// SeShutdownPrivilege
	return winio.RunWithPrivilege("SeShutdownPrivilege", func() error {
		var mod = syscall.NewLazyDLL("Advapi32.dll")
		var proc = mod.NewProc("InitiateSystemShutdownW")

		// DLL API : public static extern bool InitiateSystemShutdown(string lpMachineName, string lpMessage, int dwTimeout, bool bForceAppsClosed, bool bRebootAfterShutdown);
		// ex. : uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Done Title"))),

		ret, _, lastErr := proc.Call(
			uintptr(0), // lpMachineName
			uintptr(0), // lpMessage
			uintptr(0), // dwTimeout
			uintptr(1), // bForceAppsClosed
			uintptr(0)) // bRebootAfterShutdown

		// The result is a BOOL (= 32 bits), 0 = failure
		if uint32(ret) == 0 {
			return dllError("InitiateSystemShutdownW", lastErr)
		}
		return nil
	})
}

func readMachineId() (string, error) {
	// WOW64_64KEY : the value does not exist in what a 32-bit program sees by default
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, _, err := key.GetStringValue("MachineGuid")
	return value, err
}

func readOsName() (string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", err
	}
	defer key.Close()
	productName, _, err := key.GetStringValue("ProductName")
	if err != nil {
		return "", err
	}
	build, _, err := key.GetStringValue("CurrentBuildNumber")
	return windowsName(productName, build), err
}

// releaseConsole ends the conhost.exe process that windows starts with each console program, as it uses more memory than the daemon.
// Only in session 0 (services, tasks of the SYSTEM user), where nobody sees the console, and only if no other program uses it :
// a shell opened through SSH is in session 0 too.
// NSSM creates the console itself, and only leaves it once the daemon is started : hence the attempts, in the background.
// With force (--release-console), the console is released immediately, whatever the session and the other programs using it are
func releaseConsole(force bool) {
	if force {
		if consoleProcessCount() > 0 {
			freeConsoleAndLog("as requested by --release-console")
		}
		return
	}
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil || session != 0 {
		return
	}
	go func() {
		for deadline := time.Now().Add(consoleReleaseTimeout); time.Now().Before(deadline); time.Sleep(consoleReleaseInterval) {
			switch consoleProcessCount() {
			case 0: // no console
				return
			case 1:
				freeConsoleAndLog("as nobody can see it")
				return
			}
		}
	}()
}

func freeConsoleAndLog(reason string) {
	if err := freeConsole(); err != nil {
		logger.Warningf("Can't release the console : %v", err)
	} else {
		logger.Infof("Console released, %s", reason)
	}
}

// consoleProcessCount returns the number of processes using the console of the daemon, itself included, or 0 without any console
func consoleProcessCount() int {
	var pids [2]uint32
	// Returns the real number of processes, even if there are too many of them for pids
	count, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return int(uint32(count))
}

// freeConsole keeps the outputs redirected to a file. The other ones are closed first, through their os.File : later logs are then ignored,
// whereas windows could give the same handle to another file or socket, in which they would be written
func freeConsole() error {
	null, err := windows.Open(os.DevNull, windows.O_RDWR, 0)
	if err != nil {
		return err
	}
	for _, output := range []struct {
		id   uint32
		file *os.File
	}{
		{windows.STD_INPUT_HANDLE, os.Stdin},
		{windows.STD_OUTPUT_HANDLE, os.Stdout},
		{windows.STD_ERROR_HANDLE, os.Stderr},
	} {
		handle, err := windows.GetStdHandle(output.id)
		var mode uint32
		if err != nil || windows.GetConsoleMode(handle, &mode) != nil {
			continue // not a console
		}
		// Still used by the go runtime, to write a panic
		if err := windows.SetStdHandle(output.id, null); err != nil {
			return err
		}
		_ = output.file.Close()
	}
	if ret, _, lastErr := procFreeConsole.Call(); uint32(ret) == 0 {
		return dllError("FreeConsole", lastErr)
	}
	return nil
}
