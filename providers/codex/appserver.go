package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
)

// AppServer represents a persistent Codex app-server process.
type AppServer interface {
	// Start launches the app-server process.
	Start(ctx context.Context) error

	// Stop gracefully terminates the process.
	Stop() error

	// Initialize sends the initialize RPC to the server.
	Initialize(ctx context.Context) error

	// StartThread creates a new conversation thread.
	StartThread(ctx context.Context) (string, error)

	// StartTurn begins a new turn in the conversation.
	StartTurn(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error

	// Notifications returns the channel for receiving streaming notifications.
	Notifications() <-chan *jsonrpc.Notification

	// IsRunning returns true if the process is currently running.
	IsRunning() bool

	// Client returns the JSON-RPC client.
	Client() *jsonrpc.Client
}

// appServerConfig contains configuration for the app-server.
type appServerConfig struct {
	model        string
	systemPrompt string
	workDir      string
	temperature  *float64
}

type appServerConfigKey struct {
	model        string
	systemPrompt string
	temperature  float64
	hasTemp      bool
}

func (c *appServerConfig) key() appServerConfigKey {
	k := appServerConfigKey{
		model:        c.model,
		systemPrompt: c.systemPrompt,
	}
	if c.temperature != nil {
		k.temperature = *c.temperature
		k.hasTemp = true
	}
	return k
}

// AppServerProcess manages a persistent codex app-server subprocess.
type AppServerProcess struct {
	mu sync.Mutex

	config      *appServerConfig
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      io.ReadCloser
	stderr      io.ReadCloser
	client      *jsonrpc.Client
	running     bool
	initialized bool
	threadID    string
}

var _ AppServer = &AppServerProcess{}

// NewAppServerProcess creates a new app-server process.
func NewAppServerProcess(cfg *appServerConfig) *AppServerProcess {
	return &AppServerProcess{
		config: cfg,
	}
}

// Start launches the codex app-server process.
func (p *AppServerProcess) Start(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.running {
		return fmt.Errorf("process already running")
	}

	p.cmd = exec.CommandContext(ctx, "codex", "app-server")

	if p.config.workDir != "" {
		p.cmd.Dir = p.config.workDir
	}

	var err error
	p.stdin, err = p.cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdin pipe: %w", err)
	}

	p.stdout, err = p.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	p.stderr, err = p.cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := p.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start codex app-server: %w", err)
	}

	p.client = jsonrpc.NewClient(p.stdout, p.stdin)
	p.running = true
	return nil
}

// Initialize sends the initialize RPC to the server.
func (p *AppServerProcess) Initialize(ctx context.Context) error {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return fmt.Errorf("process not running")
	}
	if p.initialized {
		p.mu.Unlock()
		return nil
	}
	client := p.client
	p.mu.Unlock()

	params := jsonrpc.InitializeParams{
		ClientInfo: jsonrpc.ClientInfo{
			Name:    "any-llm-go",
			Version: "1.0",
		},
	}

	result, err := client.Call(ctx, "initialize", params)
	if err != nil {
		return fmt.Errorf("initialize RPC failed: %w", err)
	}

	var initResult jsonrpc.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		return fmt.Errorf("failed to parse initialize result: %w", err)
	}

	p.mu.Lock()
	p.initialized = true
	p.mu.Unlock()

	return nil
}

// StartThread creates a new conversation thread.
func (p *AppServerProcess) StartThread(ctx context.Context) (string, error) {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return "", fmt.Errorf("process not running")
	}
	client := p.client
	p.mu.Unlock()

	result, err := client.Call(ctx, "thread/start", jsonrpc.ThreadStartParams{})
	if err != nil {
		return "", fmt.Errorf("thread/start RPC failed: %w", err)
	}

	var threadResult jsonrpc.ThreadStartResult
	if err := json.Unmarshal(result, &threadResult); err != nil {
		return "", fmt.Errorf("failed to parse thread/start result: %w", err)
	}

	p.mu.Lock()
	p.threadID = threadResult.Thread.ID
	p.mu.Unlock()

	return threadResult.Thread.ID, nil
}

// StartTurn begins a new turn in the conversation.
func (p *AppServerProcess) StartTurn(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return fmt.Errorf("process not running")
	}
	client := p.client
	p.mu.Unlock()

	params := jsonrpc.TurnStartParams{
		ThreadID:       threadID,
		Input:          input,
		ApprovalPolicy: policy,
	}

	_, err := client.Call(ctx, "turn/start", params)
	if err != nil {
		return fmt.Errorf("turn/start RPC failed: %w", err)
	}

	return nil
}

// Notifications returns the channel for receiving streaming notifications.
func (p *AppServerProcess) Notifications() <-chan *jsonrpc.Notification {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.client == nil {
		ch := make(chan *jsonrpc.Notification)
		close(ch)
		return ch
	}

	return p.client.Notifications()
}

// Stop gracefully terminates the process.
func (p *AppServerProcess) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.running {
		return nil
	}

	if p.client != nil {
		p.client.Close()
	}

	if p.stdin != nil {
		p.stdin.Close()
	}

	if p.cmd != nil && p.cmd.Process != nil {
		p.cmd.Process.Signal(os.Interrupt)
	}

	p.running = false
	p.initialized = false
	return nil
}

// IsRunning returns true if the process is currently running.
func (p *AppServerProcess) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Client returns the JSON-RPC client.
func (p *AppServerProcess) Client() *jsonrpc.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.client
}
