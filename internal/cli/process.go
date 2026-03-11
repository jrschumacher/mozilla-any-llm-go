// Package cli provides shared utilities for CLI-based LLM providers.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Process represents a CLI subprocess.
// It provides methods to communicate with a CLI tool via stdin/stdout.
type Process interface {
	// Start launches the CLI process.
	Start(ctx context.Context) error

	// Stop gracefully terminates the CLI process.
	Stop() error

	// Stdin returns a writer for sending input to the CLI.
	Stdin() io.Writer

	// Stdout returns a reader for receiving output from the CLI.
	Stdout() io.Reader

	// Stderr returns a reader for error output from the CLI.
	Stderr() io.Reader

	// Wait blocks until the process exits.
	Wait() error

	// IsRunning returns true if the process is currently running.
	IsRunning() bool

	// SessionID returns the session ID from the CLI initialization.
	SessionID() string

	// SetSessionID sets the session ID.
	SetSessionID(id string)
}

// ProcessOption configures a CLIProcess.
type ProcessOption func(*CLIProcess)

// WithWorkDir sets the working directory for the process.
func WithWorkDir(dir string) ProcessOption {
	return func(p *CLIProcess) {
		p.workDir = dir
	}
}

// WithEnv sets additional environment variables for the process.
func WithEnv(env []string) ProcessOption {
	return func(p *CLIProcess) {
		p.env = env
	}
}

// CLIProcess is a generic implementation of Process that spawns a CLI command.
type CLIProcess struct {
	mu sync.Mutex

	command string
	args    []string
	workDir string
	env     []string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser

	running   bool
	sessionID string

	tempDir  string
	waitDone chan struct{}
	waitErr  error
}

var _ Process = &CLIProcess{}

// NewCLIProcess creates a new CLI process with the given command and arguments.
func NewCLIProcess(command string, args []string, opts ...ProcessOption) *CLIProcess {
	p := &CLIProcess{
		command: command,
		args:    args,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Start implements Process.Start.
func (p *CLIProcess) Start(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.running {
		return fmt.Errorf("process already running")
	}

	p.cleanupStateLocked()
	p.waitErr = nil

	workDir := p.workDir
	if workDir == "" {
		tempDir, err := os.MkdirTemp("", "cli-provider-*")
		if err != nil {
			return fmt.Errorf("failed to create sandbox directory: %w", err)
		}
		p.tempDir = tempDir
		workDir = tempDir
	}

	p.cmd = exec.CommandContext(ctx, p.command, p.args...)
	p.cmd.Dir = workDir

	if len(p.env) > 0 {
		p.cmd.Env = p.env
	}

	var err error
	p.stdin, err = p.cmd.StdinPipe()
	if err != nil {
		p.cleanupOnStartError()
		return fmt.Errorf("failed to create stdin pipe: %w", err)
	}

	p.stdout, err = p.cmd.StdoutPipe()
	if err != nil {
		p.cleanupOnStartError()
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	p.stderr, err = p.cmd.StderrPipe()
	if err != nil {
		p.cleanupOnStartError()
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := p.cmd.Start(); err != nil {
		p.cleanupOnStartError()
		return fmt.Errorf("failed to start %s: %w", p.command, err)
	}

	p.waitDone = make(chan struct{})
	go func() {
		err := p.cmd.Wait()
		p.mu.Lock()
		p.waitErr = err
		if p.running && p.waitDone != nil {
			p.running = false
		}
		p.mu.Unlock()
		close(p.waitDone)
	}()

	p.running = true
	return nil
}

func (p *CLIProcess) cleanupStateLocked() {
	if p.stdin != nil {
		_ = p.stdin.Close()
		p.stdin = nil
	}
	if p.stdout != nil {
		_ = p.stdout.Close()
		p.stdout = nil
	}
	if p.stderr != nil {
		_ = p.stderr.Close()
		p.stderr = nil
	}
	p.cmd = nil
	p.waitDone = nil
	p.waitErr = nil
}

func (p *CLIProcess) cleanupOnStartError() {
	if p.stdin != nil {
		_ = p.stdin.Close()
		p.stdin = nil
	}
	if p.stdout != nil {
		_ = p.stdout.Close()
		p.stdout = nil
	}
	if p.stderr != nil {
		_ = p.stderr.Close()
		p.stderr = nil
	}
	if p.tempDir != "" {
		_ = os.RemoveAll(p.tempDir)
		p.tempDir = ""
	}
	p.cmd = nil
	p.waitErr = nil
}

// Stop implements Process.Stop.
func (p *CLIProcess) Stop() error {
	p.mu.Lock()

	if !p.running {
		tempDir := p.tempDir
		p.tempDir = ""
		p.mu.Unlock()
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
		return nil
	}

	var firstErr error

	if p.stdin != nil {
		if err := p.stdin.Close(); err != nil && firstErr == nil &&
			!errors.Is(err, os.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
			firstErr = fmt.Errorf("failed to close stdin: %w", err)
		}
		p.stdin = nil
	}

	waitDone := p.waitDone
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(os.Interrupt)
	}

	p.running = false
	p.mu.Unlock()

	if waitDone != nil {
		select {
		case <-waitDone:
		case <-time.After(5 * time.Second):
			p.mu.Lock()
			if p.cmd != nil && p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			p.mu.Unlock()
			<-waitDone
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.stdout != nil {
		if err := p.stdout.Close(); err != nil && firstErr == nil &&
			!errors.Is(err, os.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
			firstErr = fmt.Errorf("failed to close stdout: %w", err)
		}
		p.stdout = nil
	}

	if p.stderr != nil {
		if err := p.stderr.Close(); err != nil && firstErr == nil &&
			!errors.Is(err, os.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
			firstErr = fmt.Errorf("failed to close stderr: %w", err)
		}
		p.stderr = nil
	}

	if p.tempDir != "" {
		if err := os.RemoveAll(p.tempDir); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("failed to remove sandbox directory: %w", err)
		}
		p.tempDir = ""
	}

	p.cmd = nil
	p.waitDone = nil
	p.waitErr = nil
	return firstErr
}

// Stdin implements Process.Stdin.
func (p *CLIProcess) Stdin() io.Writer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running {
		return nil
	}
	return p.stdin
}

// Stdout implements Process.Stdout.
func (p *CLIProcess) Stdout() io.Reader {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running {
		return nil
	}
	return p.stdout
}

// Stderr implements Process.Stderr.
func (p *CLIProcess) Stderr() io.Reader {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running {
		return nil
	}
	return p.stderr
}

// Wait implements Process.Wait.
func (p *CLIProcess) Wait() error {
	p.mu.Lock()
	waitDone := p.waitDone
	p.mu.Unlock()

	if waitDone == nil {
		return nil
	}
	<-waitDone

	p.mu.Lock()
	err := p.waitErr
	p.mu.Unlock()
	return err
}

// IsRunning implements Process.IsRunning.
func (p *CLIProcess) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// SessionID implements Process.SessionID.
func (p *CLIProcess) SessionID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessionID
}

// SetSessionID implements Process.SetSessionID.
func (p *CLIProcess) SetSessionID(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sessionID = id
}
