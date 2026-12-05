package gui

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	qs "github.com/Roonil03/QuantaSpindle"
	"github.com/Roonil03/QuantaSpindle/cuda"
)

func TestSimulateMatchesFullCPUReplay(t *testing.T) {
	ctx := context.Background()
	input := runInput{
		Paths:        2*histogramSampleLimit - 1,
		Steps:        9,
		Seed:         "18446744073709551615",
		InitialPrice: 73,
		Drift:        -0.04,
		Volatility:   0.27,
		Backend:      "cpu",
	}
	got, err := simulate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	cfg := qs.DefaultConfig()
	cfg.Paths, cfg.Steps, cfg.Seed = input.Paths, input.Steps, math.MaxUint64
	cfg.Assets[0] = qs.Asset{Name: "asset", InitialPrice: 73, Mu: -0.04, Sigma: 0.27}
	var sample []float64
	want, err := qs.Run(ctx, cfg, qs.CPU{}, func(s qs.Scenario) error {
		if s.ID%2 == 0 {
			sample = append(sample, s.Returns[0])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Backend != want.Backend || got.Scenarios != want.Scenarios ||
		got.MeanReturn != want.MeanReturns[0] || got.MeanRealizedVolatility != want.MeanRealizedVolatility[0] ||
		got.MeanMaxDrawdown != want.MeanMaxDrawdown[0] {
		t.Fatalf("simulation result %+v, want engine summary %+v", got, want)
	}
	h := got.Histogram
	if h.Plotted != histogramSampleLimit || h.Min != slices.Min(sample) || h.Max != slices.Max(sample) {
		t.Fatalf("histogram %+v, want %d evenly sampled returns in [%g, %g]", h, len(sample), slices.Min(sample), slices.Max(sample))
	}
	if !reflect.DeepEqual(h, returnHistogram(sample)) {
		t.Fatalf("histogram %+v, want bins from the even-numbered scenarios", h)
	}
}

func TestSimulateUsesRequestedBackend(t *testing.T) {
	t.Setenv("QS_CUDA_RUNNER", filepath.Join(t.TempDir(), "missing-cuda-runner"))
	ctx := context.Background()
	input := runInput{Paths: 3, Steps: 2, Seed: "0", InitialPrice: 100, Volatility: 0.2, Backend: "cpu"}
	cpu, err := simulate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Backend = "auto"
	auto, err := simulate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(auto, cpu) || auto.Backend != (qs.CPU{}).Name() || auto.Histogram.Plotted != input.Paths {
		t.Fatalf("auto = %+v, CPU = %+v", auto, cpu)
	}
	input.Backend = "cuda"
	if _, err := simulate(ctx, input); !errors.Is(err, cuda.ErrUnavailable) {
		t.Fatalf("pinned CUDA returned %v, want CUDA unavailable", err)
	}
	input.Backend = "cpu"
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := simulate(canceled, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled simulation returned %v", err)
	}
}

func TestSimulateValidatesInputs(t *testing.T) {
	valid := runInput{Paths: 1, Steps: 1, Seed: "1", InitialPrice: 100, Backend: "cpu"}
	for _, tc := range []struct {
		field  string
		change func(*runInput)
	}{
		{"paths", func(input *runInput) { input.Paths = 0 }},
		{"steps", func(input *runInput) { input.Steps = -1 }},
		{"seed", func(input *runInput) { input.Seed = "18446744073709551616" }},
		{"price", func(input *runInput) { input.InitialPrice = 0 }},
		{"drift", func(input *runInput) { input.Drift = math.Inf(1) }},
		{"volatility", func(input *runInput) { input.Volatility = -1 }},
		{"backend", func(input *runInput) { input.Backend = "other" }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			input := valid
			tc.change(&input)
			if _, err := simulate(context.Background(), input); !errors.Is(err, errInvalidInput) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("invalid %s returned %v", tc.field, err)
			}
		})
	}
}

func TestReturnHistogramEndpoints(t *testing.T) {
	constant := returnHistogram([]float64{0.01, 0.01})
	if constant.Min != 0.01 || constant.Max != 0.01 || constant.Plotted != 2 || !slices.Equal(constant.Counts, []int{2}) {
		t.Fatalf("constant histogram = %+v", constant)
	}
	for _, values := range [][]float64{
		{-1, math.MaxFloat64 / 2, math.MaxFloat64},
		{0, math.SmallestNonzeroFloat64},
		{math.Nextafter(math.MaxFloat64, 0), math.MaxFloat64},
	} {
		h := returnHistogram(values)
		total := 0
		for _, count := range h.Counts {
			total += count
		}
		if h.Min != values[0] || h.Max != values[len(values)-1] || total != len(values) || h.Counts[0] != 1 || h.Counts[len(h.Counts)-1] != 1 {
			t.Fatalf("histogram of %v = %+v", values, h)
		}
	}
}
