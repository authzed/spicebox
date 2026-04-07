package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
)

// Rewriter checks tool_use blocks in Anthropic API responses and rewrites
// denied ones to text blocks.
type Rewriter struct {
	checker *Checker
}

// NewRewriter creates a new response rewriter.
func NewRewriter(checker *Checker) *Rewriter {
	return &Rewriter{checker: checker}
}

// RewriteNonStreaming processes a non-streaming Messages API response.
// It parses the JSON, checks each tool_use block, replaces denied ones
// with text blocks, and adjusts stop_reason if needed.
func (rw *Rewriter) RewriteNonStreaming(ctx context.Context, body []byte) ([]byte, error) {
	var resp MessageResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return body, nil // can't parse, pass through
	}

	var rawBlocks []json.RawMessage
	if err := json.Unmarshal(resp.Content, &rawBlocks); err != nil {
		return body, nil
	}

	var newBlocks []json.RawMessage
	hasToolUse := false

	for _, raw := range rawBlocks {
		var block ContentBlock
		if err := json.Unmarshal(raw, &block); err != nil {
			newBlocks = append(newBlocks, raw)
			continue
		}

		if block.Type != "tool_use" {
			newBlocks = append(newBlocks, raw)
			continue
		}

		result := rw.checker.CheckToolUse(ctx, block.Name, block.Input)
		if result.Allowed {
			hasToolUse = true
			newBlocks = append(newBlocks, raw)
			continue
		}

		debuglog.Printf("rewriter: denied tool_use %s (id=%s): %s", block.Name, block.ID, result.Reason)
		denied := ContentBlock{
			Type: "text",
			Text: fmt.Sprintf("[TOOL DENIED] %s: %s", block.Name, result.Reason),
		}
		deniedJSON, _ := json.Marshal(denied)
		newBlocks = append(newBlocks, deniedJSON)
	}

	// If all tool_use blocks were removed, change stop_reason from "tool_use" to "end_turn".
	if !hasToolUse && resp.StopReason != nil && *resp.StopReason == "tool_use" {
		endTurn := "end_turn"
		resp.StopReason = &endTurn
	}

	newContent, _ := json.Marshal(newBlocks)
	resp.Content = newContent
	return json.Marshal(resp)
}

