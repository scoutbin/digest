package main

import (
	_ "embed"
	"os"
	"time"

	"github.com/scoutbin/digest/internal/app"
	"github.com/scoutbin/spine"
)

//go:embed spine.json
var manifest []byte

func main() {
	env := spine.OSEnv()
	os.Exit(spine.RunWithDefault(spine.MustLoad(manifest), env, os.Args[1:], app.Command(env, os.Stdin, time.Now)))
}
