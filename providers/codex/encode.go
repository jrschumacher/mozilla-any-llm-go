package codex

import (
	"fmt"
	"strings"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// buildPrompt concatenates messages into a single prompt string for the Codex CLI.
// Format:
//
//	User: First message
//	Assistant: Response
//	User: Follow-up question
func buildPrompt(messages []providers.Message) string {
	if len(messages) == 0 {
		return ""
	}

	var sb strings.Builder

	for i, msg := range messages {
		if i > 0 {
			sb.WriteString("\n\n")
		}

		switch msg.Role {
		case providers.RoleSystem:
			sb.WriteString(msg.ContentString())
		case providers.RoleUser:
			sb.WriteString("User: ")
			sb.WriteString(extractTextContent(msg))
		case providers.RoleAssistant:
			sb.WriteString("Assistant: ")
			sb.WriteString(extractTextContent(msg))
		case providers.RoleTool:
			sb.WriteString("Tool Results:\n")
			sb.WriteString(fmt.Sprintf("[%s]: %s", msg.ToolCallID, msg.ContentString()))
		}
	}

	return sb.String()
}

// extractTextContent extracts text content from a message, handling both
// string content and multi-modal content parts.
func extractTextContent(msg providers.Message) string {
	if s := msg.ContentString(); s != "" {
		return s
	}

	parts := msg.ContentParts()
	if parts == nil {
		return ""
	}

	var sb strings.Builder
	for i, part := range parts {
		if i > 0 {
			sb.WriteString("\n")
		}
		switch part.Type {
		case "text":
			sb.WriteString(part.Text)
		case "image_url":
			sb.WriteString("[Image]")
		}
	}

	return sb.String()
}
