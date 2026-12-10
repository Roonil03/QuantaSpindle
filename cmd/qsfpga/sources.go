package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	qs "github.com/Roonil03/QuantaSpindle"
	"github.com/Roonil03/QuantaSpindle/fpga"
)

type lossSource func(ctx context.Context, offset uint64, count int) ([]float64, error)

func newSource(opts options, input io.Reader) (string, lossSource) {
	switch opts.source {
	case "stdin":
		return "stdin-lines-v1", stdinSource(input)
	case "portfolio":
		return "portfolio-v1/" + (qs.CPU{}).Name(), portfolioSource(opts.paths, opts.seed)
	default:
		return "synthetic-pcg-v1", syntheticSource(opts.source, opts.seed)
	}
}

func stdinSource(input io.Reader) lossSource {
	scanner := bufio.NewScanner(input)
	var line uint64
	type batch struct {
		values []float64
		err    error
	}
	return func(ctx context.Context, _ uint64, count int) ([]float64, error) {
		// Reading from a console or pipe can block. Stop waiting on cancellation.
		// The source is discarded when a job returns an error.
		done := make(chan batch, 1)
		go func() {
			values := make([]float64, 0, count)
			for len(values) < count && ctx.Err() == nil && scanner.Scan() {
				line++
				token := strings.TrimSpace(scanner.Text())
				if token == "" {
					continue
				}
				value, err := strconv.ParseFloat(token, 64)
				if err != nil {
					done <- batch{err: fmt.Errorf("stdin line %d: expected one floating-point loss: %w", line, err)}
					return
				}
				values = append(values, value)
			}
			if err := scanner.Err(); err != nil {
				done <- batch{err: fmt.Errorf("read stdin after line %d: %w", line, err)}
				return
			}
			if len(values) == 0 {
				done <- batch{err: io.EOF}
				return
			}
			done <- batch{values: values}
		}()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case result := <-done:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return result.values, result.err
		}
	}
}

func portfolioSource(paths int, seed uint64) lossSource {
	cfg := qs.DefaultConfig()
	cfg.Paths = paths
	cfg.Seed = seed
	cfg.Steps, cfg.DT = 12, 1.0/48
	cfg.Assets = []qs.Asset{
		{Name: "ridge", InitialPrice: 90, Mu: 0.035, Sigma: 0.18},
		{Name: "grove", InitialPrice: 65, Mu: 0.02, Sigma: 0.25},
	}
	cfg.Correlation = [][]float64{{1, 0.35}, {0.35, 1}}
	holdings := []float64{0.5, 0.75}
	initial := []float64{cfg.Assets[0].InitialPrice, cfg.Assets[1].InitialPrice}
	return func(ctx context.Context, offset uint64, count int) ([]float64, error) {
		losses := make([]float64, 0, count)
		_, err := qs.RunRange(ctx, cfg, qs.CPU{}, offset, uint64(count), func(s qs.Scenario) error {
			loss, err := qs.PortfolioLoss(initial, s.FinalPrices, holdings)
			if err != nil {
				return fmt.Errorf("scenario %d: %w", s.ID, err)
			}
			losses = append(losses, loss)
			return nil
		})
		return losses, err
	}
}

func syntheticSource(name string, seed uint64) lossSource {
	rng := rand.New(rand.NewPCG(seed, 0x515350494e444c45))
	ordinary := func() float64 {
		// A bounded, approximately bell-shaped core with a standard deviation of 6.
		sum := -6.0
		for range 12 {
			sum += rng.Float64()
		}
		return 6 * sum
	}
	var sample func() float64
	switch name {
	case "ordinary":
		sample = ordinary
	case "heavy":
		sample = func() float64 {
			if rng.Float64() >= 0.08 {
				return ordinary()
			}
			// Invert a Pareto CDF with shape 2, truncated to [16, 128].
			const lower, upper = 16.0, float64(fpga.MaxLoss)
			const cdfAtUpper = 1 - (lower/upper)*(lower/upper)
			magnitude := lower / math.Sqrt(1-cdfAtUpper*rng.Float64())
			if rng.IntN(2) == 0 {
				return -magnitude
			}
			return magnitude
		}
	case "boundary":
		sample = func() float64 {
			edge := fpga.MinLoss + rng.IntN(fpga.Bins+1)
			if edge == fpga.MinLoss || edge == fpga.MaxLoss {
				return float64(edge)
			}
			quarterQuantum := rng.IntN(7) - 3
			return float64(edge) + float64(quarterQuantum)/(4*fpga.Scale)
		}
	case "spread":
		sample = func() float64 { return fpga.MinLoss + fpga.Bins*rng.Float64() }
	case "hot":
		sample = func() float64 { return 19.25 + 0.5*rng.Float64() }
	}
	return func(ctx context.Context, _ uint64, count int) ([]float64, error) {
		values := make([]float64, count)
		for i := range values {
			if i%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			values[i] = sample()
		}
		return values, nil
	}
}
