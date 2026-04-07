package proxy

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseSSEEvents(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []SSEEvent
		wantErr bool
	}{
		{
			name:  "simple event with event and data",
			input: "event: message_start\ndata: {\"type\":\"message_start\"}\n\n",
			want: []SSEEvent{
				{Event: "message_start", Data: `{"type":"message_start"}`},
			},
		},
		{
			name: "multiple events separated by blank lines",
			input: "event: message_start\ndata: {\"type\":\"message_start\"}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\"}\n\n",
			want: []SSEEvent{
				{Event: "message_start", Data: `{"type":"message_start"}`},
				{Event: "content_block_start", Data: `{"type":"content_block_start"}`},
			},
		},
		{
			name:  "event with no event type (just data)",
			input: "data: hello world\n\n",
			want: []SSEEvent{
				{Event: "", Data: "hello world"},
			},
		},
		{
			name:  "empty input returns no events",
			input: "",
			want:  nil,
		},
		{
			name:  "event with multiple data lines",
			input: "event: content_block_delta\ndata: line1\ndata: line2\n\n",
			want: []SSEEvent{
				{Event: "content_block_delta", Data: "line1\nline2"},
			},
		},
		{
			name:  "event without trailing blank line is still captured",
			input: "event: message_stop\ndata: {\"type\":\"message_stop\"}",
			want: []SSEEvent{
				{Event: "message_stop", Data: `{"type":"message_stop"}`},
			},
		},
		{
			name:  "data line with no value",
			input: "event: ping\ndata:\n\n",
			want: []SSEEvent{
				{Event: "ping", Data: ""},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSSEEvents(strings.NewReader(tt.input))
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseSSEEvents() error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("parseSSEEvents() returned %d events, want %d\ngot: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i].Event != tt.want[i].Event {
					t.Errorf("events[%d].Event = %q, want %q", i, got[i].Event, tt.want[i].Event)
				}
				if got[i].Data != tt.want[i].Data {
					t.Errorf("events[%d].Data = %q, want %q", i, got[i].Data, tt.want[i].Data)
				}
			}
		})
	}
}

func TestWriteSSEEvent(t *testing.T) {
	tests := []struct {
		name string
		ev   SSEEvent
		want string
	}{
		{
			name: "event with both Event and Data fields",
			ev:   SSEEvent{Event: "content_block_start", Data: `{"index":0}`},
			want: "event: content_block_start\ndata: {\"index\":0}\n\n",
		},
		{
			name: "event with only Data field",
			ev:   SSEEvent{Event: "", Data: "hello"},
			want: "data: hello\n\n",
		},
		{
			name: "event with empty data",
			ev:   SSEEvent{Event: "ping", Data: ""},
			want: "event: ping\ndata: \n\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := writeSSEEvent(&buf, tt.ev); err != nil {
				t.Fatalf("writeSSEEvent() error = %v", err)
			}
			got := buf.String()
			if got != tt.want {
				t.Errorf("writeSSEEvent() wrote %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseAndWriteRoundTrip(t *testing.T) {
	// Verify that parsing and re-writing produces the same output.
	original := "event: message_start\ndata: {\"type\":\"message_start\"}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\"}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"

	events, err := parseSSEEvents(strings.NewReader(original))
	if err != nil {
		t.Fatalf("parseSSEEvents() error = %v", err)
	}

	var buf bytes.Buffer
	for _, ev := range events {
		if err := writeSSEEvent(&buf, ev); err != nil {
			t.Fatalf("writeSSEEvent() error = %v", err)
		}
	}

	if buf.String() != original {
		t.Errorf("round-trip mismatch:\ngot:  %q\nwant: %q", buf.String(), original)
	}
}
