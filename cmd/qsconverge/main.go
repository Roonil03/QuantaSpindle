// Command qsconverge measures paired Heston grid differences for a fixed hedge.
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

	"github.com/Roonil03/QuantaSpindle/internal/benchmeta"
	"github.com/Roonil03/QuantaSpindle/internal/hedge"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "qsconverge: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output, diagnostics io.Writer) error {
	c := hedge.DefaultConvergenceConfig()
	flags := flag.NewFlagSet("qsconverge", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.IntVar(&c.PathsPerBlock, "paths-per-block", c.PathsPerBlock, "paired paths per independent seed block")
	flags.IntVar(&c.Blocks, "blocks", c.Blocks, "number of independent seed blocks")
	flags.Uint64Var(&c.FirstSeed, "first-seed", c.FirstSeed, "first of the consecutive master seeds")
	flags.IntVar(&c.Workers, "workers", c.Workers, "CPU path workers")
	flags.Float64Var(&c.CostBPS, "cost-bps", c.CostBPS, "one-way fee in basis points on every stock trade")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected positional argument %q", flags.Arg(0))
	}
	report, err := hedge.RunConvergence(ctx, c)
	if err != nil {
		return err
	}
	record := struct {
		SchemaVersion  int                     `json:"schema_version"`
		Operation      string                  `json:"operation"`
		Backend        string                  `json:"backend"`
		PriceReference string                  `json:"price_reference"`
		Build          benchmeta.BuildIdentity `json:"build"`
		Go             string                  `json:"go"`
		OS             string                  `json:"os"`
		Arch           string                  `json:"arch"`
		GOMAXPROCS     int                     `json:"gomaxprocs"`
		hedge.ConvergenceReport
	}{
		SchemaVersion: 1, Operation: "heston_nested_grid_convergence", Backend: hedge.HestonBackend,
		PriceReference: "QuantLib 1.40 AnalyticHestonEngine (Gatheral, Gauss-Laguerre 144)",
		Build:          benchmeta.IdentifyBuild(debug.ReadBuildInfo()), Go: runtime.Version(),
		OS: runtime.GOOS, Arch: runtime.GOARCH, GOMAXPROCS: runtime.GOMAXPROCS(0),
		ConvergenceReport: report,
	}
	return json.NewEncoder(output).Encode(record)
}
