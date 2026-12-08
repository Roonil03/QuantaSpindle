// Command qshedge prices a European call and evaluates a discrete hedge ledger.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"

	qs "github.com/Roonil03/QuantaSpindle"
	"github.com/Roonil03/QuantaSpindle/internal/benchmeta"
	"github.com/Roonil03/QuantaSpindle/internal/hedge"
)

type recordMetadata struct {
	SchemaVersion int                     `json:"schema_version"`
	Operation     string                  `json:"operation"`
	Build         benchmeta.BuildIdentity `json:"build"`
	GoVersion     string                  `json:"go"`
	OS            string                  `json:"os"`
	Arch          string                  `json:"arch"`
	GOMAXPROCS    int                     `json:"gomaxprocs"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "qshedge: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output, diagnostics io.Writer) error {
	config := hedge.DefaultConfig()
	flags := flag.NewFlagSet("qshedge", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	model := flags.String("model", "gbm", "CPU path model (gbm)")
	fixture := flags.Bool("fixture", false, "run the deterministic ledger fixture instead of sampling paths")
	flags.IntVar(&config.Scenarios, "paths", config.Scenarios, "number of scenarios")
	flags.IntVar(&config.Steps, "steps", config.Steps, "steps per scenario")
	flags.Uint64Var(&config.Seed, "seed", config.Seed, "scenario seed")
	flags.IntVar(&config.Workers, "workers", config.Workers, "number of CPU path workers")
	flags.IntVar(&config.BatchSize, "batch-size", config.BatchSize, "scenarios per CPU batch")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected positional argument %q", flags.Arg(0))
	}
	if *model != "gbm" {
		return fmt.Errorf("unknown model %q, expected gbm", *model)
	}

	meta := recordMetadata{
		SchemaVersion: 1,
		Build:         benchmeta.IdentifyBuild(debug.ReadBuildInfo()),
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		GOMAXPROCS:    runtime.GOMAXPROCS(0),
	}
	encoder := json.NewEncoder(output)
	if *fixture {
		report, err := hedge.Fixture()
		if err != nil {
			return err
		}
		meta.Operation = "fixture"
		return encoder.Encode(struct {
			recordMetadata
			hedge.FixtureReport
		}{recordMetadata: meta, FixtureReport: report})
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	report, err := hedge.Run(ctx, config)
	runtime.ReadMemStats(&after)
	if err != nil {
		return err
	}
	meta.Operation = "trial"
	return encoder.Encode(struct {
		recordMetadata
		Model            string `json:"model"`
		Backend          string `json:"backend"`
		GoAllocatedBytes uint64 `json:"go_allocated_bytes"`
		GoAllocations    uint64 `json:"go_allocations"`
		hedge.Report
	}{
		recordMetadata:   meta,
		Model:            *model,
		Backend:          qs.CPU{}.Name(),
		GoAllocatedBytes: after.TotalAlloc - before.TotalAlloc,
		GoAllocations:    after.Mallocs - before.Mallocs,
		Report:           report,
	})
}
