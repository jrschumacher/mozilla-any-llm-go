package codex

import (
	"encoding/json"
	"fmt"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
)

// Notification method constants for app-server.
const (
	NotifyItemAgentMessageDelta = "item/agentMessage/delta"
	NotifyItemReasoningDelta    = "item/reasoning/summaryTextDelta"
	NotifyItemStarted           = "item/started"
	NotifyItemCompleted         = "item/completed"
	NotifyTurnStarted           = "turn/started"
	NotifyTurnCompleted         = "turn/completed"
	NotifyThreadStarted         = "thread/started"
)

// notificationResult represents the decoded result of a notification.
// Since any-llm-go uses channels of ChatCompletionChunk, we produce chunks.
type notificationResult struct {
	chunk    *providers.ChatCompletionChunk
	finished bool
	err      error
	// Internal state updates.
	textDelta      string
	reasoningDelta string
}

// textDeltaParams contains parameters for item/agentMessage/delta notifications.
type textDeltaParams struct {
	ItemID string `json:"itemId"`
	Delta  string `json:"delta"`
}

// reasoningDeltaParams contains parameters for item/reasoning/summaryTextDelta.
type reasoningDeltaParams struct {
	ItemID string `json:"itemId"`
	Delta  string `json:"delta"`
}

// turnCompletedParams contains parameters for turn/completed notifications.
type turnCompletedParams struct {
	Turn  *appServerTurn  `json:"turn,omitempty"`
	Usage *appServerUsage `json:"usage,omitempty"`
}

type appServerTurn struct {
	ID       string `json:"id,omitempty"`
	ThreadID string `json:"threadId,omitempty"`
}

type appServerUsage struct {
	InputTokens       int `json:"inputTokens,omitempty"`
	OutputTokens      int `json:"outputTokens,omitempty"`
	CachedInputTokens int `json:"cachedInputTokens,omitempty"`
}

// threadStartedParams contains parameters for thread/started notifications.
type threadStartedParams struct {
	Thread appServerThread `json:"thread"`
}

type appServerThread struct {
	ID string `json:"id"`
}

// decodeNotification converts a JSON-RPC notification to a streaming result.
func decodeNotification(notif *jsonrpc.Notification, state *codexStreamState) *notificationResult {
	if notif == nil {
		return nil
	}

	switch notif.Method {
	case NotifyItemAgentMessageDelta:
		return decodeTextDeltaNotif(notif.Params, state)
	case NotifyItemReasoningDelta:
		return decodeReasoningDeltaNotif(notif.Params, state)
	case NotifyTurnCompleted:
		return decodeTurnCompletedNotif(notif.Params, state)
	case NotifyThreadStarted:
		return decodeThreadStartedNotif(notif.Params, state)
	default:
		return nil
	}
}

func decodeTextDeltaNotif(params json.RawMessage, state *codexStreamState) *notificationResult {
	var p textDeltaParams
	if err := json.Unmarshal(params, &p); err != nil {
		return &notificationResult{err: fmt.Errorf("failed to parse text delta: %w", err)}
	}

	if p.Delta == "" {
		return nil
	}

	state.content += p.Delta

	chunk := state.chunk(providers.ChunkDelta{Content: p.Delta})
	return &notificationResult{chunk: &chunk, textDelta: p.Delta}
}

func decodeReasoningDeltaNotif(params json.RawMessage, state *codexStreamState) *notificationResult {
	var p reasoningDeltaParams
	if err := json.Unmarshal(params, &p); err != nil {
		return &notificationResult{err: fmt.Errorf("failed to parse reasoning delta: %w", err)}
	}

	if p.Delta == "" {
		return nil
	}

	state.reasoning += p.Delta

	// Reasoning is delivered as content with a reasoning marker.
	chunk := state.chunk(providers.ChunkDelta{
		Reasoning: &providers.Reasoning{Content: p.Delta},
	})
	return &notificationResult{chunk: &chunk, reasoningDelta: p.Delta}
}

func decodeTurnCompletedNotif(params json.RawMessage, state *codexStreamState) *notificationResult {
	var p turnCompletedParams
	if err := json.Unmarshal(params, &p); err != nil {
		return &notificationResult{err: fmt.Errorf("failed to parse turn completed: %w", err)}
	}

	chunk := state.chunk(providers.ChunkDelta{})
	chunk.Choices[0].FinishReason = providers.FinishReasonStop

	if p.Usage != nil {
		chunk.Usage = &providers.Usage{
			PromptTokens:     p.Usage.InputTokens,
			CompletionTokens: p.Usage.OutputTokens,
			TotalTokens:      p.Usage.InputTokens + p.Usage.OutputTokens,
		}
	}

	return &notificationResult{chunk: &chunk, finished: true}
}

func decodeThreadStartedNotif(params json.RawMessage, state *codexStreamState) *notificationResult {
	var p threadStartedParams
	if err := json.Unmarshal(params, &p); err != nil {
		return &notificationResult{err: fmt.Errorf("failed to parse thread started: %w", err)}
	}

	state.threadID = p.Thread.ID
	chunk := state.chunk(providers.ChunkDelta{Role: providers.RoleAssistant})
	return &notificationResult{chunk: &chunk}
}

// codexStreamState tracks accumulated state during streaming.
type codexStreamState struct {
	threadID  string
	model     string
	content   string
	reasoning string
}

func newCodexStreamState(model string) *codexStreamState {
	return &codexStreamState{model: model}
}

func (s *codexStreamState) chunk(delta providers.ChunkDelta) providers.ChatCompletionChunk {
	return providers.ChatCompletionChunk{
		ID:     s.threadID,
		Object: "chat.completion.chunk",
		Model:  s.model,
		Choices: []providers.ChunkChoice{{
			Index: 0,
			Delta: delta,
		}},
	}
}

// buildCompletionFromNotifications collects notifications and builds a ChatCompletion.
// Used for the non-streaming Completion() method.
func buildCompletionFromNotifications(
	threadID string,
	model string,
	content string,
	reasoning string,
	usage *providers.Usage,
) *providers.ChatCompletion {
	message := providers.Message{
		Role:    providers.RoleAssistant,
		Content: content,
	}

	if reasoning != "" {
		message.Reasoning = &providers.Reasoning{Content: reasoning}
	}

	completion := &providers.ChatCompletion{
		ID:     threadID,
		Object: "chat.completion",
		Model:  model,
		Choices: []providers.Choice{{
			Index:        0,
			Message:      message,
			FinishReason: providers.FinishReasonStop,
		}},
		Usage: usage,
	}

	return completion
}

// ProviderData contains Codex CLI-specific metadata.
type ProviderData struct {
	ThreadID  string `json:"thread_id,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
}
