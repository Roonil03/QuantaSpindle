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

type priceReference struct {
	Method      string `json:"method"`
	Source      string `json:"source"`
	Version     string `json:"version,omitempty"`
	Integration string `json:"integration,omitempty"`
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
	model := flags.String("model", "gbm", "CPU path model (gbm or heston)")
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
	runModel := hedge.Run
	backend := qs.CPU{}.Name()
	reference := priceReference{Method: "black-scholes", Source: "https://doi.org/10.1086/260062"}
	var hestonParameters *hedge.HestonParameters
	switch *model {
	case "gbm":
	case "heston":
		if *fixture {
			return errors.New("the deterministic fixture does not use Heston paths")
		}
		runModel = hedge.RunHeston
		backend = hedge.HestonBackend
		parameters := hedge.FixedHestonParameters()
		hestonParameters = &parameters
		reference = priceReference{
			Method: "quantlib-analytic-heston", Version: "1.40", Integration: "gatheral-gauss-laguerre-144",
			Source: "https://github.com/lballabio/QuantLib/blob/v1.40/ql/pricingengines/vanilla/analytichestonengine.hpp",
		}
	default:
		return fmt.Errorf("unknown model %q, expected gbm or heston", *model)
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
	report, err := runModel(ctx, config)
	runtime.ReadMemStats(&after)
	if err != nil {
		return err
	}
	meta.Operation = "trial"
	return encoder.Encode(struct {
		recordMetadata
		Model            string                  `json:"model"`
		Backend          string                  `json:"backend"`
		ModelParameters  *hedge.HestonParameters `json:"model_parameters,omitempty"`
		PriceReference   priceReference          `json:"price_reference"`
		GoAllocatedBytes uint64                  `json:"go_allocated_bytes"`
		GoAllocations    uint64                  `json:"go_allocations"`
		hedge.Report
	}{
		recordMetadata:   meta,
		Model:            *model,
		Backend:          backend,
		ModelParameters:  hestonParameters,
		PriceReference:   reference,
		GoAllocatedBytes: after.TotalAlloc - before.TotalAlloc,
		GoAllocations:    after.Mallocs - before.Mallocs,
		Report:           report,
	})
}
