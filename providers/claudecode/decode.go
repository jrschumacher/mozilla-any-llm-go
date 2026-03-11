package claudecode

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// decodeResponse converts a Claude Code CLI result event to a ChatCompletion.
func decodeResponse(event *Event) (*providers.ChatCompletion, error) {
	if event == nil {
		return nil, errors.New("nil event provided")
	}

	if event.Type != EventTypeResult {
		return nil, fmt.Errorf("expected result event, got %s", event.Type)
	}

	if event.IsError || event.Subtype == "error" {
		return nil, fmt.Errorf("claude code error: %s", event.Result)
	}

	content, toolCalls := decodeContent(event)

	message := providers.Message{
		Role:      providers.RoleAssistant,
		Content:   content,
		ToolCalls: toolCalls,
	}

	finishReason := decodeFinishReason(event)

	completion := &providers.ChatCompletion{
		Object: "chat.completion",
		Choices: []providers.Choice{{
			Index:        0,
			Message:      message,
			FinishReason: finishReason,
		}},
		Usage: decodeUsage(event),
	}

	if event.Message != nil {
		completion.ID = event.Message.ID
		completion.Model = event.Message.Model
	}

	return completion, nil
}

func decodeContent(event *Event) (string, []providers.ToolCall) {
	if event.Message == nil || event.Message.Content == nil {
		return event.Result, nil
	}

	var content string
	var toolCalls []providers.ToolCall

	for _, block := range event.Message.Content {
		switch block.Type {
		case "text":
			content += block.Text
		case "tool_use":
			args := string(block.Input)
			if args == "" {
				args = "{}"
			}
			toolCalls = append(toolCalls, providers.ToolCall{
				ID:   block.ID,
				Type: "function",
				Function: providers.FunctionCall{
					Name:      block.Name,
					Arguments: args,
				},
			})
		}
	}

	return content, toolCalls
}

func decodeFinishReason(event *Event) string {
	if event.Message != nil {
		switch event.Message.StopReason {
		case "end_turn", "stop_sequence":
			return providers.FinishReasonStop
		case "tool_use":
			return providers.FinishReasonToolCalls
		case "max_tokens":
			return providers.FinishReasonLength
		default:
			return providers.FinishReasonStop
		}
	}

	if event.Subtype == "success" {
		return providers.FinishReasonStop
	}

	return providers.FinishReasonStop
}

func decodeUsage(event *Event) *providers.Usage {
	if event.Usage == nil {
		return nil
	}

	return &providers.Usage{
		PromptTokens:     event.Usage.InputTokens,
		CompletionTokens: event.Usage.OutputTokens,
		TotalTokens:      event.Usage.InputTokens + event.Usage.OutputTokens,
	}
}

// decodeStreamChunk converts a streaming event into a ChatCompletionChunk.
// Returns nil for events that don't produce a chunk (e.g., content_block_stop).
func decodeStreamChunk(event *Event, state *streamState) *providers.ChatCompletionChunk {
	if event.StreamEvent == nil {
		return nil
	}

	se := event.StreamEvent

	switch se.Type {
	case StreamEventTypeMessageStart:
		return handleMessageStart(se, state)
	case StreamEventTypeContentBlockStart:
		return handleContentBlockStart(se, state)
	case StreamEventTypeContentBlockDelta:
		return handleContentBlockDelta(se, state)
	case StreamEventTypeMessageDelta:
		return handleMessageDelta(se, state)
	default:
		return nil
	}
}

// streamState tracks accumulated state during streaming.
type streamState struct {
	messageID      string
	model          string
	inputUsage     int
	currentToolIdx int
	toolCalls      []providers.ToolCall
}

func newStreamState() *streamState {
	return &streamState{
		currentToolIdx: -1,
	}
}

