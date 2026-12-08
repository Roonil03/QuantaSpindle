package hedge

import (
	"context"
	"fmt"
	"math"

	"github.com/Roonil03/QuantaSpindle"
)

const (
	bandModelCount = 2
	bandSeedCount  = 4
	bandCount      = 601
)

type BandSample struct {
	Seeds        [bandSeedCount]uint64 `json:"seeds"`
	PathsPerSeed int                   `json:"paths_per_seed"`
}

type BandModel struct {
	Name    string  `json:"name"`
	Backend string  `json:"backend"`
	Premium float64 `json:"premium"`
}

// BandProtocol pins the study population, candidate grid and turnover criterion.
type BandProtocol struct {
	Version                   string                    `json:"version"`
	Contract                  Contract                  `json:"contract"`
	Models                    [bandModelCount]BandModel `json:"models"`
	Heston                    HestonParameters          `json:"heston_parameters"`
	Steps                     int                       `json:"steps"`
	Schedules                 [scheduleCount]int        `json:"scheduled_rebalances"`
	CostsBPS                  [3]float64                `json:"costs_bps"`
	Development               BandSample                `json:"development"`
	Evaluation                BandSample                `json:"evaluation"`
	WidthIncrement            float64                   `json:"width_increment"`
	WidthCount                int                       `json:"width_count"`
	RelativeTurnoverTolerance float64                   `json:"relative_turnover_tolerance"`
	LossConfidence            float64                   `json:"loss_confidence"`
}

func FixedBandProtocol() BandProtocol {
	premium, _ := BlackScholes(initialSpot, maturity)
	return BandProtocol{
		Version: "delta-band-v1", Contract: FixedContract(), Steps: 252,
		Models: [bandModelCount]BandModel{
			{Name: "gbm", Backend: (quantaspindle.CPU{}).Name(), Premium: premium},
			{Name: "heston", Backend: HestonBackend, Premium: HestonPremium},
		},
		Heston: FixedHestonParameters(), Schedules: rebalances, CostsBPS: [3]float64{0, 1, 5},
		Development:    BandSample{Seeds: [bandSeedCount]uint64{35101, 35102, 35103, 35104}, PathsPerSeed: 4096},
		Evaluation:     BandSample{Seeds: [bandSeedCount]uint64{87101, 87102, 87103, 87104}, PathsPerSeed: 16384},
		WidthIncrement: 0.0005, WidthCount: bandCount, RelativeTurnoverTolerance: 0.02, LossConfidence: tailLevel,
	}
}

func (p BandProtocol) width(index int) float64 {
	return float64(index) * p.WidthIncrement
}

func (p BandProtocol) config(sample BandSample, seed uint64, workers, batchSize int) Config {
	return Config{
		Scenarios: sample.PathsPerSeed, Seed: seed, Steps: p.Steps, Workers: workers, BatchSize: batchSize,
		CostsBPS: p.CostsBPS[:],
	}
}

type BandDevelopment struct {
	Protocol BandProtocol                         `json:"protocol"`
	Models   [bandModelCount]BandDevelopmentModel `json:"models"`
}

type BandDevelopmentModel struct {
	Name                  string                 `json:"model"`
	ScheduledMeanTurnover [scheduleCount]float64 `json:"scheduled_mean_turnover"`
	CandidateMeanTurnover []float64              `json:"candidate_mean_turnover"`
}

// DevelopBands computes only the development turnover curves. Candidate array
// index i represents a band half-width of i times the width increment.
func DevelopBands(ctx context.Context, workers, batchSize int) (BandDevelopment, error) {
	protocol := FixedBandProtocol()
	if ctx == nil {
		return BandDevelopment{}, fmt.Errorf("context is nil")
	}
	grid := makeBandGrid(protocol.Steps)
	out := BandDevelopment{Protocol: protocol}
	for i, model := range protocol.Models {
		stats := BandDevelopmentModel{Name: model.Name, CandidateMeanTurnover: make([]float64, bandCount)}
		var widths [bandCount]float64
		for j := range widths {
			widths[j] = protocol.width(j)
		}
		for _, seed := range protocol.Development.Seeds {
			cfg := protocol.config(protocol.Development, seed, workers, batchSize)
			err := visitBandSample(ctx, cfg, model.Name, model.Premium, grid,
				func(path, deltas, scheduledDeltas []float64, initial position, payoff float64) {
					for j, plan := range grid.plans {
						stats.ScheduledMeanTurnover[j] += applyPlan(path, scheduledDeltas, plan, initial, payoff).turnover
					}
					for j, width := range widths {
						stats.CandidateMeanTurnover[j] += bandTurnover(path, deltas, width, initial)
					}
				})
			if err != nil {
				return BandDevelopment{}, fmt.Errorf("%s development seed %d: %w", model.Name, seed, err)
			}
		}
		count := float64(protocol.Development.PathsPerSeed * len(protocol.Development.Seeds))
		for j := range stats.ScheduledMeanTurnover {
			stats.ScheduledMeanTurnover[j] /= count
		}
		for j := range stats.CandidateMeanTurnover {
			stats.CandidateMeanTurnover[j] /= count
		}
		out.Models[i] = stats
	}
	return out, nil
}

