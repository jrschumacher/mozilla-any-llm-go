package claudecode

import (
	"encoding/json"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeMessage_User_TextOnly(t *testing.T) {
	msg := providers.Message{
		Role:    providers.RoleUser,
		Content: "Hello, Claude!",
	}

	data, err := encodeMessage(msg)
	require.NoError(t, err)

	var result cliMessage
	require.NoError(t, json.Unmarshal(data, &result))

	assert.Equal(t, "user", result.Type)
	assert.Equal(t, "user", result.Message.Role)
	assert.Equal(t, "Hello, Claude!", result.Message.Content)
}

func TestEncodeMessage_Assistant_TextOnly(t *testing.T) {
	msg := providers.Message{
		Role:    providers.RoleAssistant,
		Content: "Hello! How can I help?",
	}

	data, err := encodeMessage(msg)
	require.NoError(t, err)

	var result cliMessage
	require.NoError(t, json.Unmarshal(data, &result))

	assert.Equal(t, "assistant", result.Type)
	assert.Equal(t, "assistant", result.Message.Role)
	assert.Equal(t, "Hello! How can I help?", result.Message.Content)
}

func TestEncodeMessage_Assistant_WithToolCalls(t *testing.T) {
	msg := providers.Message{
		Role:    providers.RoleAssistant,
		Content: "Let me check that.",
		ToolCalls: []providers.ToolCall{
			{
				ID:   "call_123",
				Type: "function",
				Function: providers.FunctionCall{
					Name:      "get_weather",
					Arguments: `{"city":"NYC"}`,
				},
			},
		},
	}

	data, err := encodeMessage(msg)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))

	assert.Equal(t, "assistant", raw["type"])
	inner := raw["message"].(map[string]any)
	assert.Equal(t, "assistant", inner["role"])

	blocks := inner["content"].([]any)
	require.Len(t, blocks, 2)

	textBlock := blocks[0].(map[string]any)
	assert.Equal(t, "text", textBlock["type"])
	assert.Equal(t, "Let me check that.", textBlock["text"])

	toolBlock := blocks[1].(map[string]any)
	assert.Equal(t, "tool_use", toolBlock["type"])
	assert.Equal(t, "call_123", toolBlock["id"])
	assert.Equal(t, "get_weather", toolBlock["name"])
}

func TestEncodeMessage_Tool(t *testing.T) {
	msg := providers.Message{
		Role:       providers.RoleTool,
		Content:    "72°F, Sunny",
		ToolCallID: "call_123",
	}

	data, err := encodeMessage(msg)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))

	assert.Equal(t, "user", raw["type"])
	inner := raw["message"].(map[string]any)
	assert.Equal(t, "user", inner["role"])

	blocks := inner["content"].([]any)
	require.Len(t, blocks, 1)

	block := blocks[0].(map[string]any)
	assert.Equal(t, "tool_result", block["type"])
	assert.Equal(t, "call_123", block["tool_use_id"])
	assert.Equal(t, "72°F, Sunny", block["content"])
}

func TestEncodeMessage_System_ReturnsError(t *testing.T) {
	msg := providers.Message{
		Role:    providers.RoleSystem,
		Content: "You are helpful.",
	}

	_, err := encodeMessage(msg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "system messages should be handled")
}
