package claudecode

import (
	"encoding/json"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeResponse_TextResult(t *testing.T) {
	event := &Event{
		Type:    EventTypeResult,
		Subtype: "success",
		Message: &AssistantMessage{
			ID:         "msg_123",
			Model:      "claude-sonnet-4-5-20250929",
			Role:       "assistant",
			Content:    []ContentBlock{{Type: "text", Text: "Hello world"}},
			StopReason: "end_turn",
		},
		Usage: &EventUsage{
			InputTokens:  10,
			OutputTokens: 5,
		},
	}

	result, err := decodeResponse(event)
	require.NoError(t, err)

	assert.Equal(t, "msg_123", result.ID)
	assert.Equal(t, "claude-sonnet-4-5-20250929", result.Model)
	assert.Equal(t, "chat.completion", result.Object)
	require.Len(t, result.Choices, 1)
	assert.Equal(t, providers.FinishReasonStop, result.Choices[0].FinishReason)
	assert.Equal(t, "Hello world", result.Choices[0].Message.ContentString())
	assert.Equal(t, providers.RoleAssistant, result.Choices[0].Message.Role)
	require.NotNil(t, result.Usage)
	assert.Equal(t, 10, result.Usage.PromptTokens)
	assert.Equal(t, 5, result.Usage.CompletionTokens)
	assert.Equal(t, 15, result.Usage.TotalTokens)
}

func TestDecodeResponse_ToolUse(t *testing.T) {
	event := &Event{
		Type:    EventTypeResult,
		Subtype: "success",
		Message: &AssistantMessage{
			ID:    "msg_456",
			Model: "claude-sonnet-4-5-20250929",
			Content: []ContentBlock{
				{Type: "text", Text: "Let me check."},
				{
					Type:  "tool_use",
					ID:    "call_789",
					Name:  "get_weather",
					Input: json.RawMessage(`{"city":"NYC"}`),
				},
			},
			StopReason: "tool_use",
		},
		Usage: &EventUsage{InputTokens: 20, OutputTokens: 15},
	}

	result, err := decodeResponse(event)
	require.NoError(t, err)

	assert.Equal(t, providers.FinishReasonToolCalls, result.Choices[0].FinishReason)
	assert.Equal(t, "Let me check.", result.Choices[0].Message.ContentString())
	require.Len(t, result.Choices[0].Message.ToolCalls, 1)

	tc := result.Choices[0].Message.ToolCalls[0]
	assert.Equal(t, "call_789", tc.ID)
	assert.Equal(t, "function", tc.Type)
	assert.Equal(t, "get_weather", tc.Function.Name)
	assert.Equal(t, `{"city":"NYC"}`, tc.Function.Arguments)
}

func TestDecodeResponse_Error(t *testing.T) {
	event := &Event{
		Type:    EventTypeResult,
		Subtype: "error",
		IsError: true,
		Result:  "something went wrong",
	}

	_, err := decodeResponse(event)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "something went wrong")
}

func TestDecodeResponse_PlainTextFallback(t *testing.T) {
	event := &Event{
		Type:    EventTypeResult,
		Subtype: "success",
		Result:  "Plain text result",
		Usage:   &EventUsage{InputTokens: 5, OutputTokens: 3},
	}

	result, err := decodeResponse(event)
	require.NoError(t, err)

	assert.Equal(t, "Plain text result", result.Choices[0].Message.ContentString())
}

func TestDecodeStreamChunk_TextDelta(t *testing.T) {
	state := newStreamState()
	state.messageID = "msg_123"
	state.model = "claude-sonnet-4-5-20250929"

	event := &Event{
		Type: EventTypeStreamEvent,
		StreamEvent: &StreamEvent{
			Type: StreamEventTypeContentBlockDelta,
			Delta: &Delta{
				Type: "text_delta",
				Text: "Hello",
			},
		},
	}

	chunk := decodeStreamChunk(event, state)
	require.NotNil(t, chunk)
	assert.Equal(t, "Hello", chunk.Choices[0].Delta.Content)
}

func TestDecodeStreamChunk_MessageStart(t *testing.T) {
	state := newStreamState()

	event := &Event{
		Type: EventTypeStreamEvent,
		StreamEvent: &StreamEvent{
			Type: StreamEventTypeMessageStart,
			Message: &AssistantMessage{
				ID:    "msg_abc",
				Model: "claude-sonnet-4-5-20250929",
				Usage: &EventUsage{InputTokens: 42},
			},
		},
	}

	chunk := decodeStreamChunk(event, state)
	require.NotNil(t, chunk)
	assert.Equal(t, "msg_abc", chunk.ID)
	assert.Equal(t, providers.RoleAssistant, chunk.Choices[0].Delta.Role)
	assert.Equal(t, "msg_abc", state.messageID)
	assert.Equal(t, 42, state.inputUsage)
}

func TestDecodeStreamChunk_ToolCallStart(t *testing.T) {
	state := newStreamState()
	state.messageID = "msg_123"
	state.model = "claude-sonnet-4-5-20250929"

	event := &Event{
		Type: EventTypeStreamEvent,
		StreamEvent: &StreamEvent{
			Type: StreamEventTypeContentBlockStart,
			ContentBlock: &ContentBlock{
				Type: "tool_use",
				ID:   "call_abc",
				Name: "search",
			},
		},
	}

	chunk := decodeStreamChunk(event, state)
	require.NotNil(t, chunk)
	require.Len(t, chunk.Choices[0].Delta.ToolCalls, 1)
	assert.Equal(t, "call_abc", chunk.Choices[0].Delta.ToolCalls[0].ID)
	assert.Equal(t, "search", chunk.Choices[0].Delta.ToolCalls[0].Function.Name)
}

func TestDecodeStreamChunk_MessageDelta_Stop(t *testing.T) {
	state := newStreamState()
	state.messageID = "msg_123"
	state.model = "claude-sonnet-4-5-20250929"
	state.inputUsage = 10

	event := &Event{
		Type: EventTypeStreamEvent,
		StreamEvent: &StreamEvent{
			Type: StreamEventTypeMessageDelta,
			Delta: &Delta{
				StopReason: "end_turn",
			},
			Usage: &EventUsage{OutputTokens: 20},
		},
	}

	chunk := decodeStreamChunk(event, state)
	require.NotNil(t, chunk)
	assert.Equal(t, providers.FinishReasonStop, chunk.Choices[0].FinishReason)
	require.NotNil(t, chunk.Usage)
	assert.Equal(t, 10, chunk.Usage.PromptTokens)
	assert.Equal(t, 20, chunk.Usage.CompletionTokens)
}
