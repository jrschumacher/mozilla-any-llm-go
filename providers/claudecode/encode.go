package claudecode

import (
	"encoding/json"
	"fmt"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// cliMessage represents the message format expected by the Claude CLI.
type cliMessage struct {
	Type    string         `json:"type"`
	Message cliMessageBody `json:"message"`
}

// cliMessageBody represents the inner message content.
type cliMessageBody struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// cliContentBlock represents a content block in CLI format.
type cliContentBlock struct {
	Type string `json:"type"`

	// Text block fields.
	Text string `json:"text,omitempty"`

	// Tool use fields.
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// Tool result fields.
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

// encodeMessage converts a providers.Message to CLI input format.
func encodeMessage(msg providers.Message) ([]byte, error) {
	switch msg.Role {
	case providers.RoleUser:
		return encodeUserMessage(msg)
	case providers.RoleAssistant:
		return encodeAssistantMessage(msg)
	case providers.RoleTool:
		return encodeToolMessage(msg)
	case providers.RoleSystem:
		return nil, fmt.Errorf("system messages should be handled via --system-prompt flag")
	default:
		return nil, fmt.Errorf("unsupported message role: %s", msg.Role)
	}
}

func encodeUserMessage(msg providers.Message) ([]byte, error) {
	content := msg.ContentString()
	if content != "" {
		return json.Marshal(cliMessage{
			Type: "user",
			Message: cliMessageBody{
				Role:    "user",
				Content: content,
			},
		})
	}

	// Multi-modal content.
	parts := msg.ContentParts()
	if parts != nil {
		blocks := make([]cliContentBlock, 0, len(parts))
		for _, part := range parts {
			if part.Type == "text" && part.Text != "" {
				blocks = append(blocks, cliContentBlock{
					Type: "text",
					Text: part.Text,
				})
			}
		}
		return json.Marshal(cliMessage{
			Type: "user",
			Message: cliMessageBody{
				Role:    "user",
				Content: blocks,
			},
		})
	}

	// Empty message.
	return json.Marshal(cliMessage{
		Type: "user",
		Message: cliMessageBody{
			Role:    "user",
			Content: "",
		},
	})
}

func encodeAssistantMessage(msg providers.Message) ([]byte, error) {
	if len(msg.ToolCalls) == 0 {
		return json.Marshal(cliMessage{
			Type: "assistant",
			Message: cliMessageBody{
				Role:    "assistant",
				Content: msg.ContentString(),
			},
		})
	}

	// Build content blocks with tool calls.
	blocks := make([]cliContentBlock, 0)

	if content := msg.ContentString(); content != "" {
		blocks = append(blocks, cliContentBlock{
			Type: "text",
			Text: content,
		})
	}

	for _, tc := range msg.ToolCalls {
		blocks = append(blocks, cliContentBlock{
			Type:  "tool_use",
			ID:    tc.ID,
			Name:  tc.Function.Name,
			Input: json.RawMessage(tc.Function.Arguments),
		})
	}

	return json.Marshal(cliMessage{
		Type: "assistant",
		Message: cliMessageBody{
			Role:    "assistant",
			Content: blocks,
		},
	})
}

func encodeToolMessage(msg providers.Message) ([]byte, error) {
	block := cliContentBlock{
		Type:      "tool_result",
		ToolUseID: msg.ToolCallID,
		Content:   msg.ContentString(),
	}

	return json.Marshal(cliMessage{
		Type: "user",
		Message: cliMessageBody{
			Role:    "user",
			Content: []cliContentBlock{block},
		},
	})
}
