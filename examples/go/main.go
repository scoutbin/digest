package main

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

var stacks = map[string]func(*clock) logger{
	"log":         newStdLogger,
	"slog-text":   newSlogText,
	"slog-json":   newSlogJSON,
	"zap":         newZapLogger,
	"zerolog":     newZerologLogger,
	"logrus":      newLogrusLogger,
	"custom":      newCustomLogger,
	"panic-crash": newSlogDefault,
}

func main() {
	// Docker does not preserve order between stdout and stderr, so send
	// stderr (including the runtime's panic output) down stdout.
	if err := unix.Dup2(1, 2); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: example <stack>")
		os.Exit(2)
	}
	name := os.Args[1]
	newLogger, ok := stacks[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown stack %q\n", name)
		os.Exit(2)
	}

	m := &metrics{}
	if strings.HasSuffix(name, "-crash") {
		m = nil
	}
	if err := run(newLogger(newClock()), m); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