type BandFrozen struct {
	Protocol BandProtocol                    `json:"protocol"`
	Models   [bandModelCount]BandFrozenModel `json:"models"`
}

type BandFrozenModel struct {
	Name string                 `json:"model"`
	Fits [scheduleCount]BandFit `json:"fits"`
}

type BandFit struct {
	TargetRebalances        int     `json:"target_rebalances"`
	WidthIndex              int     `json:"width_index"`
	Width                   float64 `json:"width"`
	ScheduledMeanTurnover   float64 `json:"scheduled_mean_turnover"`
	BandMeanTurnover        float64 `json:"band_mean_turnover"`
	RelativeTurnoverGap     float64 `json:"relative_turnover_gap"`
	WithinTurnoverTolerance bool    `json:"within_turnover_tolerance"`
}

// FreezeBands selects the closest pooled development turnover to each
// scheduled target. Exact ties choose the larger band.
func FreezeBands(development BandDevelopment) (BandFrozen, error) {
	protocol := FixedBandProtocol()
	if development.Protocol != protocol {
		return BandFrozen{}, fmt.Errorf("development data does not match %s", protocol.Version)
	}
	out := BandFrozen{Protocol: protocol}
	for i, model := range development.Models {
		if model.Name != protocol.Models[i].Name || len(model.CandidateMeanTurnover) != bandCount {
			return BandFrozen{}, fmt.Errorf("invalid development model or candidate grid at index %d", i)
		}
		for j, turnover := range model.CandidateMeanTurnover {
			if !validSpot(turnover) {
				return BandFrozen{}, fmt.Errorf("%s candidate width index %d has invalid turnover", model.Name, j)
			}
		}
		out.Models[i].Name = model.Name
		for j, target := range model.ScheduledMeanTurnover {
			if !validSpot(target) {
				return BandFrozen{}, fmt.Errorf("%s schedule %d has invalid turnover", model.Name, protocol.Schedules[j])
			}
			index := 0
			for k, candidate := range model.CandidateMeanTurnover {
				if math.Abs(candidate-target) <= math.Abs(model.CandidateMeanTurnover[index]-target) {
					index = k
				}
			}
			turnover := model.CandidateMeanTurnover[index]
			gap := (turnover - target) / target
			out.Models[i].Fits[j] = BandFit{
				TargetRebalances: protocol.Schedules[j], WidthIndex: index, Width: protocol.width(index),
				ScheduledMeanTurnover: target, BandMeanTurnover: turnover, RelativeTurnoverGap: gap,
				WithinTurnoverTolerance: math.Abs(gap) <= protocol.RelativeTurnoverTolerance,
			}
		}
	}
	return out, nil
}

func validateFrozenBands(frozen BandFrozen) error {
	protocol := FixedBandProtocol()
	if frozen.Protocol != protocol {
		return fmt.Errorf("frozen bands do not match %s", protocol.Version)
	}
	for i, model := range frozen.Models {
		if model.Name != protocol.Models[i].Name {
			return fmt.Errorf("invalid frozen model at index %d", i)
		}
		for j, fit := range model.Fits {
			gap := (fit.BandMeanTurnover - fit.ScheduledMeanTurnover) / fit.ScheduledMeanTurnover
			if fit.TargetRebalances != protocol.Schedules[j] || fit.WidthIndex < 0 || fit.WidthIndex >= bandCount ||
				fit.Width != protocol.width(fit.WidthIndex) || !validSpot(fit.BandMeanTurnover) ||
				!validSpot(fit.ScheduledMeanTurnover) || fit.RelativeTurnoverGap != gap ||
				fit.WithinTurnoverTolerance != (math.Abs(gap) <= protocol.RelativeTurnoverTolerance) {
				return fmt.Errorf("invalid frozen fit for %s schedule %d", model.Name, protocol.Schedules[j])
			}
		}
	}
	return nil
}
