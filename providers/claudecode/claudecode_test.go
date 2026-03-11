package claudecode

import (
	"context"
	"testing"

	"github.com/mozilla-ai/any-llm-go/internal/cli"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProvider_Name(t *testing.T) {
	p, err := New()
	require.NoError(t, err)
	assert.Equal(t, "claudecode", p.Name())
}

func TestProvider_Capabilities(t *testing.T) {
	p, err := New()
	require.NoError(t, err)

	caps := p.Capabilities()
	assert.True(t, caps.Completion)
	assert.True(t, caps.CompletionStreaming)
	assert.True(t, caps.CompletionTools)
	assert.False(t, caps.Embedding)
	assert.False(t, caps.ListModels)
}

func TestProvider_Completion_TextResponse(t *testing.T) {
	mock := cli.NewMockProcess()
	mock.WriteStdout([]byte(`{"type":"system","subtype":"init","session_id":"abc-123","model":"claude-sonnet-4-5-20250929"}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"result","subtype":"success","session_id":"abc-123","message":{"id":"msg_123","model":"claude-sonnet-4-5-20250929","role":"assistant","content":[{"type":"text","text":"Hello world"}],"stop_reason":"end_turn"},"usage":{"input_tokens":10,"output_tokens":5}}` + "\n"))

	p, err := NewWithOptions(nil, WithProcess(mock))
	require.NoError(t, err)

	resp, err := p.Completion(context.Background(), providers.CompletionParams{
		Model: "claude-sonnet-4-5-20250929",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Say hello"},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.Equal(t, "msg_123", resp.ID)
	assert.Equal(t, "claude-sonnet-4-5-20250929", resp.Model)
	require.Len(t, resp.Choices, 1)
	assert.Equal(t, providers.FinishReasonStop, resp.Choices[0].FinishReason)
	assert.Equal(t, "Hello world", resp.Choices[0].Message.ContentString())
	require.NotNil(t, resp.Usage)
	assert.Equal(t, 10, resp.Usage.PromptTokens)
	assert.Equal(t, 5, resp.Usage.CompletionTokens)
}

func TestProvider_Completion_SystemPromptExtraction(t *testing.T) {
	mock := cli.NewMockProcess()
	mock.WriteStdout([]byte(`{"type":"system","subtype":"init","session_id":"abc-123"}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"result","subtype":"success","message":{"id":"msg_1","model":"sonnet","role":"assistant","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn"},"usage":{"input_tokens":5,"output_tokens":2}}` + "\n"))

	p, err := NewWithOptions(nil, WithProcess(mock))
	require.NoError(t, err)

	_, err = p.Completion(context.Background(), providers.CompletionParams{
		Model: "sonnet",
		Messages: []providers.Message{
			{Role: providers.RoleSystem, Content: "You are helpful."},
			{Role: providers.RoleUser, Content: "Hi"},
		},
	})
	require.NoError(t, err)

	// Verify that only the user message was written to stdin (system goes via flag).
	stdinData := mock.ReadStdin()
	assert.NotContains(t, string(stdinData), "system")
	assert.Contains(t, string(stdinData), "user")
}

func TestProvider_CompletionStream_TextResponse(t *testing.T) {
	mock := cli.NewMockProcess()
	mock.WriteStdout([]byte(`{"type":"system","subtype":"init","session_id":"abc-123"}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_s1","model":"sonnet","usage":{"input_tokens":10}}}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text"}}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello"}}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":" world"}}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"content_block_stop"}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}}` + "\n"))
	mock.WriteStdout([]byte(`{"type":"result","subtype":"success","usage":{"input_tokens":10,"output_tokens":5}}` + "\n"))

	p, err := NewWithOptions(nil, WithProcess(mock))
	require.NoError(t, err)

	chunks, errs := p.CompletionStream(context.Background(), providers.CompletionParams{
		Model: "sonnet",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Say hello"},
		},
	})

	var allChunks []providers.ChatCompletionChunk
	for chunk := range chunks {
		allChunks = append(allChunks, chunk)
	}

	// Check no errors.
	select {
	case err := <-errs:
		require.NoError(t, err)
	default:
	}

	// Should have: message_start, text delta "Hello", text delta " world", message_delta, result
	require.GreaterOrEqual(t, len(allChunks), 3)

	// First chunk should be message_start with role.
	assert.Equal(t, providers.RoleAssistant, allChunks[0].Choices[0].Delta.Role)
	assert.Equal(t, "msg_s1", allChunks[0].ID)

	// Check text deltas exist.
	var fullText string
	for _, chunk := range allChunks {
		fullText += chunk.Choices[0].Delta.Content
	}
	assert.Contains(t, fullText, "Hello")
	assert.Contains(t, fullText, " world")
}

func TestProvider_Completion_Error(t *testing.T) {
	mock := cli.NewMockProcess()
	mock.WriteStdout([]byte(`{"type":"result","subtype":"error","is_error":true,"result":"API key invalid"}` + "\n"))

	p, err := NewWithOptions(nil, WithProcess(mock))
	require.NoError(t, err)

	_, err = p.Completion(context.Background(), providers.CompletionParams{
		Model: "sonnet",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Content: "Hi"},
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "API key invalid")
}

func TestBuildArgs_Basic(t *testing.T) {
	args := buildArgs(nil, providers.CompletionParams{
		Model: "sonnet",
	}, "You are helpful.")

	assert.Contains(t, args, "-p")
	assert.Contains(t, args, "--input-format")
	assert.Contains(t, args, "--output-format")
	assert.Contains(t, args, "--model")
	assert.Contains(t, args, "sonnet")
	assert.Contains(t, args, "--system-prompt")
	assert.Contains(t, args, "You are helpful.")
}

func TestBuildArgs_Temperature(t *testing.T) {
	temp := 0.7
	args := buildArgs(nil, providers.CompletionParams{
		Model:       "sonnet",
		Temperature: &temp,
	}, "")

	assert.Contains(t, args, "--settings")
	// Find the settings value.
	for i, arg := range args {
		if arg == "--settings" && i+1 < len(args) {
			assert.Contains(t, args[i+1], "temperature")
			assert.Contains(t, args[i+1], "0.7")
		}
	}
}
