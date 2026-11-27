package main

import (
	"fmt"

	"github.com/sirupsen/logrus"
)

type clockHook struct{ c *clock }

func (clockHook) Levels() []logrus.Level { return logrus.AllLevels }

func (h clockHook) Fire(e *logrus.Entry) error {
	e.Time = h.c.Now()
	return nil
}

type logrusLogger struct{ e *logrus.Entry }

func newLogrusLogger(c *clock) logger {
	l := logrus.New()
	l.SetLevel(logrus.DebugLevel)
	l.AddHook(clockHook{c})
	return logrusLogger{logrus.NewEntry(l)}
}

func (r logrusLogger) Debug(msg string, kv ...any) { r.e.WithFields(fields(kv)).Debug(msg) }
func (r logrusLogger) Info(msg string, kv ...any)  { r.e.WithFields(fields(kv)).Info(msg) }
func (r logrusLogger) Warn(msg string, kv ...any)  { r.e.WithFields(fields(kv)).Warn(msg) }
func (r logrusLogger) Error(msg string, err error, kv ...any) {
	r.e.WithError(err).WithFields(fields(kv)).Error(msg)
}
func (r logrusLogger) With(component string) logger {
	return logrusLogger{r.e.WithField("component", component)}
}

func fields(kv []any) logrus.Fields {
	f := make(logrus.Fields, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		f[fmt.Sprint(kv[i])] = kv[i+1]
	}
	return f
}
