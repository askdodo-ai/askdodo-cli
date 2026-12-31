package commands

import (
	"context"
	"fmt"
	"io"

	"github.com/urfave/cli/v3"
)

func globalFlags(version string, stdout io.Writer) []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{Name: "json", Usage: "Output one strict JSON document"},
		&cli.StringFlag{Name: "catalog-file", Usage: "Explicit offline snapshot path"},
		&cli.StringFlag{Name: "catalog-source", Usage: "Supply missing original snapshot source"},
		&cli.StringFlag{Name: "catalog-fetched-at", Usage: "Supply missing original snapshot ISO 8601 timestamp"},
		&cli.BoolFlag{
			Name:  "version",
			Usage: "Print version",
			Action: func(_ context.Context, _ *cli.Command, enabled bool) error {
				if !enabled {
					return nil
				}
				fmt.Fprintln(stdout, "askdodo "+version)
				return ErrDisplayed
			},
		},
	}
}

func privacyFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{Name: "require-zdr", Usage: "Require declared zero data retention"},
		&cli.BoolFlag{Name: "require-tee", Usage: "Require a declared trusted execution environment"},
	}
}

func modelFlags() []cli.Flag {
	flags := []cli.Flag{
		&cli.StringFlag{
			Name: "type", Value: "all", Usage: "text, video, image, or audio (default: text and video)",
			Validator: func(v string) error { return enum(v, "text", "video", "image", "audio", "all") },
		},
		&cli.StringFlag{Name: "search", Usage: "Search model IDs or names"},
	}
	return append(flags, privacyFlags()...)
}

func countFlag(name, fallback string, positive, required bool) cli.Flag {
	return &cli.StringFlag{
		Name:      name,
		Value:     fallback,
		Required:  required,
		Usage:     "Workload count (decimal integer)",
		Validator: func(value string) error { _, err := count(value, positive); return err },
	}
}

func budgetFlag() cli.Flag {
	return &cli.StringFlag{Name: "budget-usd", Usage: "Compare the total to this USD budget"}
}

func videoFlags() []cli.Flag {
	return []cli.Flag{
		budgetFlag(),
		&cli.IntSliceFlag{
			Name: "seconds", Value: []int{5}, Config: cli.IntegerConfig{Base: 10},
			Usage: "Exact duration; repeat for independent scenarios",
		},
		&cli.StringFlag{Name: "resolution", Value: "720p"},
		&cli.StringFlag{Name: "aspect-ratio", Value: "16:9"},
		&cli.StringFlag{
			Name: "audio", Value: "on",
			Validator: func(v string) error { return enum(v, "on", "off") },
		},
		countFlag("clips", "1", true, false),
	}
}

func textFlags() []cli.Flag {
	flags := []cli.Flag{
		budgetFlag(),
		countFlag("input-tokens", "", false, true),
		countFlag("output-tokens", "", false, true),
		countFlag("requests", "1", true, false),
	}
	return append(flags, privacyFlags()...)
}
