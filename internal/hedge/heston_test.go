package hedge

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestHestonFullTruncationStep(t *testing.T) {
	p := FixedHestonParameters()
	logSpot, variance := p.step(0, 0.04, 0.25, 1, -2)
	near(t, logSpot, 0.1025, 1e-15)
	near(t, variance, -0.02, 1e-15)
	// The next step ignores both shocks while provisional variance is
	// negative. It recovers by drift from that value, rather than from zero.
	logSpot, variance = p.step(logSpot, variance, 0.25, 15, -15)
	near(t, logSpot, 0.11, 1e-15)
	near(t, variance, 0, 1e-15)
	logSpot, variance = p.step(0, 0.09, 0.25, 0, 0)
	near(t, logSpot, -0.00375, 1e-15)
	near(t, variance, 0.065, 1e-15)
}

func TestHestonReplayAndPriceReference(t *testing.T) {
	config := DefaultConfig()
	config.Scenarios, config.Steps, config.Workers, config.BatchSize = 611, 126, 3, 96
	first, err := RunHeston(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	config.Workers, config.BatchSize = 1, 127
	second, err := RunHeston(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	first.Config, second.Config = Config{}, Config{}
	first.Timings, second.Timings = Timings{}, Timings{}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("seeded Heston results changed with batch or worker count")
	}
	near(t, first.Premium, 9.242521073959066, 0)
	near(t, first.PriceError, first.MonteCarloPrice.Mean-first.Premium, 0)
	near(t, first.PriceStdError, first.MonteCarloPrice.StdDev/math.Sqrt(611), 0)
	if first.MonteCarloPrice.Count != 611 || len(first.Results) != 9 || first.PriceStdError <= 0 {
		t.Fatalf("unexpected Heston report: %+v", first)
	}
	gbm, err := Run(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	if first.Premium == gbm.Premium || first.MonteCarloPrice == gbm.MonteCarloPrice {
		t.Fatal("Heston must have its own premium and payoff distribution")
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = RunHeston(cancelled, config)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
