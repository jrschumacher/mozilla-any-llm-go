package cli

import (
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/stretchr/testify/assert"
)

func TestExtractSystemPrompt_NoSystemMessages(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleUser, Content: "Hello"},
	}

	prompt, remaining := ExtractSystemPrompt(messages, "\n")
	assert.Empty(t, prompt)
	assert.Len(t, remaining, 1)
	assert.Equal(t, providers.RoleUser, remaining[0].Role)
}

func TestExtractSystemPrompt_SingleSystemMessage(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleSystem, Content: "You are helpful."},
		{Role: providers.RoleUser, Content: "Hello"},
	}

	prompt, remaining := ExtractSystemPrompt(messages, "\n")
	assert.Equal(t, "You are helpful.", prompt)
	assert.Len(t, remaining, 1)
	assert.Equal(t, providers.RoleUser, remaining[0].Role)
}

func TestExtractSystemPrompt_MultipleSystemMessages(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleSystem, Content: "You are helpful."},
		{Role: providers.RoleSystem, Content: "Be concise."},
		{Role: providers.RoleUser, Content: "Hello"},
	}

	prompt, remaining := ExtractSystemPrompt(messages, "\n")
	assert.Equal(t, "You are helpful.\nBe concise.", prompt)
	assert.Len(t, remaining, 1)
}

func TestExtractSystemPrompt_CustomSeparator(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleSystem, Content: "A"},
		{Role: providers.RoleSystem, Content: "B"},
		{Role: providers.RoleUser, Content: "C"},
	}

	prompt, remaining := ExtractSystemPrompt(messages, " | ")
	assert.Equal(t, "A | B", prompt)
	assert.Len(t, remaining, 1)
}

func TestExtractSystemPrompt_Empty(t *testing.T) {
	prompt, remaining := ExtractSystemPrompt(nil, "\n")
	assert.Empty(t, prompt)
	assert.Nil(t, remaining)
}

func TestExtractSystemPrompt_SystemInMiddle(t *testing.T) {
	messages := []providers.Message{
		{Role: providers.RoleUser, Content: "Hello"},
		{Role: providers.RoleSystem, Content: "Be helpful."},
		{Role: providers.RoleAssistant, Content: "Hi there!"},
	}

	prompt, remaining := ExtractSystemPrompt(messages, "\n")
	assert.Equal(t, "Be helpful.", prompt)
	assert.Len(t, remaining, 2)
	assert.Equal(t, providers.RoleUser, remaining[0].Role)
	assert.Equal(t, providers.RoleAssistant, remaining[1].Role)
}
