package cli

import (
	"strings"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// ExtractSystemPrompt extracts system messages from the message slice
// and returns the concatenated system prompt and the remaining messages.
// The separator is used to join multiple system messages.
func ExtractSystemPrompt(messages []providers.Message, separator string) (string, []providers.Message) {
	if len(messages) == 0 {
		return "", nil
	}

	var systemParts []string
	remaining := make([]providers.Message, 0, len(messages))

	for _, msg := range messages {
		if msg.Role == providers.RoleSystem {
			if s := msg.ContentString(); s != "" {
				systemParts = append(systemParts, s)
			}
			continue
		}
		remaining = append(remaining, msg)
	}

	return strings.Join(systemParts, separator), remaining
}
