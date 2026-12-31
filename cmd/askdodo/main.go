// Command askdodo provides catalog discovery and explicitly authorized video operations.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/askdodo-ai/askdodo-cli/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := app.Run(ctx, os.Args, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
