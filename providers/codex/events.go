// Package codex provides a Codex CLI provider for any-llm.
package codex

import (
	"encoding/json"
	"errors"
)

// EventType represents the type of event from the Codex CLI.
type EventType string

const (
	EventTypeThreadStarted  EventType = "thread.started"
	EventTypeTurnStarted    EventType = "turn.started"
	EventTypeTurnCompleted  EventType = "turn.completed"
	EventTypeTurnFailed     EventType = "turn.failed"
	EventTypeItemStarted    EventType = "item.started"
	EventTypeItemUpdated    EventType = "item.updated"
	EventTypeItemCompleted  EventType = "item.completed"
	EventTypeError          EventType = "error"
)

// ItemType represents the type of item in an item event.
type ItemType string

const (
	ItemTypeAgentMessage     ItemType = "agent_message"
	ItemTypeReasoning        ItemType = "reasoning"
	ItemTypeCommandExecution ItemType = "command_execution"
	ItemTypeFileChange       ItemType = "file_change"
	ItemTypeMCPToolCall      ItemType = "mcp_tool_call"
	ItemTypeWebSearch        ItemType = "web_search"
	ItemTypeTodoList         ItemType = "todo_list"
)

// Event represents a parsed event from the Codex CLI JSONL output.
type Event struct {
	Type     EventType `json:"type"`
	ThreadID string    `json:"thread_id,omitempty"`
	Item     *Item     `json:"item,omitempty"`
	Usage    *EventUsage `json:"usage,omitempty"`
	Error    *EventError `json:"error,omitempty"`
	Message  string    `json:"message,omitempty"`
}

// Item represents an item in item.* events.
type Item struct {
	ID         string          `json:"id"`
	Type       ItemType        `json:"type"`
	Text       string          `json:"text,omitempty"`
	Command    string          `json:"command,omitempty"`
	ExitCode   *int            `json:"exit_code,omitempty"`
	Output     string          `json:"output,omitempty"`
	FilePath   string          `json:"file_path,omitempty"`
	Diff       string          `json:"diff,omitempty"`
	ToolName   string          `json:"tool_name,omitempty"`
	ToolInput  json.RawMessage `json:"tool_input,omitempty"`
	ToolOutput json.RawMessage `json:"tool_output,omitempty"`
}

// EventUsage represents token usage information from the CLI.
type EventUsage struct {
	InputTokens       int `json:"input_tokens,omitempty"`
	CachedInputTokens int `json:"cached_input_tokens,omitempty"`
	OutputTokens      int `json:"output_tokens,omitempty"`
}

// EventError represents an error in turn.failed or error events.
type EventError struct {
	Message string `json:"message,omitempty"`
	Code    string `json:"code,omitempty"`
}

// ParseEvent parses a single JSONL line from the Codex CLI.
func ParseEvent(data []byte) (*Event, error) {
	if len(data) == 0 {
		return nil, errors.New("empty input")
	}

	var event Event
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}

	return &event, nil
}
