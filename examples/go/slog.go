package main

import (
	"log/slog"
	"os"
)

type slogLogger struct{ l *slog.Logger }

func (s slogLogger) Debug(msg string, kv ...any) { s.l.Debug(msg, kv...) }
func (s slogLogger) Info(msg string, kv ...any)  { s.l.Info(msg, kv...) }
func (s slogLogger) Warn(msg string, kv ...any)  { s.l.Warn(msg, kv...) }
func (s slogLogger) Error(msg string, err error, kv ...any) {
	s.l.Error(msg, append([]any{"err", err}, kv...)...)
}
func (s slogLogger) With(component string) logger {
	return slogLogger{s.l.With("component", component)}
}

func newSlogText(c *clock) logger {
	return slogLogger{slog.New(slog.NewTextHandler(os.Stdout, slogOptions(c)))}
}

func newSlogJSON(c *clock) logger {
	return slogLogger{slog.New(slog.NewJSONHandler(os.Stdout, slogOptions(c)))}
}

// newSlogDefault uses the package-level slog logger, which writes through
// stdlib log and cannot be given a clock.
func newSlogDefault(*clock) logger {
	slog.SetLogLoggerLevel(slog.LevelDebug)
	return slogLogger{slog.Default()}
}

func slogOptions(c *clock) *slog.HandlerOptions {
	return &slog.HandlerOptions{
		Level: slog.LevelDebug,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				a.Value = slog.TimeValue(c.Now())
			}
			return a
		},
	}
}
