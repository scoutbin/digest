package main

import (
	"time"

	"go.uber.org/zap"
)

type zapClock struct{ *clock }

func (zapClock) NewTicker(d time.Duration) *time.Ticker { return time.NewTicker(d) }

type zapLogger struct{ l *zap.SugaredLogger }

func newZapLogger(c *clock) logger {
	cfg := zap.NewProductionConfig()
	cfg.Level = zap.NewAtomicLevelAt(zap.DebugLevel)
	l, err := cfg.Build(zap.WithClock(zapClock{c}), zap.AddCallerSkip(1))
	if err != nil {
		panic(err)
	}
	return zapLogger{l.Sugar()}
}

func (z zapLogger) Debug(msg string, kv ...any) { z.l.Debugw(msg, kv...) }
func (z zapLogger) Info(msg string, kv ...any)  { z.l.Infow(msg, kv...) }
func (z zapLogger) Warn(msg string, kv ...any)  { z.l.Warnw(msg, kv...) }
func (z zapLogger) Error(msg string, err error, kv ...any) {
	z.l.Errorw(msg, append([]any{zap.Error(err)}, kv...)...)
}
func (z zapLogger) With(component string) logger { return zapLogger{z.l.Named(component)} }
