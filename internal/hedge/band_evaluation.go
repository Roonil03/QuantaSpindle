package hedge

import (
	"context"
	"fmt"
	"math"

	"github.com/Roonil03/QuantaSpindle"
)

type BandEvaluation struct {
	Frozen BandFrozen                          `json:"frozen"`
	Models [bandModelCount]BandEvaluationModel `json:"models"`
}

type BandEvaluationModel struct {
	Name    string                        `json:"model"`
	PerSeed [bandSeedCount]BandSeedResult `json:"per_seed"`
	Pooled  BandSampleResult              `json:"pooled"`
}

type BandSeedResult struct {
	Seed uint64 `json:"seed"`
	BandSampleResult
}

type BandSampleResult struct {
	Paths int                     `json:"paths"`
	Pairs [scheduleCount]BandPair `json:"pairs"`
}

type BandPair struct {
	TargetRebalances        int              `json:"target_rebalances"`
	Width                   float64          `json:"width"`
	RelativeTurnoverGap     float64          `json:"relative_turnover_gap"`
	WithinTurnoverTolerance bool             `json:"within_turnover_tolerance"`
	Scheduled               BandPolicyResult `json:"scheduled"`
	Adaptive                BandPolicyResult `json:"adaptive"`
}

type BandPolicyResult struct {
	MeanRebalances float64         `json:"mean_rebalances"`
	MeanTurnover   float64         `json:"mean_turnover"`
	Costs          []BandFeeResult `json:"costs"`
}

type BandFeeResult struct {
	CostBPS                     float64 `json:"cost_bps"`
	MeanHedgeError              float64 `json:"mean_hedge_error"`
	RMSE                        float64 `json:"rmse"`
	MeanTransactionCost         float64 `json:"mean_transaction_cost"`
	MeanTerminalTransactionCost float64 `json:"mean_terminal_transaction_cost"`
	LossVaR99                   float64 `json:"loss_var_99"`
	LossES99                    float64 `json:"loss_es_99"`
	TailCount                   int     `json:"tail_count"`
}

type hedgeObservation struct {
	pathLedger
	rebalances int
}

type bandObservations struct {
	scheduled, adaptive [scheduleCount][]hedgeObservation
}

func makeBandObservations(capacity int) bandObservations {
	var observations bandObservations
	for j := range observations.scheduled {
		observations.scheduled[j] = make([]hedgeObservation, 0, capacity)
		observations.adaptive[j] = make([]hedgeObservation, 0, capacity)
	}
	return observations
}

// EvaluateBands consumes the frozen policy and generates only held-out paths.
// Pooled risk uses the path-level sample across all four seeds for each model.
func EvaluateBands(ctx context.Context, frozen BandFrozen, workers, batchSize int) (BandEvaluation, error) {
	if ctx == nil {
		return BandEvaluation{}, fmt.Errorf("context is nil")
	}
	if err := validateFrozenBands(frozen); err != nil {
		return BandEvaluation{}, err
	}
	protocol := frozen.Protocol
	sample := protocol.Evaluation
	grid := makeBandGrid(protocol.Steps)
	out := BandEvaluation{Frozen: frozen}
	for i, model := range protocol.Models {
		results := BandEvaluationModel{Name: model.Name}
		observation := makeBandObservations(len(sample.Seeds) * sample.PathsPerSeed)
		fits := frozen.Models[i].Fits
		for j, seed := range sample.Seeds {
			cfg := protocol.config(sample, seed, workers, batchSize)
			err := visitBandSample(ctx, cfg, model.Name, model.Premium, grid,
				func(path, deltas, scheduledDeltas []float64, initial position, payoff float64) {
					for k, plan := range grid.plans {
						scheduled := applyPlan(path, scheduledDeltas, plan, initial, payoff)
						adaptive, count := applyBand(path, deltas, grid, fits[k].Width, initial, payoff)
						observation.scheduled[k] = append(observation.scheduled[k], hedgeObservation{scheduled, plan.schedule.Rebalances})
						observation.adaptive[k] = append(observation.adaptive[k], hedgeObservation{adaptive, count})
					}
				})
			if err != nil {
				return BandEvaluation{}, fmt.Errorf("%s evaluation seed %d: %w", model.Name, seed, err)
			}
			first := j * sample.PathsPerSeed
			stats, err := observation.summarize(ctx, protocol, fits, first, first+sample.PathsPerSeed)
			if err != nil {
				return BandEvaluation{}, fmt.Errorf("%s seed %d risk: %w", model.Name, seed, err)
			}
			results.PerSeed[j] = BandSeedResult{Seed: seed, BandSampleResult: stats}
		}
		pooled, err := observation.summarize(ctx, protocol, fits, 0, len(sample.Seeds)*sample.PathsPerSeed)
		if err != nil {
			return BandEvaluation{}, fmt.Errorf("%s pooled risk: %w", model.Name, err)
		}
		results.Pooled = pooled
		out.Models[i] = results
	}
	return out, nil
}

