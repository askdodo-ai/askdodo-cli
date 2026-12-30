// Command askdodo queries public model catalogs without credentials or paid requests.
package main

import (
	"context"
	"os"

	"github.com/askdodo-ai/askdodo-cli/internal/app"
)

func main() {
	os.Exit(app.Run(context.Background(), os.Args, os.Stdout, os.Stderr))
}
