package main

import (
	"fmt"
	"log"
	"strings"
)

// stdLogger logs the way stdlib log users do: no levels, ad hoc prefixes.
type stdLogger struct{}

func newStdLogger(*clock) logger { return stdLogger{} }

func (stdLogger) Debug(msg string, kv ...any) { log.Print("DEBUG: " + msg + pairs(kv)) }
func (stdLogger) Info(msg string, kv ...any)  { log.Print(msg + pairs(kv)) }
func (stdLogger) Warn(msg string, kv ...any)  { log.Print("WARN: " + msg + pairs(kv)) }
func (stdLogger) Error(msg string, err error, kv ...any) {
	log.Printf("ERROR: %s: %v%s", msg, err, pairs(kv))
}
func (s stdLogger) With(string) logger { return s }

func pairs(kv []any) string {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, " %v=%v", kv[i], kv[i+1])
	}
	return b.String()
}
