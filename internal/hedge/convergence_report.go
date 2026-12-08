package hedge

import (
	"context"
	"fmt"
	"math"

	"github.com/Roonil03/QuantaSpindle"
)

// ConvergenceEstimate uses sample standard errors and normal 95% intervals.
type ConvergenceEstimate struct {
	Mean     float64    `json:"mean"`
	StdError float64    `json:"std_error"`
	CI95     [2]float64 `json:"ci_95"`
}

// ConvergenceGridResult compares the discounted payoff estimate with the
// continuous-time Heston price. Loss is negative terminal cash after fees.
type ConvergenceGridResult struct {
	Steps               int                 `json:"steps"`
	Price               ConvergenceEstimate `json:"price"`
	PriceMinusReference float64             `json:"price_minus_reference"`
	PriceReferenceZ     *float64            `json:"price_reference_z"`
	CoversReference95   bool                `json:"covers_reference_95"`
	Loss                ConvergenceEstimate `json:"loss"`
	LossVaR99           float64             `json:"loss_var_99"`
	LossES99            float64             `json:"loss_es_99"`
	TailCount           int                 `json:"tail_count"`
}

// ConvergenceContrast uses the per-path fine minus coarse differences.
// IndependentStdError is the counterfactual SE for independent grids, each
// with the same sample size as the corresponding paired grid.
type ConvergenceContrast struct {
	Paired               ConvergenceEstimate `json:"paired"`
	IndependentStdError  float64             `json:"independent_std_error"`
	StdErrorReductionPct *float64            `json:"std_error_reduction_pct"`
}

type ConvergencePairResult struct {
	CoarseSteps int                 `json:"coarse_steps"`
	FineSteps   int                 `json:"fine_steps"`
	Price       ConvergenceContrast `json:"price"`
	Loss        ConvergenceContrast `json:"loss"`
}

type ConvergenceSample struct {
	Paths int                     `json:"paths"`
	Grids []ConvergenceGridResult `json:"grids"`
	Pairs []ConvergencePairResult `json:"pairs"`
}

type ConvergenceBlock struct {
	Seed uint64 `json:"seed"`
	ConvergenceSample
}

type ConvergenceReport struct {
	Config         ConvergenceConfig                 `json:"config"`
	Contract       Contract                          `json:"contract"`
	Parameters     HestonParameters                  `json:"model_parameters"`
	Premium        float64                           `json:"premium"`
	RebalanceTimes [convergenceIntervals - 1]float64 `json:"rebalance_times"`
	Blocks         []ConvergenceBlock                `json:"blocks"`
	Pooled         ConvergenceSample                 `json:"pooled"`
}

type convergenceMoments struct {
	mean float64
	m2   float64
}

func (m *convergenceMoments) add(value, count float64) {
	difference := value - m.mean
	m.mean += difference / count
	m.m2 += difference * (value - m.mean)
}

func (m convergenceMoments) estimate(count int) ConvergenceEstimate {
	se := math.Sqrt(m.m2 / float64(count-1) / float64(count))
	halfWidth := 1.96 * se
	return ConvergenceEstimate{Mean: m.mean, StdError: se, CI95: [2]float64{m.mean - halfWidth, m.mean + halfWidth}}
}

type convergenceOutcomeMoments struct {
	price convergenceMoments
	loss  convergenceMoments
}

type convergencePopulation struct {
	count int
	grids [convergenceGridCount]convergenceOutcomeMoments
	pairs [convergencePairCount]convergenceOutcomeMoments
}

func (p *convergencePopulation) add(observation convergenceObservation) {
	p.count++
	count := float64(p.count)
	for i, grid := range observation {
		p.grids[i].price.add(grid.price, count)
		p.grids[i].loss.add(grid.loss, count)
	}
	for i, pair := range convergencePairs {
		coarse, fine := observation[pair[0]], observation[pair[1]]
		p.pairs[i].price.add(fine.price-coarse.price, count)
		p.pairs[i].loss.add(fine.loss-coarse.loss, count)
	}
}

func convergenceContrast(paired, coarse, fine ConvergenceEstimate) ConvergenceContrast {
	independentSE := math.Hypot(coarse.StdError, fine.StdError)
	out := ConvergenceContrast{Paired: paired, IndependentStdError: independentSE}
	if independentSE > 0 {
		reduction := 100 * (1 - paired.StdError/independentSE)
		out.StdErrorReductionPct = &reduction
	}
	return out
}

