package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Runner executes a command (platform code, replaced by a fake in tests)
type Runner interface {
	Run(command CommandConfiguration) error
}

// platformRunner is the real Runner, relying on the ExecuteCommand of the current operating system
type platformRunner struct{}

func (platformRunner) Run(command CommandConfiguration) error { return ExecuteCommand(command) }

const (
	OPERATION_STATUS_RUNNING = "running"
	OPERATION_STATUS_SUCCESS = "success"
	OPERATION_STATUS_FAILURE = "failure"
)

const (
	MAX_REQUESTED_DELAY = 24 * time.Hour

	// While a requested delay is running, or the daemon is announced, the clock is checked at this period in order to detect that the host was suspended
	RESUME_CHECK_PERIOD = 10 * time.Second
	// Longer than any reasonable scheduling delay between two checks
	RESUME_THRESHOLD = time.Minute
)

var errHostResumed = errors.New("the computer was suspended in the meantime")

// execution is a command that is waiting for its delay, or running
type execution struct {
	origin    Origin
	due       time.Time
	requested bool // the delay was explicitly requested, and is not one of the configuration
	running   bool
	cancel    context.CancelFunc // only has an effect while waiting
}

// LastOperation is the most recently started command. The error is only available in the logs, as it may contain the output of the command
type LastOperation struct {
	Operation string
	Time      time.Time // start of the command
	Status    string
	Origin    Origin
}

// PendingOperation is a command waiting for a requested delay
type PendingOperation struct {
	Operation string
	Due       time.Time
	Origin    Origin
}

// Daemon owns the listeners and the execution of the commands. The configuration must not be changed once the daemon is running
type Daemon struct {
	conf     Configuration
	runner   Runner
	identity Identity
	now      func() time.Time // wall clock (see wallClock), replaced in tests

	announced atomic.Bool // only one HTTP listener is announced

	// Set by Run before the listeners are started, only if there is an HTTPS one
	certificate    *certificateSource // nil if not available
	certificateErr error

	httpsStarting sync.WaitGroup // HTTPS listeners whose port is not open yet, and that have not failed either
	httpsPort     atomic.Int32   // of the first HTTPS listener whose port is open, 0 if there is none

	mutex      sync.Mutex         // protects what follows
	executions map[int]*execution // by index in conf.Commands
	last       *LastOperation     // nil until a command has been started
}

func NewDaemon(conf Configuration, runner Runner) *Daemon {
	return &Daemon{conf: conf, runner: runner, identity: localIdentity(conf.Id), now: wallClock, executions: make(map[int]*execution)}
}

// wallClock returns the current time without its monotonic part, which may not progress while the host is suspended
func wallClock() time.Time { return time.Now().Round(0) }

// hasResumed tells if the host was suspended between two consecutive checks, made every RESUME_CHECK_PERIOD at most
func hasResumed(previous, now time.Time) bool { return now.Sub(previous) > RESUME_THRESHOLD }