func (observations bandObservations) summarize(ctx context.Context, protocol BandProtocol, fits [scheduleCount]BandFit, first, end int) (BandSampleResult, error) {
	out := BandSampleResult{Paths: end - first}
	for i, fit := range fits {
		scheduled, err := summarizeBandPolicy(ctx, protocol, observations.scheduled[i][first:end])
		if err != nil {
			return BandSampleResult{}, fmt.Errorf("scheduled %d: %w", fit.TargetRebalances, err)
		}
		adaptive, err := summarizeBandPolicy(ctx, protocol, observations.adaptive[i][first:end])
		if err != nil {
			return BandSampleResult{}, fmt.Errorf("band for %d: %w", fit.TargetRebalances, err)
		}
		gap := (adaptive.MeanTurnover - scheduled.MeanTurnover) / scheduled.MeanTurnover
		out.Pairs[i] = BandPair{
			TargetRebalances: fit.TargetRebalances, Width: fit.Width, RelativeTurnoverGap: gap,
			WithinTurnoverTolerance: math.Abs(gap) <= protocol.RelativeTurnoverTolerance,
			Scheduled:               scheduled, Adaptive: adaptive,
		}
	}
	return out, nil
}

func summarizeBandPolicy(ctx context.Context, protocol BandProtocol, observations []hedgeObservation) (BandPolicyResult, error) {
	var turnover, terminalTurnover float64
	var trades int
	for _, obs := range observations {
		turnover += obs.turnover
		terminalTurnover += obs.terminalTurnover
		trades += obs.rebalances
	}
	n := float64(len(observations))
	meanTurnover := turnover / n
	meanTerminalTurnover := terminalTurnover / n
	if !validSpot(meanTurnover) || !validSpot(meanTerminalTurnover) {
		return BandPolicyResult{}, fmt.Errorf("mean turnover is invalid")
	}
	out := BandPolicyResult{MeanRebalances: float64(trades) / n, MeanTurnover: meanTurnover}
	losses := make([]float64, len(observations))
	for _, cost := range protocol.CostsBPS {
		if err := ctx.Err(); err != nil {
			return BandPolicyResult{}, err
		}
		fraction := cost * basisPoint
		for i, obs := range observations {
			losses[i] = -obs.netHedgeError(fraction)
		}
		risk, err := quantaspindle.RiskFromLosses(losses, protocol.LossConfidence)
		if err != nil {
			return BandPolicyResult{}, fmt.Errorf("%g bps: %w", cost, err)
		}
		out.Costs = append(out.Costs, BandFeeResult{
			CostBPS: cost, MeanHedgeError: -risk.MeanLoss,
			RMSE:                        math.Hypot(risk.MeanLoss, risk.StdDevLoss*math.Sqrt((n-1)/n)),
			MeanTransactionCost:         meanTurnover * fraction,
			MeanTerminalTransactionCost: meanTerminalTurnover * fraction,
			LossVaR99:                   risk.VaR, LossES99: risk.ExpectedShortfall, TailCount: risk.TailCount,
		})
	}
	return out, ctx.Err()
}
