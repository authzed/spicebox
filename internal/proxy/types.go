package proxy

import "encoding/json"

// MessageRequest is the Anthropic Messages API request (subset we care about).
type MessageRequest struct {
	Tools json.RawMessage `json:"tools"`
}

// ToolDef is a tool definition from the agent's request.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// MessageResponse is the Anthropic Messages API response (non-streaming).
type MessageResponse struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Role         string          `json:"role"`
	Content      json.RawMessage `json:"content"`
	Model        string          `json:"model"`
	StopReason   *string         `json:"stop_reason"`
	StopSequence *string         `json:"stop_sequence"`
	Usage        json.RawMessage `json:"usage,omitempty"`
}

// ContentBlock represents a single block in the response content array.
type ContentBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	Text  string          `json:"text,omitempty"`
}

// SSE event types from the Anthropic streaming API.
const (
	EventMessageStart      = "message_start"
	EventContentBlockStart = "content_block_start"
	EventContentBlockDelta = "content_block_delta"
	EventContentBlockStop  = "content_block_stop"
	EventMessageDelta      = "message_delta"
	EventMessageStop       = "message_stop"
	EventPing              = "ping"
	EventError             = "error"
)

// SSEEvent represents a single server-sent event.
type SSEEvent struct {
	Event string
	Data  string
}

// StreamContentBlockStart is the data payload for content_block_start events.
type StreamContentBlockStart struct {
	Type         string       `json:"type"`
	Index        int          `json:"index"`
	ContentBlock ContentBlock `json:"content_block"`
}

// StreamContentBlockDelta is the data payload for content_block_delta events.
type StreamContentBlockDelta struct {
	Type  string     `json:"type"`
	Index int        `json:"index"`
	Delta BlockDelta `json:"delta"`
}

// BlockDelta represents the delta within a content_block_delta event.
type BlockDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	PartialJSON string `json:"partial_json,omitempty"`
}

// StreamMessageStart is the data payload for message_start events.
type StreamMessageStart struct {
	Type    string          `json:"type"`
	Message json.RawMessage `json:"message"`
}

// StreamMessageDelta is the data payload for message_delta events.
type StreamMessageDelta struct {
	Type  string            `json:"type"`
	Delta MessageDeltaInner `json:"delta"`
	Usage json.RawMessage   `json:"usage,omitempty"`
}

// MessageDeltaInner contains the fields within a message_delta's delta object.
type MessageDeltaInner struct {
	StopReason   *string `json:"stop_reason,omitempty"`
	StopSequence *string `json:"stop_sequence,omitempty"`
}
