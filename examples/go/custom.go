package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// teamHandler is a hand-rolled slog handler in the style of
// "12:00:00.000 WRN payments > message {key=value, key=value}".
type teamHandler struct {
	w         io.Writer
	mu        *sync.Mutex
	clock     *clock
	component string
	attrs     []slog.Attr
}

func newCustomLogger(c *clock) logger {
	return slogLogger{slog.New(&teamHandler{w: os.Stdout, mu: &sync.Mutex{}, clock: c, component: "main"})}
}

func (h *teamHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *teamHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := append([]string{}, formatAttrs(h.attrs)...)
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, formatAttrs([]slog.Attr{a})...)
		return true
	})
	line := fmt.Sprintf("%s %s %s > %s", h.clock.Now().Format("15:04:05.000"), levelTag(r.Level), h.component, r.Message)
	if len(attrs) > 0 {
		line += " {" + strings.Join(attrs, ", ") + "}"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, line+"\n")
	return err
}

func (h *teamHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append([]slog.Attr{}, h.attrs...)
	for _, a := range attrs {
		if a.Key == "component" {
			next.component = a.Value.String()
			continue
		}
		next.attrs = append(next.attrs, a)
	}
	return &next
}

func (h *teamHandler) WithGroup(string) slog.Handler { return h }

func formatAttrs(attrs []slog.Attr) []string {
	out := make([]string, len(attrs))
	for i, a := range attrs {
		out[i] = a.Key + "=" + a.Value.String()
	}
	return out
}

func levelTag(l slog.Level) string {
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
