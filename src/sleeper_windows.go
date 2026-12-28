package main

import (
	"fmt"
	"syscall"

	winio "github.com/Microsoft/go-winio"
)

func (conf *Configuration) RegisterDefaultCommand() {
	defaultSleepCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SLEEP, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: true}
	defaultHibernateCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_HIBERNATE, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: false}
	defaultShutdownCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SHUTDOWN, CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: false}
	conf.Commands = []CommandConfiguration{defaultSleepCommand, defaultHibernateCommand, defaultShutdownCommand}
}

func RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename {
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	return possibleConfigurationFileNames
}

func ExecuteCommand(Command CommandConfiguration) {
	switch Command.CommandType {
	case COMMAND_TYPE_INTERNAL_DLL:
		logger.Infof("Executing operation [" + Command.Operation + "], type[" + Command.CommandType + "]")
		switch Command.Operation {
		case DEFAULT_COMMAND_SLEEP:
			sleepDLLImplementation(0)
		case DEFAULT_COMMAND_HIBERNATE:
			sleepDLLImplementation(1)
		case DEFAULT_COMMAND_SHUTDOWN:
			shutdownDLLImplementation()
		}
	case COMMAND_TYPE_EXTERNAL:
		logger.Infof("Executing operation [" + Command.Operation + "], type [" + Command.CommandType + "], command [" + Command.Command + "]")
		sleepCommandLineImplementation(Command.Command)
	default:
		logger.Infof("Unknown command type [" + Command.CommandType + "]")
	}
}

func sleepCommandLineImplementation(cmd string) {
	if cmd == "" {
		cmd = "C:\\Windows\\System32\\rundll32.exe powrprof.dll,SetSuspendState 0,1,1"
	}
	logger.Infof("Sleep implementation [windows], sleep command is [%s]", cmd)
	_, output, err := Execute(cmd)
	if err != nil {
		logger.Errorf("Can't execute command [%s], output is : %s, error is : %v", cmd, output, err)
	} else {
		logger.Infof("Command correctly executed")
	}
}

func sleepDLLImplementation(state int) {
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
		logger.Errorf("Can't execute command : %v", dllError("SetSuspendState", lastErr))
	} else {
		logger.Infof("Command correctly executed")
	}
}

// dllError describes a failed DLL call. lastErr is the last error returned by Call(), which is never nil, even if windows gave no reason
func dllError(function string, lastErr error) error {
	if errno, ok := lastErr.(syscall.Errno); ok && errno != 0 {
		return fmt.Errorf("%s failed : %w (error code %d)", function, errno, uint32(errno))
	}
	return fmt.Errorf("%s failed, without any reason given by windows", function)
}

func shutdownDLLImplementation() {
	// SeShutdownPrivilege
	err := winio.RunWithPrivilege("SeShutdownPrivilege", func() error {
		var mod = syscall.NewLazyDLL("Advapi32.dll")
		var proc = mod.NewProc("InitiateSystemShutdownW")

		// DLL API : public static extern bool InitiateSystemShutdown(string lpMachineName, string lpMessage, int dwTimeout, bool bForceAppsClosed, bool bRebootAfterShutdown);
		// ex. : uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Done Title"))),

		// var a [1]byte
		// a[0] = byte(0)
		// addrPtr := unsafe.Pointer(&a)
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
	if err != nil {
		logger.Errorf("Can't execute command : %v", err)
	} else {
		logger.Infof("Command correctly executed")
	}
}