func (p convergencePopulation) summarize(ctx context.Context, losses [convergenceGridCount][]float64, offset int) (ConvergenceSample, error) {
	out := ConvergenceSample{
		Paths: p.count,
		Grids: make([]ConvergenceGridResult, convergenceGridCount),
		Pairs: make([]ConvergencePairResult, convergencePairCount),
	}
	for i, grid := range p.grids {
		if err := ctx.Err(); err != nil {
			return ConvergenceSample{}, err
		}
		risk, err := quantaspindle.RiskFromLosses(losses[i][offset:offset+p.count], tailLevel)
		if err != nil {
			return ConvergenceSample{}, fmt.Errorf("%d-step loss risk: %w", convergenceSteps[i], err)
		}
		price := grid.price.estimate(p.count)
		result := ConvergenceGridResult{
			Steps: convergenceSteps[i], Price: price, PriceMinusReference: price.Mean - HestonPremium,
			CoversReference95: price.CI95[0] <= HestonPremium && HestonPremium <= price.CI95[1],
			Loss:              grid.loss.estimate(p.count), LossVaR99: risk.VaR, LossES99: risk.ExpectedShortfall, TailCount: risk.TailCount,
		}
		if price.StdError > 0 {
			z := result.PriceMinusReference / price.StdError
			result.PriceReferenceZ = &z
		}
		out.Grids[i] = result
	}
	for i, pair := range convergencePairs {
		coarse, fine := out.Grids[pair[0]], out.Grids[pair[1]]
		out.Pairs[i] = ConvergencePairResult{
			CoarseSteps: coarse.Steps, FineSteps: fine.Steps,
			Price: convergenceContrast(p.pairs[i].price.estimate(p.count), coarse.Price, fine.Price),
			Loss:  convergenceContrast(p.pairs[i].loss.estimate(p.count), coarse.Loss, fine.Loss),
		}
	}
	return out, ctx.Err()
}

// RunConvergence simulates independent seed blocks with common random
// numbers across nested grids. It retains one block of path outcomes and
// scalar losses for exact pooled tail statistics.
func RunConvergence(ctx context.Context, c ConvergenceConfig) (ConvergenceReport, error) {
	if err := c.validate(); err != nil {
		return ConvergenceReport{}, err
	}
	if ctx == nil {
		return ConvergenceReport{}, fmt.Errorf("context is nil")
	}
	if err := ctx.Err(); err != nil {
		return ConvergenceReport{}, err
	}
	h := newConvergenceHedge(c.CostBPS)
	out := ConvergenceReport{
		Config: c, Contract: FixedContract(), Parameters: FixedHestonParameters(), Premium: HestonPremium,
		Blocks: make([]ConvergenceBlock, c.Blocks),
	}
	copy(out.RebalanceTimes[:], h.plan.schedule.Times)
	observations := make([]convergenceObservation, c.PathsPerBlock)
	var losses [convergenceGridCount][]float64
	for i := range losses {
		losses[i] = make([]float64, c.PathsPerBlock*c.Blocks)
	}
	var pooled convergencePopulation
	for i := range out.Blocks {
		seed, offset := c.FirstSeed+uint64(i), i*c.PathsPerBlock
		if err := convergenceBlock(ctx, seed, c.Workers, observations, h); err != nil {
			return ConvergenceReport{}, fmt.Errorf("seed %d: %w", seed, err)
		}
		var block convergencePopulation
		for id, observation := range observations {
			block.add(observation)
			pooled.add(observation)
			for level, grid := range observation {
				losses[level][offset+id] = grid.loss
			}
		}
		sample, err := block.summarize(ctx, losses, offset)
		if err != nil {
			return ConvergenceReport{}, fmt.Errorf("seed %d: %w", seed, err)
		}
		out.Blocks[i] = ConvergenceBlock{Seed: seed, ConvergenceSample: sample}
	}
	sample, err := pooled.summarize(ctx, losses, 0)
	if err != nil {
		return ConvergenceReport{}, fmt.Errorf("pooled: %w", err)
	}
	out.Pooled = sample
	return out, nil
}