func (s *streamState) chunk(delta providers.ChunkDelta) providers.ChatCompletionChunk {
	return providers.ChatCompletionChunk{
		ID:     s.messageID,
		Object: "chat.completion.chunk",
		Model:  s.model,
		Choices: []providers.ChunkChoice{{
			Index: 0,
			Delta: delta,
		}},
	}
}

func handleMessageStart(se *StreamEvent, state *streamState) *providers.ChatCompletionChunk {
	if se.Message == nil {
		return nil
	}

	state.messageID = se.Message.ID
	state.model = se.Message.Model
	if se.Message.Usage != nil {
		state.inputUsage = se.Message.Usage.InputTokens
	}

	chunk := state.chunk(providers.ChunkDelta{Role: providers.RoleAssistant})
	return &chunk
}

func handleContentBlockStart(se *StreamEvent, state *streamState) *providers.ChatCompletionChunk {
	if se.ContentBlock == nil {
		return nil
	}

	if se.ContentBlock.Type == "tool_use" {
		state.currentToolIdx++
		tc := providers.ToolCall{
			ID:   se.ContentBlock.ID,
			Type: "function",
			Function: providers.FunctionCall{
				Name: se.ContentBlock.Name,
			},
		}
		state.toolCalls = append(state.toolCalls, tc)

		chunk := state.chunk(providers.ChunkDelta{
			ToolCalls: []providers.ToolCall{tc},
		})
		return &chunk
	}

	return nil
}

func handleContentBlockDelta(se *StreamEvent, state *streamState) *providers.ChatCompletionChunk {
	if se.Delta == nil {
		return nil
	}

	switch se.Delta.Type {
	case "text_delta":
		chunk := state.chunk(providers.ChunkDelta{Content: se.Delta.Text})
		return &chunk

	case "input_json_delta":
		if state.currentToolIdx < 0 || state.currentToolIdx >= len(state.toolCalls) {
			return nil
		}
		state.toolCalls[state.currentToolIdx].Function.Arguments += se.Delta.Text
		chunk := state.chunk(providers.ChunkDelta{
			ToolCalls: []providers.ToolCall{state.toolCalls[state.currentToolIdx]},
		})
		return &chunk

	default:
		return nil
	}
}

func handleMessageDelta(se *StreamEvent, state *streamState) *providers.ChatCompletionChunk {
	finishReason := providers.FinishReasonStop
	if se.Delta != nil {
		switch se.Delta.StopReason {
		case "end_turn", "stop_sequence":
			finishReason = providers.FinishReasonStop
		case "tool_use":
			finishReason = providers.FinishReasonToolCalls
		case "max_tokens":
			finishReason = providers.FinishReasonLength
		}
	}

	chunk := state.chunk(providers.ChunkDelta{})
	chunk.Choices[0].FinishReason = finishReason

	if se.Usage != nil {
		chunk.Usage = &providers.Usage{
			PromptTokens:     state.inputUsage,
			CompletionTokens: se.Usage.OutputTokens,
			TotalTokens:      state.inputUsage + se.Usage.OutputTokens,
		}
	}

	return &chunk
}

// decodeResultChunk converts a result event to a final ChatCompletionChunk.
func decodeResultChunk(event *Event, state *streamState) *providers.ChatCompletionChunk {
	finishReason := decodeFinishReason(event)

	chunk := state.chunk(providers.ChunkDelta{})
	chunk.Choices[0].FinishReason = finishReason
	chunk.Usage = decodeUsage(event)

	return &chunk
}

// ProviderData contains Claude Code CLI-specific metadata that can be stored
// in the Extra field of a CompletionParams or accessed from provider-specific data.
type ProviderData struct {
	SessionID        string          `json:"session_id,omitempty"`
	StructuredOutput json.RawMessage `json:"structured_output,omitempty"`
	CostUSD          float64         `json:"cost_usd,omitempty"`
	DurationMS       int             `json:"duration_ms,omitempty"`
	DurationAPIMS    int             `json:"duration_api_ms,omitempty"`
	NumTurns         int             `json:"num_turns,omitempty"`
}
