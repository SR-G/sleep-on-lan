package main

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Runner executes a command (platform code, replaced by a fake in tests)
type Runner interface {
	Run(command CommandConfiguration) error
}

// platformRunner is the real Runner, relying on the ExecuteCommand of the current operating system
type platformRunner struct{}

func (platformRunner) Run(command CommandConfiguration) error { return ExecuteCommand(command) }

// Daemon owns the listeners and the execution of the commands. The configuration must not be changed once the daemon is running
type Daemon struct {
	conf   Configuration
	runner Runner

	inProgress sync.Map // indexes (in conf.Commands) of the commands that are waiting for their delay, or running
}

func NewDaemon(conf Configuration, runner Runner) *Daemon {
	return &Daemon{conf: conf, runner: runner}
}

// Run starts the listeners and blocks until ctx is cancelled or /quit is called (nil is then returned),
// or until a listener fails while ExitIfAnyPortIsAlreadyUsed is set (its error is then returned).
// Listeners are stopped on return. Commands still waiting for their delay are dropped, those already running are not interrupted.
func (d *Daemon) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var listeners sync.WaitGroup
	failures := make(chan error, len(d.conf.listenersConfiguration))
	for _, listener := range d.conf.listenersConfiguration {
		if !listener.active {
			continue
		}
		listeners.Go(func() {
			err := d.listen(ctx, cancel, listener)
			if err == nil || ctx.Err() != nil {
				return
			}
			err = fmt.Errorf("%s listener on port [%d] : %w", listener.nature, listener.port, err)
			if d.conf.ExitIfAnyPortIsAlreadyUsed {
				failures <- err
			} else {
				logger.Errorf("Listener not available (program will however continue), %s", colorer.Red(err.Error()))
			}
		})
	}

	var err error
	select {
	case <-ctx.Done():
	case err = <-failures:
	}
	logger.Infof("Stopping daemon ...")
	cancel()
	listeners.Wait()
	return err
}

// listen blocks until ctx is cancelled (nil is then returned) or until the listener fails. quit stops the whole daemon
func (d *Daemon) listen(ctx context.Context, quit func(), listener ListenerConfiguration) error {
	switch listener.nature {
	case LISTENER_UDP:
		return d.listenUDP(ctx, listener.port)
	case LISTENER_HTTP:
		return d.listenHTTP(ctx, quit, listener.port)
	}
	return fmt.Errorf("unknown listener type")
}

// Trigger starts the first command having this operation name, after DelayBeforeCommands (if active).
// It never blocks, and returns false if nothing has been started
func (d *Daemon) Trigger(ctx context.Context, operation string) bool {
	var delay time.Duration
	if d.conf.DelayBeforeCommands.Active {
		delay = d.conf.DelayBeforeCommands.Delay.Duration
	}
	for idx, command := range d.conf.Commands {
		if command.Operation == operation {
			return d.start(ctx, idx, delay)
		}
	}
	logger.Warningf("No command found for operation [%s]", colorer.Yellow(operation))
	return false
}

// TriggerDefault is the same as Trigger, for the default command and with the delay of AvoidDualUDPSending (if active).
// The default command is not searched by name, as names may be empty or duplicated
func (d *Daemon) TriggerDefault(ctx context.Context) bool {
	var delay time.Duration
	if d.conf.AvoidDualUDPSending.Active {
		delay = d.conf.AvoidDualUDPSending.Delay.Duration
	}
	for idx, command := range d.conf.Commands {
		if command.IsDefault {
			return d.start(ctx, idx, delay)
		}
	}
	logger.Warningf("No default command found")
	return false
}

// start executes a command in the background, unless the same one is already waiting or running
func (d *Daemon) start(ctx context.Context, idx int, delay time.Duration) bool {
	command := d.conf.Commands[idx]
	if _, alreadyInProgress := d.inProgress.LoadOrStore(idx, true); alreadyInProgress {
		logger.Infof("Operation [%s] is already awaiting or running, ignoring this trigger", colorer.Yellow(command.Operation))
		return false
	}

	logger.Infof("Executing [%s], default [%s], with preliminary delay of [%s]", colorer.Green(command.Operation), colorer.Green(strconv.FormatBool(command.IsDefault)), colorer.Green(delay))
	go func() {
		defer d.inProgress.Delete(idx)
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		if ctx.Err() != nil {
			logger.Infof("Operation [%s] not executed, as the daemon is stopping", colorer.Yellow(command.Operation))
			return
		}
		if err := d.runner.Run(command); err != nil {
			logger.Errorf("Can't execute command for operation [%s] : %v", colorer.Red(command.Operation), err)
		} else {
			logger.Infof("Command correctly executed")
		}
	}()
	return true
}
