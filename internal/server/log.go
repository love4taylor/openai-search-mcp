package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// newLogger creates a unified, compact slog.Logger writing to stderr.
func newLogger() *slog.Logger {
	return slog.New(&cleanHandler{
		w:     os.Stderr,
		level: slog.LevelInfo,
	})
}

// cleanHandler produces compact, human-readable logs.
//
// Suppresses noise:
//   - mcp.request for initialize / tools/list (protocol handshake)
//   - mcp.protocol.version attribute (always the same)
//   - outcome=ok (only show errors)
//
// Transforms:
//   - duration_s (seconds) → duration with unit (e.g. 37µs, 7.2s)
type cleanHandler struct {
	mu    sync.Mutex
	w     io.Writer
	level slog.Level
	attrs []slog.Attr
}

func (h *cleanHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

func (h *cleanHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	msg := r.Message

	// Suppress entire records: protocol handshake and duplicate tool logs.
	if msg == "mcp.request" && hasMethod(r, "initialize", "tools/list", "tools/call") {
		return nil
	}
	if msg == "mcp.tool" {
		return nil
	}

	var b strings.Builder

	// Timestamp: HH:MM:SS
	b.WriteString(r.Time.Format("15:04:05"))
	b.WriteByte(' ')

	// Level: 3-letter code
	b.WriteString(levelCode(r.Level))
	b.WriteByte(' ')

	// Message
	b.WriteString(msg)

	// Pre-attrs (from WithAttrs)
	for _, a := range h.attrs {
		writeAttr(&b, a)
	}

	// Record attrs
	r.Attrs(func(a slog.Attr) bool {
		// Drop noise attrs.
		if a.Key == "mcp.protocol.version" {
			return true
		}
		if a.Key == "outcome" && a.Value.Kind() == slog.KindString && a.Value.String() == "ok" {
			return true
		}

		// Convert duration_s → duration with unit.
		if a.Key == "duration_s" && a.Value.Kind() == slog.KindFloat64 {
			ms := a.Value.Float64() * 1000
			b.WriteString(fmt.Sprintf(" duration=%s", formatMs(ms)))
			return true
		}

		writeAttr(&b, a)
		return true
	})

	b.WriteByte('\n')
	_, err := io.WriteString(h.w, b.String())
	return err
}

func (h *cleanHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &cleanHandler{
		w:     h.w,
		level: h.level,
		attrs: append(append([]slog.Attr{}, h.attrs...), attrs...),
	}
}

func (h *cleanHandler) WithGroup(name string) slog.Handler {
	return &cleanHandler{
		w:     h.w,
		level: h.level,
		attrs: append([]slog.Attr{}, h.attrs...),
	}
}

// hasMethod checks if the record has mcp.method attr matching any of the given values.
func hasMethod(r slog.Record, methods ...string) bool {
	found := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "mcp.method" && a.Value.Kind() == slog.KindString {
			for _, m := range methods {
				if a.Value.String() == m {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func levelCode(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "ERR"
	case l >= slog.LevelWarn:
		return "WRN"
	case l >= slog.LevelInfo:
		return "INF"
	default:
		return "DBG"
	}
}

func writeAttr(b *strings.Builder, a slog.Attr) {
	val := attrString(a)
	if val == "" {
		return
	}
	fmt.Fprintf(b, " %s=%s", a.Key, val)
}

func attrString(a slog.Attr) string {
	switch a.Value.Kind() {
	case slog.KindString:
		return a.Value.String()
	case slog.KindInt64:
		return fmt.Sprintf("%d", a.Value.Int64())
	case slog.KindFloat64:
		return formatFloat(a.Value.Float64())
	case slog.KindBool:
		if a.Value.Bool() {
			return "true"
		}
		return "false"
	case slog.KindDuration:
		return formatDuration(a.Value.Duration())
	default:
		return a.Value.String()
	}
}

func formatFloat(f float64) string {
	if f > 0 && f < 1 {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
	}
	s := fmt.Sprintf("%.6f", f)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func formatMs(ms float64) string {
	if ms >= 1 {
		return fmt.Sprintf("%.2fms", ms)
	}
	us := ms * 1000
	return fmt.Sprintf("%.0fµs", us)
}

func formatDuration(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	if d >= time.Millisecond {
		return fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000)
	}
	return fmt.Sprintf("%.0fµs", float64(d.Nanoseconds())/1000)
}
