package hedge

import (
	"context"
	"fmt"
	"math"
)

type bandNode struct {
	date           hedgeDate
	at             float64
	terminalGrowth float64
}

type bandGrid struct {
	nodes          []bandNode
	plans          [scheduleCount]hedgePlan
	scheduledDates []hedgeDate
}

func makeBandGrid(steps int) bandGrid {
	plans, scheduledDates := makePlans(steps)
	grid := bandGrid{
		nodes: make([]bandNode, steps-1), plans: plans, scheduledDates: scheduledDates,
	}
	for i := range grid.nodes {
		step := i + 1
		at := maturity * float64(step) / float64(steps)
		grid.nodes[i] = bandNode{
			date: makeHedgeDate(step, at), at: at,
			terminalGrowth: math.Exp(rate * (maturity - at)),
		}
	}
	return grid
}

func bandCrossed(delta, shares, width float64) bool {
	return math.Abs(delta-shares) > width
}

// Development needs only turnover. Use the same trigger and trade notional as
// the accounting pass, including mandatory entry and liquidation.
func bandTurnover(path, deltas []float64, width float64, initial position) float64 {
	shares, turnover := initial.shares, initial.turnover
	for i, delta := range deltas {
		if bandCrossed(delta, shares, width) {
			turnover += tradeAt(path[i+1], shares, delta).notional
			shares = delta
		}
	}
	return turnover + tradeAt(path[len(path)-1], shares, 0).notional
}

func applyBand(path, deltas []float64, grid bandGrid, width float64, initial position, payoff float64) (pathLedger, int) {
	holding := initial
	previous := 0.0
	count := 0
	for i, node := range grid.nodes {
		delta := deltas[i]
		if bandCrossed(delta, holding.shares, width) {
			holding.trade(path[node.date.step], delta, math.Exp(rate*(node.at-previous)), node.terminalGrowth)
			previous = node.at
			count++
		}
	}
	holding.trade(path[len(path)-1], 0, math.Exp(rate*(maturity-previous)), 1)
	return pathLedger{
		grossHedgeError: holding.cash - payoff,
		turnover:        holding.turnover, terminalTurnover: holding.terminalTurnover,
	}, count
}

// visitBandSample supplies every policy with the same prices and deltas. The
// scratch delta slices are reused after the visitor returns.
func visitBandSample(ctx context.Context, cfg Config, model string, premium float64, grid bandGrid,
	visit func(path, deltas, scheduledDeltas []float64, initial position, payoff float64),
) error {
	if err := ValidateConfig(cfg); err != nil {
		return err
	}
	var source PathSource
	switch model {
	case "gbm":
		var err error
		source, err = gbmPathSource(ctx, cfg)
		if err != nil {
			return err
		}
	case "heston":
		source = func(ctx context.Context, first uint64, count int) ([][]float64, error) {
			return hestonPaths(ctx, cfg, first, count)
		}
	default:
		return fmt.Errorf("unknown band study model %q", model)
	}
	_, delta := BlackScholes(initialSpot, maturity)
	initial := position{cash: premium}
	initial.trade(initialSpot, delta, 1, math.Exp(rate*maturity))
	deltas := make([]float64, len(grid.nodes))
	scheduledDeltas := make([]float64, len(grid.scheduledDates))
	for offset := 0; offset < cfg.Scenarios; {
		batchCount := min(cfg.Workers, (cfg.Scenarios-offset+cfg.BatchSize-1)/cfg.BatchSize)
		wave, err := generateWave(ctx, cfg, offset, batchCount, source)
		if err != nil {
			return err
		}
		for _, batch := range wave {
			for _, path := range batch {
				if err := ctx.Err(); err != nil {
					return err
				}
				if len(path) != cfg.Steps+1 || path[0] != initialSpot || !validSpot(path[cfg.Steps]) {
					return fmt.Errorf("scenario %d has invalid path length or endpoint", offset)
				}
				for i, node := range grid.nodes {
					spot := path[node.date.step]
					if !validSpot(spot) {
						return fmt.Errorf("scenario %d has invalid spot at step %d", offset, node.date.step)
					}
					deltas[i] = node.date.delta(spot)
				}
				for i, date := range grid.scheduledDates {
					scheduledDeltas[i] = deltas[date.step-1]
				}
				visit(path, deltas, scheduledDeltas, initial, callPayoff(path[cfg.Steps]))
				offset++
			}
		}
	}
	return ctx.Err()
}