// Run starts the listeners and blocks until ctx is cancelled or /quit is called (nil is then returned),
// or until a listener fails while ExitIfAnyPortIsAlreadyUsed is set (its error is then returned).
// Listeners are stopped on return. Commands still waiting for their delay are dropped, those already running are not interrupted.
func (d *Daemon) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	logger.Infof("Identifier of this host is [%s], its name is [%s]", colorer.Green(d.identity.Id), colorer.Green(d.identity.Hostname))

	_, hasHTTP := d.conf.findListener(LISTENER_HTTP)
	_, hasHTTPS := d.conf.findListener(LISTENER_HTTPS)
	if hasHTTPS {
		// Before all listeners, as the certificate is described in the announcement made by the HTTP one
		d.certificate, d.certificateErr = loadCertificate(d.conf, d.identity)
		if d.certificate != nil && d.certificate.fingerprint != "" {
			logger.Infof("HTTPS uses a self-signed authority, its SHA-256 fingerprint is [%s]", colorer.Green(d.certificate.fingerprint))
		}
	}

	// Before all listeners too, as the announcement waits for the HTTPS ones
	for _, listener := range d.conf.listenersConfiguration {
		if listener.active && listener.nature == LISTENER_HTTPS {
			d.httpsStarting.Add(1)
		}
	}

	// Shared by all HTTP and HTTPS listeners, as they serve the same routes
	var handler http.Handler
	if hasHTTP || hasHTTPS {
		handler = d.newHTTPHandler(ctx, cancel)
	}

	var listeners sync.WaitGroup
	failures := make(chan error, len(d.conf.listenersConfiguration))
	for _, listener := range d.conf.listenersConfiguration {
		if !listener.active {
			continue
		}
		listeners.Go(func() {
			err := d.listen(ctx, handler, listener)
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

// listen blocks until ctx is cancelled (nil is then returned) or until the listener fails. handler is only used by HTTP and HTTPS
func (d *Daemon) listen(ctx context.Context, handler http.Handler, listener ListenerConfiguration) error {
	switch listener.nature {
	case LISTENER_UDP:
		return d.listenUDP(ctx, listener.port)
	case LISTENER_HTTP:
		return d.listenHTTP(ctx, handler, listener.port, nil, d.announce)
	case LISTENER_HTTPS:
		started := sync.OnceFunc(d.httpsStarting.Done)
		defer started() // if it has failed
		if d.certificateErr != nil {
			return fmt.Errorf("no TLS certificate : %w", d.certificateErr)
		}
		return d.listenHTTP(ctx, handler, listener.port, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: d.certificate.get}, func(_ context.Context, port int) {
			d.httpsPort.CompareAndSwap(0, int32(port))
			started()
		})
	}
	return fmt.Errorf("unknown listener type")
}

// Trigger starts the first command having this operation name, after DelayBeforeCommands (if active).
// It never blocks, and returns false if nothing has been started
func (d *Daemon) Trigger(ctx context.Context, origin Origin, operation string) bool {
	return d.TriggerAfter(ctx, origin, operation, 0)
}

// TriggerAfter is the same as Trigger, with a requested delay. DelayBeforeCommands remains the minimum
func (d *Daemon) TriggerAfter(ctx context.Context, origin Origin, operation string, requestedDelay time.Duration) bool {
	var delay time.Duration
	if d.conf.DelayBeforeCommands.Active {
		delay = d.conf.DelayBeforeCommands.Delay.Duration
	}
	for idx, command := range d.conf.Commands {
		if command.Operation == operation {
			return d.start(ctx, origin, idx, max(delay, requestedDelay), requestedDelay > delay)
		}
	}
	logger.Warningf("No command found for operation [%s]", colorer.Yellow(operation))
	return false
}

// TriggerDefault is the same as Trigger, for the default command and with the delay of AvoidDualUDPSending (if active).
// The default command is not searched by name, as names may be empty or duplicated
func (d *Daemon) TriggerDefault(ctx context.Context, origin Origin) bool {
	var delay time.Duration
	if d.conf.AvoidDualUDPSending.Active {
		delay = d.conf.AvoidDualUDPSending.Delay.Duration
	}
	for idx, command := range d.conf.Commands {
		if command.IsDefault {
			return d.start(ctx, origin, idx, delay, false)
		}
	}
	logger.Warningf("No default command found")
	return false
}

// CancelPending drops all the commands that are still waiting for their delay, and returns false if there was none
func (d *Daemon) CancelPending() bool {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	cancelled := false
	for idx, current := range d.executions {
		if !current.running {
			current.cancel()
			delete(d.executions, idx)
			cancelled = true
		}
	}
	return cancelled
}

// Pending lists the commands waiting for a requested delay, the first ones to be executed coming first
func (d *Daemon) Pending() []PendingOperation {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	var pending []PendingOperation
	for idx, current := range d.executions {
		if current.requested && !current.running {
			pending = append(pending, PendingOperation{Operation: d.conf.Commands[idx].Operation, Due: current.due, Origin: current.origin})
		}
	}
	slices.SortFunc(pending, func(a, b PendingOperation) int { return a.Due.Compare(b.Due) })
	return pending
}

// Last returns the most recently started command, or nil if there is none
func (d *Daemon) Last() *LastOperation {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if d.last == nil {
		return nil
	}
	last := *d.last
	return &last
}

// start executes a command in the background, unless the same one is already waiting or running.
// A command waiting for a requested delay is however replaced, as it would otherwise block all other triggers for a long time
func (d *Daemon) start(ctx context.Context, origin Origin, idx int, delay time.Duration, requested bool) bool {
	command := d.conf.Commands[idx]
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if current := d.executions[idx]; current != nil {
		if current.running || !current.requested {
			logger.Infof("Operation [%s] is already awaiting or running, ignoring this trigger (%s)", colorer.Yellow(command.Operation), origin)
			return false
		}
		logger.Infof("Operation [%s] was planned at [%s], it is replaced by this trigger (%s)", colorer.Yellow(command.Operation), current.due.Format(time.RFC3339), origin)
		current.cancel()
	}

	logger.Infof("Executing [%s], triggered by [%s], default [%s], with preliminary delay of [%s]", colorer.Green(command.Operation), colorer.Green(origin), colorer.Green(strconv.FormatBool(command.IsDefault)), colorer.Green(delay))
	waitCtx, cancel := context.WithCancel(ctx)
	current := &execution{origin: origin, due: d.now().Add(delay), requested: requested, cancel: cancel}
	d.executions[idx] = current
	go func() {
		defer cancel()
		var err error
		if requested {
			err = d.waitUntil(waitCtx, current.due)
		} else {
			err = wait(waitCtx, delay)
		}
		last := d.markRunning(waitCtx, idx, current, err)
		if last == nil {
			if ctx.Err() != nil {
				err = errors.New("the daemon is stopping")
			} else if err == nil || errors.Is(err, context.Canceled) {
				err = errors.New("it was cancelled or replaced")
			}
			logger.Infof("Operation [%s] not executed : %v", colorer.Yellow(command.Operation), err)
			return
		}
		err = d.runner.Run(command)
		d.markEnded(idx, last, err)
		if err != nil {
			logger.Errorf("Can't execute command for operation [%s] : %v", colorer.Red(command.Operation), err)
		} else {
			logger.Infof("Command correctly executed")
		}
	}()
	return true
}

// markRunning is called once the delay has ended. It returns nil if the command must not be executed (cancelled, or waitErr is set).
// The check and the change of state are done together : from then on, the command can no longer be cancelled or replaced
func (d *Daemon) markRunning(waitCtx context.Context, idx int, current *execution, waitErr error) *LastOperation {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if waitErr != nil || waitCtx.Err() != nil {
		// Another execution may already have taken its place
		if d.executions[idx] == current {
			delete(d.executions, idx)
		}
		return nil
	}
	current.running = true
	d.last = &LastOperation{Operation: d.conf.Commands[idx].Operation, Time: d.now(), Status: OPERATION_STATUS_RUNNING, Origin: current.origin}
	return d.last
}

func (d *Daemon) markEnded(idx int, last *LastOperation, err error) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	delete(d.executions, idx)
	last.Status = OPERATION_STATUS_SUCCESS
	if err != nil {
		last.Status = OPERATION_STATUS_FAILURE
	}
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// waitUntil fails if the host was suspended before the due time : a computer woken up in the morning must not go back to sleep
// because of a request made the evening before
func (d *Daemon) waitUntil(ctx context.Context, due time.Time) error {
	previous := d.now()
	for {
		if err := wait(ctx, min(max(due.Sub(previous), 0), RESUME_CHECK_PERIOD)); err != nil {
			return err
		}
		now := d.now()
		if hasResumed(previous, now) {
			return errHostResumed
		}
		if !now.Before(due) {
			return nil
		}
		previous = now
	}
}
