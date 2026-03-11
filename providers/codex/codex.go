package codex

import (
	"context"
	"fmt"
	"sync"

	"github.com/mozilla-ai/any-llm-go/config"
	"github.com/mozilla-ai/any-llm-go/internal/cli"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
)

const (
	providerName = "codex"
)

// Extra config keys for provider-specific options.
const (
	ExtraKeyWorkDir          = "work_dir"
	ExtraKeySandboxMode      = "sandbox_mode"
	ExtraKeySkipGitRepoCheck = "skip_git_repo_check"
	ExtraKeyNetworkAccess    = "network_access"
	ExtraKeyWebSearch        = "web_search"
)

// Ensure Provider implements the required interfaces.
var (
	_ providers.CapabilityProvider = (*Provider)(nil)
	_ providers.Provider           = (*Provider)(nil)
)

// ProviderOption configures the provider.
type ProviderOption func(*Provider)

// WithAppServer sets a custom app-server process (useful for testing).
func WithAppServer(proc AppServer) ProviderOption {
	return func(p *Provider) {
		p.proc = proc
	}
}

// WithCostMonitor sets a cost monitor for tracking and limiting token usage.
func WithCostMonitor(monitor *CostMonitor) ProviderOption {
	return func(p *Provider) {
		p.costMonitor = monitor
	}
}

// WithRetryPolicy sets a custom retry policy for handling transient failures.
func WithRetryPolicy(policy *RetryPolicy) ProviderOption {
	return func(p *Provider) {
		p.retryPolicy = policy
	}
}

// Provider implements the providers.Provider interface for Codex CLI.
type Provider struct {
	mu sync.Mutex

	config      *config.Config
	proc        AppServer
	cachedKey   appServerConfigKey
	costMonitor *CostMonitor
	retryPolicy *RetryPolicy
}

// New creates a new Codex provider.
func New(opts ...config.Option) (*Provider, error) {
	cfg, err := config.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("invalid options: %w", err)
	}

	return &Provider{
		config: cfg,
	}, nil
}

// NewWithOptions creates a new Codex provider with provider-specific options.
func NewWithOptions(configOpts []config.Option, providerOpts ...ProviderOption) (*Provider, error) {
	p, err := New(configOpts...)
	if err != nil {
		return nil, err
	}

	for _, opt := range providerOpts {
		opt(p)
	}

	return p, nil
}

// Name returns the provider name.
func (p *Provider) Name() string {
	return providerName
}

// Capabilities returns the provider's capabilities.
func (p *Provider) Capabilities() providers.Capabilities {
	return providers.Capabilities{
		Completion:          true,
		CompletionStreaming:  true,
		CompletionTools:     true,
		CompletionReasoning: true,
	}
}

// Completion performs a chat completion request via the Codex app-server.
func (p *Provider) Completion(
	ctx context.Context,
	params providers.CompletionParams,
) (*providers.ChatCompletion, error) {
	systemPrompt, remaining := cli.ExtractSystemPrompt(params.Messages, "\n\n")
	userPrompt := buildPrompt(remaining)

	if err := p.ensureProcess(ctx, params, systemPrompt); err != nil {
		return nil, err
	}

	p.mu.Lock()
	proc := p.proc
	p.mu.Unlock()

	threadID, err := proc.StartThread(ctx)
	if err != nil {
		return nil, WrapError(fmt.Errorf("failed to start thread: %w", err))
	}

	input := []jsonrpc.Input{{Type: "text", Text: userPrompt}}

	if err := proc.StartTurn(ctx, threadID, input, jsonrpc.ApprovalNever); err != nil {
		return nil, WrapError(fmt.Errorf("failed to start turn: %w", err))
	}

	// Collect response from notifications.
	var content string
	var reasoning string
	var usage *providers.Usage
	notifications := proc.Notifications()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()

		case notif, ok := <-notifications:
			if !ok {
				return nil, fmt.Errorf("notification channel closed unexpectedly")
			}

			state := newCodexStreamState(params.Model)
			result := decodeNotification(notif, state)
			if result == nil {
				continue
			}

			if result.err != nil {
				return nil, WrapError(result.err)
			}

			if result.textDelta != "" {
				content += result.textDelta
			}
			if result.reasoningDelta != "" {
				reasoning += result.reasoningDelta
			}

			if result.finished {
				if result.chunk != nil && result.chunk.Usage != nil {
					usage = result.chunk.Usage
				}

				if p.costMonitor != nil && usage != nil {
					if err := p.costMonitor.TrackUsage(usage); err != nil {
						return nil, err
					}
				}

				return buildCompletionFromNotifications(threadID, params.Model, content, reasoning, usage), nil
			}
		}
	}
}

