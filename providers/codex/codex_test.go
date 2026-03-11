package codex

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProvider_Name(t *testing.T) {
	p, err := New()
	require.NoError(t, err)
	assert.Equal(t, "codex", p.Name())
}

func TestProvider_Capabilities(t *testing.T) {
	p, err := New()
	require.NoError(t, err)

	caps := p.Capabilities()
	assert.True(t, caps.Completion)
	assert.True(t, caps.CompletionStreaming)
	assert.True(t, caps.CompletionTools)
	assert.True(t, caps.CompletionReasoning)
	assert.False(t, caps.Embedding)
}

func TestProvider_Completion(t *testing.T) {
	mock := NewMockAppServer()

	p, err := NewWithOptions(nil, WithAppServer(mock))
	require.NoError(t, err)

	// Set up mock to send notifications then close.
	mock.OnStartTurn = func(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error {
		go func() {
			// Send text delta.
			mock.SendNotification(NotifyItemAgentMessageDelta, textDeltaParams{
				ItemID: "item_1",
				Delta:  "Hello world",
			})

			// Send turn completed.
			mock.SendNotification(NotifyTurnCompleted, turnCompletedParams{
				Usage: &appServerUsage{
					InputTokens:  10,
					OutputTokens: 5,
				},
			})
		}()
		return nil
	}

	resp, err := p.Completion(context.Background(), providers.CompletionParams{
		Model: "codex-mini-latest",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Say hello"},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.Equal(t, "codex-mini-latest", resp.Model)
	require.Len(t, resp.Choices, 1)
	assert.Equal(t, "Hello world", resp.Choices[0].Message.ContentString())
	assert.Equal(t, providers.FinishReasonStop, resp.Choices[0].FinishReason)
	require.NotNil(t, resp.Usage)
	assert.Equal(t, 10, resp.Usage.PromptTokens)
	assert.Equal(t, 5, resp.Usage.CompletionTokens)
}

func TestProvider_CompletionStream(t *testing.T) {
	mock := NewMockAppServer()

	p, err := NewWithOptions(nil, WithAppServer(mock))
	require.NoError(t, err)

	mock.OnStartTurn = func(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error {
		go func() {
			mock.SendNotification(NotifyItemAgentMessageDelta, textDeltaParams{
				ItemID: "item_1",
				Delta:  "Hello",
			})
			mock.SendNotification(NotifyItemAgentMessageDelta, textDeltaParams{
				ItemID: "item_1",
				Delta:  " world",
			})
			mock.SendNotification(NotifyTurnCompleted, turnCompletedParams{
				Usage: &appServerUsage{
					InputTokens:  10,
					OutputTokens: 5,
				},
			})
		}()
		return nil
	}

	chunks, errs := p.CompletionStream(context.Background(), providers.CompletionParams{
		Model: "codex-mini-latest",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Say hello"},
		},
	})

	var allChunks []providers.ChatCompletionChunk
	for chunk := range chunks {
		allChunks = append(allChunks, chunk)
	}

	select {
	case err := <-errs:
		require.NoError(t, err)
	default:
	}

	require.GreaterOrEqual(t, len(allChunks), 2)

	var fullText string
	for _, chunk := range allChunks {
		fullText += chunk.Choices[0].Delta.Content
	}
	assert.Contains(t, fullText, "Hello")
	assert.Contains(t, fullText, " world")

	// Last chunk should have finish reason.
	lastChunk := allChunks[len(allChunks)-1]
	assert.Equal(t, providers.FinishReasonStop, lastChunk.Choices[0].FinishReason)
}

func TestProvider_Completion_WithReasoning(t *testing.T) {
	mock := NewMockAppServer()

	p, err := NewWithOptions(nil, WithAppServer(mock))
	require.NoError(t, err)

	mock.OnStartTurn = func(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error {
		go func() {
			mock.SendNotification(NotifyItemReasoningDelta, reasoningDeltaParams{
				ItemID: "item_r1",
				Delta:  "thinking about this...",
			})
			mock.SendNotification(NotifyItemAgentMessageDelta, textDeltaParams{
				ItemID: "item_1",
				Delta:  "Answer",
			})
			mock.SendNotification(NotifyTurnCompleted, turnCompletedParams{
				Usage: &appServerUsage{InputTokens: 20, OutputTokens: 10},
			})
		}()
		return nil
	}

	resp, err := p.Completion(context.Background(), providers.CompletionParams{
		Model: "codex-mini-latest",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Think about this"},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "Answer", resp.Choices[0].Message.ContentString())
	assert.NotNil(t, resp.Choices[0].Message.Reasoning)
	assert.Equal(t, "thinking about this...", resp.Choices[0].Message.Reasoning.Content)
}

func TestBuildPrompt(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleUser, Content: "Hello"},
		{Role: providers.RoleAssistant, Content: "Hi there!"},
		{Role: providers.RoleUser, Content: "How are you?"},
	}

	prompt := buildPrompt(messages)
	assert.Contains(t, prompt, "User: Hello")
	assert.Contains(t, prompt, "Assistant: Hi there!")
	assert.Contains(t, prompt, "User: How are you?")
}

func TestDecodeNotification_TextDelta(t *testing.T) {
	params, _ := json.Marshal(textDeltaParams{ItemID: "item_1", Delta: "Hello"})
	notif := &jsonrpc.Notification{
		JSONRPC: "2.0",
		Method:  NotifyItemAgentMessageDelta,
		Params:  params,
	}

	state := newCodexStreamState("test-model")
	result := decodeNotification(notif, state)
	require.NotNil(t, result)
	require.NotNil(t, result.chunk)
	assert.Equal(t, "Hello", result.chunk.Choices[0].Delta.Content)
}

func TestDecodeNotification_TurnCompleted(t *testing.T) {
	params, _ := json.Marshal(turnCompletedParams{
		Usage: &appServerUsage{InputTokens: 10, OutputTokens: 5},
	})
	notif := &jsonrpc.Notification{
		JSONRPC: "2.0",
		Method:  NotifyTurnCompleted,
		Params:  params,
	}

	state := newCodexStreamState("test-model")
	result := decodeNotification(notif, state)
	require.NotNil(t, result)
	assert.True(t, result.finished)
	require.NotNil(t, result.chunk)
	assert.Equal(t, providers.FinishReasonStop, result.chunk.Choices[0].FinishReason)
	require.NotNil(t, result.chunk.Usage)
	assert.Equal(t, 10, result.chunk.Usage.PromptTokens)
	assert.Equal(t, 5, result.chunk.Usage.CompletionTokens)
}