// RewriteStreaming processes a streaming (SSE) Messages API response.
// It buffers all events, reconstructs tool_use blocks from deltas,
// checks permissions, and rewrites denied blocks before flushing.
func (rw *Rewriter) RewriteStreaming(ctx context.Context, upstream io.Reader, downstream http.ResponseWriter) error {
	flusher, ok := downstream.(http.Flusher)
	if !ok {
		return fmt.Errorf("downstream does not support flushing")
	}

	// Buffer all SSE events.
	events, err := parseSSEEvents(upstream)
	if err != nil {
		return fmt.Errorf("parse SSE events: %w", err)
	}

	// Reconstruct tool_use blocks from the stream.
	type toolBlock struct {
		index    int
		id       string
		name     string
		inputBuf strings.Builder
	}
	toolBlocks := make(map[int]*toolBlock)

	for _, ev := range events {
		switch ev.Event {
		case EventContentBlockStart:
			var start StreamContentBlockStart
			if err := json.Unmarshal([]byte(ev.Data), &start); err != nil {
				continue
			}
			if start.ContentBlock.Type == "tool_use" {
				toolBlocks[start.Index] = &toolBlock{
					index: start.Index,
					id:    start.ContentBlock.ID,
					name:  start.ContentBlock.Name,
				}
			}

		case EventContentBlockDelta:
			var delta StreamContentBlockDelta
			if err := json.Unmarshal([]byte(ev.Data), &delta); err != nil {
				continue
			}
			if tb, ok := toolBlocks[delta.Index]; ok && delta.Delta.Type == "input_json_delta" {
				tb.inputBuf.WriteString(delta.Delta.PartialJSON)
			}
		}
	}

	// Check permissions for each tool_use block.
	denied := make(map[int]string) // index → denial reason
	for idx, tb := range toolBlocks {
		input := json.RawMessage(tb.inputBuf.String())
		if len(input) == 0 {
			input = json.RawMessage("{}")
		}
		result := rw.checker.CheckToolUse(ctx, tb.name, input)
		if !result.Allowed {
			denied[idx] = fmt.Sprintf("[TOOL DENIED] %s: %s", tb.name, result.Reason)
			debuglog.Printf("rewriter: streaming denied tool_use %s (id=%s): %s", tb.name, tb.id, result.Reason)
		}
	}

	if len(denied) == 0 {
		// No denials — flush all events as-is.
		for _, ev := range events {
			if err := writeSSEEvent(downstream, ev); err != nil {
				return fmt.Errorf("write SSE event: %w", err)
			}
		}
		flusher.Flush()
		return nil
	}

	// Check if ALL tool_use blocks are denied.
	allDenied := len(denied) == len(toolBlocks)

	// Rewrite the event stream, replacing denied tool_use blocks.
	for _, ev := range events {
		var writeErr error
		switch ev.Event {
		case EventContentBlockStart:
			var start StreamContentBlockStart
			if err := json.Unmarshal([]byte(ev.Data), &start); err != nil {
				writeErr = writeSSEEvent(downstream, ev)
			} else if reason, isDenied := denied[start.Index]; isDenied {
				// Replace tool_use content_block_start with text content_block_start.
				start.ContentBlock = ContentBlock{Type: "text", Text: reason}
				data, _ := json.Marshal(start)
				writeErr = writeSSEEvent(downstream, SSEEvent{Event: ev.Event, Data: string(data)})
			} else {
				writeErr = writeSSEEvent(downstream, ev)
			}

		case EventContentBlockDelta:
			var delta StreamContentBlockDelta
			if err := json.Unmarshal([]byte(ev.Data), &delta); err != nil {
				writeErr = writeSSEEvent(downstream, ev)
			} else if _, isDenied := denied[delta.Index]; isDenied {
				// Skip all deltas for denied blocks (text was already set in start).
				continue
			} else {
				writeErr = writeSSEEvent(downstream, ev)
			}

		case EventContentBlockStop:
			// Always pass through stop events.
			writeErr = writeSSEEvent(downstream, ev)

		case EventMessageDelta:
			if allDenied {
				// Change stop_reason from "tool_use" to "end_turn".
				var md StreamMessageDelta
				if err := json.Unmarshal([]byte(ev.Data), &md); err == nil {
					if md.Delta.StopReason != nil && *md.Delta.StopReason == "tool_use" {
						endTurn := "end_turn"
						md.Delta.StopReason = &endTurn
						data, _ := json.Marshal(md)
						writeErr = writeSSEEvent(downstream, SSEEvent{Event: ev.Event, Data: string(data)})
						if writeErr != nil {
							return fmt.Errorf("write SSE event: %w", writeErr)
						}
						continue
					}
				}
			}
			writeErr = writeSSEEvent(downstream, ev)

		default:
			writeErr = writeSSEEvent(downstream, ev)
		}
		if writeErr != nil {
			return fmt.Errorf("write SSE event: %w", writeErr)
		}
	}

	flusher.Flush()
	return nil
}

// parseSSEEvents reads all SSE events from a reader.
func parseSSEEvents(r io.Reader) ([]SSEEvent, error) {
	var events []SSEEvent
	scanner := bufio.NewScanner(r)
	// Increase buffer size for large events.
	scanner.Buffer(make([]byte, 0, 1024*1024), 10*1024*1024)

	var currentEvent string
	var dataLines []string

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			// Empty line = end of event.
			if currentEvent != "" || len(dataLines) > 0 {
				events = append(events, SSEEvent{
					Event: currentEvent,
					Data:  strings.Join(dataLines, "\n"),
				})
				currentEvent = ""
				dataLines = nil
			}
			continue
		}

		if strings.HasPrefix(line, "event: ") {
			currentEvent = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			dataLines = append(dataLines, strings.TrimPrefix(line, "data: "))
		} else if line == "data:" {
			dataLines = append(dataLines, "")
		}
	}

	// Flush any remaining event.
	if currentEvent != "" || len(dataLines) > 0 {
		events = append(events, SSEEvent{
			Event: currentEvent,
			Data:  strings.Join(dataLines, "\n"),
		})
	}

	if err := scanner.Err(); err != nil {
		return events, err
	}
	return events, nil
}

// writeSSEEvent writes a single SSE event to the writer.
func writeSSEEvent(w io.Writer, ev SSEEvent) error {
	var buf bytes.Buffer
	if ev.Event != "" {
		buf.WriteString("event: ")
		buf.WriteString(ev.Event)
		buf.WriteByte('\n')
	}
	buf.WriteString("data: ")
	buf.WriteString(ev.Data)
	buf.WriteByte('\n')
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}
