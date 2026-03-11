package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"

	"github.com/mozilla-ai/any-llm-go/config"
	"github.com/mozilla-ai/any-llm-go/internal/cli"
	"github.com/mozilla-ai/any-llm-go/providers"
)

const (
	providerName = "claudecode"
)

// Extra config keys for provider-specific options.
const (
	ExtraKeyWorkDir       = "work_dir"
	ExtraKeyMaxTurns      = "max_turns"
	ExtraKeyAllowedTools  = "allowed_tools"
	ExtraKeyResumeSession = "resume_session"
	ExtraKeyJSONSchema    = "json_schema"
	ExtraKeyVerbose       = "verbose"
)

// Environment variable prefixes/names to clean when spawning the CLI.
var (
	cleanEnvPrefixes = []string{"CLAUDE_"}
	cleanEnvExact    = []string{"CLAUDE_CODE_ENTRYPOINT"}
)

// Ensure Provider implements the required interfaces.
var (
	_ providers.CapabilityProvider = (*Provider)(nil)
	_ providers.Provider           = (*Provider)(nil)
)

// ProviderOption configures the provider.
type ProviderOption func(*Provider)

// WithProcess sets a custom process (useful for testing with mocks).
func WithProcess(proc cli.Process) ProviderOption {
	return func(p *Provider) {
		p.proc = proc
	}
}

// Provider implements the providers.Provider interface for Claude Code CLI.
type Provider struct {
	config *config.Config
	proc   cli.Process
}

// New creates a new Claude Code provider.
// Unlike API-based providers, Claude Code does not require an API key since
// the CLI manages its own authentication.
func New(opts ...config.Option) (*Provider, error) {
	cfg, err := config.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("invalid options: %w", err)
	}

	return &Provider{
		config: cfg,
	}, nil
}

// NewWithOptions creates a new Claude Code provider with provider-specific options.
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
		Completion:         true,
		CompletionStreaming: true,
		CompletionTools:    true,
	}
}

// Completion performs a chat completion request via the Claude CLI.
func (p *Provider) Completion(
	ctx context.Context,
	params providers.CompletionParams,
) (*providers.ChatCompletion, error) {
	systemPrompt, messages := cli.ExtractSystemPrompt(params.Messages, "\n")

	proc, ownsProc, err := p.getProcess(params, systemPrompt)
	if err != nil {
		return nil, err
	}

	if ownsProc {
		defer func() { _ = proc.Stop() }()
	}

	if !proc.IsRunning() {
		if err := proc.Start(ctx); err != nil {
			return nil, fmt.Errorf("failed to start CLI process: %w", err)
		}
	}

	if err := writeMessages(proc, messages); err != nil {
		return nil, err
	}

	stdout := proc.Stdout()
	if stdout == nil {
		return nil, fmt.Errorf("process stdout not available")
	}

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		event, err := ParseEvent(line)
		if err != nil {
			return nil, fmt.Errorf("failed to parse event: %w", err)
		}

		if event.Type == EventTypeSystem && event.Subtype == "init" {
			proc.SetSessionID(event.SessionID)
			continue
		}

		if event.Type == EventTypeResult {
			return decodeResponse(event)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading CLI output: %w", err)
	}

	return nil, fmt.Errorf("CLI exited without returning a result")
}

