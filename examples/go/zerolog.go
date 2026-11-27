package main

import (
	"os"

	"github.com/rs/zerolog"
)

type zerologLogger struct{ l zerolog.Logger }

func newZerologLogger(c *clock) logger {
	zerolog.TimestampFunc = c.Now
	return zerologLogger{zerolog.New(os.Stdout).With().Timestamp().Logger()}
}

func (z zerologLogger) Debug(msg string, kv ...any) { z.l.Debug().Fields(kv).Msg(msg) }
func (z zerologLogger) Info(msg string, kv ...any)  { z.l.Info().Fields(kv).Msg(msg) }
func (z zerologLogger) Warn(msg string, kv ...any)  { z.l.Warn().Fields(kv).Msg(msg) }
func (z zerologLogger) Error(msg string, err error, kv ...any) {
	z.l.Error().Err(err).Fields(kv).Msg(msg)
}
func (z zerologLogger) With(component string) logger {
	return zerologLogger{z.l.With().Str("component", component).Logger()}
}