// CompletionStream performs a streaming chat completion request via the Codex app-server.
func (p *Provider) CompletionStream(
	ctx context.Context,
	params providers.CompletionParams,
) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		systemPrompt, remaining := cli.ExtractSystemPrompt(params.Messages, "\n\n")
		userPrompt := buildPrompt(remaining)

		if err := p.ensureProcess(ctx, params, systemPrompt); err != nil {
			errs <- err
			return
		}

		p.mu.Lock()
		proc := p.proc
		p.mu.Unlock()

		threadID, err := proc.StartThread(ctx)
		if err != nil {
			errs <- WrapError(fmt.Errorf("failed to start thread: %w", err))
			return
		}

		input := []jsonrpc.Input{{Type: "text", Text: userPrompt}}

		if err := proc.StartTurn(ctx, threadID, input, jsonrpc.ApprovalNever); err != nil {
			errs <- WrapError(fmt.Errorf("failed to start turn: %w", err))
			return
		}

		state := newCodexStreamState(params.Model)
		state.threadID = threadID
		notifications := proc.Notifications()

		for {
			select {
			case <-ctx.Done():
				errs <- ctx.Err()
				return

			case notif, ok := <-notifications:
				if !ok {
					errs <- fmt.Errorf("notification stream ended unexpectedly")
					return
				}

				result := decodeNotification(notif, state)
				if result == nil {
					continue
				}

				if result.err != nil {
					errs <- WrapError(result.err)
					return
				}

				if result.chunk != nil {
					if result.finished && p.costMonitor != nil && result.chunk.Usage != nil {
						if err := p.costMonitor.TrackUsage(result.chunk.Usage); err != nil {
							errs <- err
							return
						}
					}
					chunks <- *result.chunk
				}

				if result.finished {
					return
				}
			}
		}
	}()

	return chunks, errs
}

// ensureProcess ensures a running app-server process with the correct config.
func (p *Provider) ensureProcess(ctx context.Context, params providers.CompletionParams, systemPrompt string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	cfg := &appServerConfig{
		model:        params.Model,
		systemPrompt: systemPrompt,
	}
	if params.Temperature != nil {
		cfg.temperature = params.Temperature
	}
	if v, ok := p.config.ExtraValue(ExtraKeyWorkDir); ok {
		if dir, ok := v.(string); ok {
			cfg.workDir = dir
		}
	}

	newKey := cfg.key()

	// Check if we need to restart due to config change.
	if p.proc != nil && p.proc.IsRunning() {
		if p.cachedKey == newKey {
			return nil
		}
		p.proc.Stop()
		p.proc = nil
	}

	if p.proc == nil {
		p.proc = NewAppServerProcess(cfg)
	}

	if !p.proc.IsRunning() {
		startFn := func() error {
			if err := p.proc.Start(ctx); err != nil {
				return fmt.Errorf("failed to start app-server: %w", err)
			}
			if err := p.proc.Initialize(ctx); err != nil {
				p.proc.Stop()
				return fmt.Errorf("failed to initialize app-server: %w", err)
			}
			return nil
		}

		var err error
		if p.retryPolicy != nil {
			err = p.retryPolicy.Execute(ctx, startFn)
		} else {
			err = startFn()
		}

		if err != nil {
			return WrapError(err)
		}
	}

	p.cachedKey = newKey
	return nil
}

// Close stops the underlying process.
func (p *Provider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.proc != nil {
		return p.proc.Stop()
	}
	return nil
}