// CompletionStream performs a streaming chat completion request via the Claude CLI.
func (p *Provider) CompletionStream(
	ctx context.Context,
	params providers.CompletionParams,
) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		systemPrompt, messages := cli.ExtractSystemPrompt(params.Messages, "\n")

		proc, ownsProc, err := p.getProcess(params, systemPrompt)
		if err != nil {
			errs <- err
			return
		}

		if ownsProc {
			defer func() { _ = proc.Stop() }()
		}

		if !proc.IsRunning() {
			if err := proc.Start(ctx); err != nil {
				errs <- fmt.Errorf("failed to start CLI process: %w", err)
				return
			}
		}

		if err := writeMessages(proc, messages); err != nil {
			errs <- err
			return
		}

		stdout := proc.Stdout()
		if stdout == nil {
			errs <- fmt.Errorf("process stdout not available")
			return
		}

		state := newStreamState()
		scanner := bufio.NewScanner(stdout)

		for scanner.Scan() {
			if err := ctx.Err(); err != nil {
				errs <- fmt.Errorf("context cancelled: %w", err)
				return
			}

			line := scanner.Bytes()
			if len(line) == 0 {
				continue
			}

			event, err := ParseEvent(line)
			if err != nil {
				errs <- fmt.Errorf("failed to parse event: %w", err)
				return
			}

			if event.Type == EventTypeSystem && event.Subtype == "init" {
				proc.SetSessionID(event.SessionID)
				continue
			}

			if event.Type == EventTypeResult {
				if event.IsError || event.Subtype == "error" {
					errs <- fmt.Errorf("claude code error: %s", event.Result)
					return
				}

				chunk := decodeResultChunk(event, state)
				if chunk != nil {
					chunks <- *chunk
				}
				return
			}

			if event.Type == EventTypeStreamEvent {
				chunk := decodeStreamChunk(event, state)
				if chunk != nil {
					chunks <- *chunk
				}
			}
		}

		if err := scanner.Err(); err != nil {
			errs <- fmt.Errorf("error reading CLI output: %w", err)
		}
	}()

	return chunks, errs
}

// getProcess returns the process to use for a request.
// Returns the process, whether the caller owns it (and should stop it), and any error.
func (p *Provider) getProcess(params providers.CompletionParams, systemPrompt string) (cli.Process, bool, error) {
	if p.proc != nil {
		return p.proc, false, nil
	}

	args := buildArgs(p.config, params, systemPrompt)
	env := cli.CleanEnv(cleanEnvPrefixes, cleanEnvExact)

	var procOpts []cli.ProcessOption
	procOpts = append(procOpts, cli.WithEnv(env))

	if workDir, ok := p.config.ExtraValue(ExtraKeyWorkDir); ok {
		if dir, ok := workDir.(string); ok && dir != "" {
			procOpts = append(procOpts, cli.WithWorkDir(dir))
		}
	}

	proc := cli.NewCLIProcess("claude", args, procOpts...)
	return proc, true, nil
}

// buildArgs constructs the CLI arguments from config and params.
func buildArgs(cfg *config.Config, params providers.CompletionParams, systemPrompt string) []string {
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
	}

	if params.Model != "" {
		args = append(args, "--model", params.Model)
	}

	if systemPrompt != "" {
		args = append(args, "--system-prompt", systemPrompt)
	}

	if params.Temperature != nil {
		settings := map[string]any{
			"temperature": *params.Temperature,
		}
		settingsJSON, _ := json.Marshal(settings)
		args = append(args, "--settings", string(settingsJSON))
	}

	if cfg != nil {
		if v, ok := cfg.ExtraValue(ExtraKeyMaxTurns); ok {
			if turns, ok := v.(int); ok && turns > 0 {
				args = append(args, "--max-turns", fmt.Sprintf("%d", turns))
			}
		}

		if v, ok := cfg.ExtraValue(ExtraKeyAllowedTools); ok {
			if tools, ok := v.(string); ok {
				args = append(args, "--tools", tools)
			}
		} else {
			args = append(args, "--tools", "")
		}

		if v, ok := cfg.ExtraValue(ExtraKeyResumeSession); ok {
			if sessionID, ok := v.(string); ok && sessionID != "" {
				args = append(args, "--resume", sessionID)
			}
		}

		if v, ok := cfg.ExtraValue(ExtraKeyJSONSchema); ok {
			if schema, ok := v.(string); ok && schema != "" {
				args = append(args, "--json-schema", schema)
			}
		}
	}

	return args
}

// writeMessages encodes and writes messages to the process stdin.
func writeMessages(proc cli.Process, messages []providers.Message) error {
	stdin := proc.Stdin()
	if stdin == nil {
		return fmt.Errorf("process stdin not available")
	}

	for _, msg := range messages {
		encoded, err := encodeMessage(msg)
		if err != nil {
			return fmt.Errorf("failed to encode message: %w", err)
		}
		if _, err := stdin.Write(append(encoded, '\n')); err != nil {
			return fmt.Errorf("failed to write to CLI: %w", err)
		}
	}

	return nil
}
