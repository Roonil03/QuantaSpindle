package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	qs "github.com/Roonil03/QuantaSpindle"
	"github.com/Roonil03/QuantaSpindle/cuda"
	"github.com/Roonil03/QuantaSpindle/hybrid"
)

const (
	maxRunPaths          = 500_000
	maxRunSteps          = 1_000_000
	maxRunUpdates        = 128_000_000
	maxCPUWorkers        = 8
	cpuBatchSize         = 64
	maxCUDABatchSize     = 16_384
	maxCUDABatchUpdates  = 4_194_304
	histogramSampleLimit = 4096
)

var errInvalidInput = errors.New("invalid simulation input")

type runInput struct {
	Paths        int     `json:"paths"`
	Steps        int     `json:"steps"`
	Seed         string  `json:"seed"`
	InitialPrice float64 `json:"initialPrice"`
	Drift        float64 `json:"drift"`
	Volatility   float64 `json:"volatility"`
	Backend      string  `json:"backend"`
}

type runResult struct {
	Backend                string    `json:"backend"`
	Scenarios              uint64    `json:"scenarios"`
	MeanReturn             float64   `json:"meanReturn"`
	MeanRealizedVolatility float64   `json:"meanRealizedVolatility"`
	MeanMaxDrawdown        float64   `json:"meanMaxDrawdown"`
	Histogram              histogram `json:"histogram"`
}

type histogram struct {
	Counts  []int   `json:"counts"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Plotted int     `json:"plotted"`
}

func simulate(ctx context.Context, input runInput) (runResult, error) {
	if input.Paths < 1 || input.Paths > maxRunPaths {
		return runResult{}, fmt.Errorf("%w: paths must be in [1,%d]", errInvalidInput, maxRunPaths)
	}
	if input.Steps < 1 || input.Steps > maxRunSteps {
		return runResult{}, fmt.Errorf("%w: steps must be in [1,%d]", errInvalidInput, maxRunSteps)
	}
	if input.Paths > maxRunUpdates/input.Steps {
		return runResult{}, fmt.Errorf("%w: paths multiplied by steps must not exceed %d", errInvalidInput, maxRunUpdates)
	}
	seed, err := strconv.ParseUint(strings.TrimSpace(input.Seed), 10, 64)
	if err != nil {
		return runResult{}, fmt.Errorf("%w: seed must be an unsigned 64-bit decimal integer", errInvalidInput)
	}
	cfg := qs.DefaultConfig()
	cfg.Paths = input.Paths
	cfg.Steps = input.Steps
	cfg.Seed = seed
	// Keep only a bounded wave of terminal results in either backend.
	cfg.StorePaths = false
	cfg.Workers = min(cfg.Workers, maxCPUWorkers)
	cfg.BatchSize = cpuBatchSize
	cfg.Assets[0].InitialPrice = input.InitialPrice
	cfg.Assets[0].Mu = input.Drift
	cfg.Assets[0].Sigma = input.Volatility
	if err := cfg.Validate(); err != nil {
		return runResult{}, fmt.Errorf("%w: %w", errInvalidInput, err)
	}

	// The ordered sink lets us sample evenly across scenario IDs while keeping
	// the full-run, ordered summary from the engine.
	lastID := uint64(cfg.Paths - 1)
	sampleSize := min(cfg.Paths, histogramSampleLimit)
	divisor := uint64(max(1, sampleSize-1))
	returns := make([]float64, 0, sampleSize)
	var nextID uint64
	sink := func(s qs.Scenario) error {
		if s.ID == nextID {
			returns = append(returns, s.Returns[0])
			nextID = uint64(len(returns)) * lastID / divisor
		}
		return nil
	}

	var summary qs.RunSummary
	cudaBatchSize := min(maxCUDABatchSize, maxCUDABatchUpdates/cfg.Steps)
	switch input.Backend {
	case "auto":
		summary, _, err = hybrid.Run(ctx, cfg, hybrid.Options{CUDAWorkers: 1, CUDABatchSize: cudaBatchSize}, sink)
	case "cpu":
		summary, err = qs.Run(ctx, cfg, qs.CPU{}, sink)
	case "cuda":
		cfg.Workers = 1
		cfg.BatchSize = cudaBatchSize
		summary, err = qs.Run(ctx, cfg, &cuda.Backend{}, sink)
	default:
		return runResult{}, fmt.Errorf("%w: unknown backend %q, use auto, cpu or cuda", errInvalidInput, input.Backend)
	}
	if err != nil {
		return runResult{}, err
	}
	return runResult{
		Backend:                summary.Backend,
		Scenarios:              summary.Scenarios,
		MeanReturn:             summary.MeanReturns[0],
		MeanRealizedVolatility: summary.MeanRealizedVolatility[0],
		MeanMaxDrawdown:        summary.MeanMaxDrawdown[0],
		Histogram:              returnHistogram(returns),
	}, nil
}

// returnHistogram takes a nonempty sample of validated simple returns.
func returnHistogram(returns []float64) histogram {
	h := histogram{Min: slices.Min(returns), Max: slices.Max(returns), Plotted: len(returns)}
	if h.Min == h.Max {
		h.Counts = []int{h.Plotted}
		return h
	}
	const bins = 24
	h.Counts = make([]int, bins)
	span := h.Max - h.Min
	for _, value := range returns {
		// Divide before scaling to avoid overflow on large positive returns.
		bin := int((value - h.Min) / span * bins)
		h.Counts[min(bin, bins-1)]++
	}
	return h
}
