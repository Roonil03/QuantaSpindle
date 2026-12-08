package hedge

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"

	"github.com/Roonil03/QuantaSpindle"
)

const (
	convergenceGridCount = 4
	convergenceFinest    = 1008
	convergenceIntervals = 6
	convergencePairCount = 4
)

var convergenceSteps = [convergenceGridCount]int{126, 252, 504, convergenceFinest}
var convergencePairs = [convergencePairCount][2]int{{0, 1}, {1, 2}, {2, 3}, {0, 3}}

// ConvergenceConfig controls the size of a coupled, nested-grid Heston study.
// Block i uses master seed FirstSeed+i and starts at scenario ID zero.
type ConvergenceConfig struct {
	PathsPerBlock int     `json:"paths_per_block"`
	Blocks        int     `json:"blocks"`
	FirstSeed     uint64  `json:"first_seed"`
	Workers       int     `json:"workers"`
	CostBPS       float64 `json:"cost_bps"`
}

func DefaultConvergenceConfig() ConvergenceConfig {
	return ConvergenceConfig{
		PathsPerBlock: 65536, Blocks: 10, FirstSeed: 9001,
		Workers: min(runtime.GOMAXPROCS(0), 8), CostBPS: 5,
	}
}

func (c ConvergenceConfig) validate() error {
	switch {
	case c.PathsPerBlock < 2 || c.PathsPerBlock > 1_000_000:
		return fmt.Errorf("paths per block must be in [2,1000000]")
	case c.Blocks < 1 || c.Blocks > 100:
		return fmt.Errorf("blocks must be in [1,100]")
	case int64(c.PathsPerBlock)*int64(c.Blocks) > 1_000_000:
		return fmt.Errorf("total paired paths must be at most 1000000")
	case c.FirstSeed > math.MaxUint64-uint64(c.Blocks-1):
		return fmt.Errorf("first seed and block count overflow uint64")
	case c.Workers < 1 || c.Workers > 1024:
		return fmt.Errorf("workers must be in [1,1024]")
	case !finite(c.CostBPS) || c.CostBPS < 0 || c.CostBPS > 10000:
		return fmt.Errorf("cost must be finite and in [0,10000] basis points")
	}
	return nil
}

type convergenceGrid struct {
	steps       int
	stride      int
	normalScale float64
	dt          float64
}

func convergenceGrids() [convergenceGridCount]convergenceGrid {
	var grids [convergenceGridCount]convergenceGrid
	for i, steps := range convergenceSteps {
		stride := convergenceFinest / steps
		grids[i] = convergenceGrid{
			steps: steps, stride: stride, normalScale: 1 / math.Sqrt(float64(stride)),
			dt: maturity / float64(steps),
		}
	}
	return grids
}

type convergenceHedge struct {
	plan        hedgePlan
	dates       [convergenceIntervals - 1]hedgeDate
	initial     position
	feeFraction float64
	discount    float64
}

func newConvergenceHedge(costBPS float64) convergenceHedge {
	gridPlans, gridDates := makePlans(convergenceSteps[0])
	// The five-trade plan lands exactly on sixths of maturity. Remap its
	// indices to the compact path containing only those spots and endpoints.
	plan := gridPlans[0]
	hedge := convergenceHedge{
		plan: plan, initial: position{cash: HestonPremium},
		feeFraction: costBPS * basisPoint, discount: math.Exp(-rate * maturity),
	}
	for i, trade := range plan.trades {
		hedge.dates[i] = gridDates[trade.deltaIndex]
		hedge.plan.schedule.Steps[i] = i + 1
		hedge.plan.trades[i].deltaIndex = i
	}
	_, initialDelta := BlackScholes(initialSpot, maturity)
	hedge.initial.trade(initialSpot, initialDelta, 1, math.Exp(rate*maturity))
	return hedge
}

type convergenceState struct {
	logSpot  float64
	variance float64
}

type brownianDrivers struct {
	stock       float64
	independent float64
}

func (d *brownianDrivers) add(increment brownianDrivers) {
	d.stock += increment.stock
	d.independent += increment.independent
}

type convergencePaths [convergenceGridCount][convergenceIntervals + 1]float64

func coupledHestonPaths(seed, id uint64, p HestonParameters, grids [convergenceGridCount]convergenceGrid) (convergencePaths, error) {
	stockSeed := quantaspindle.ScenarioSeed(seed, id)
	secondSeed := quantaspindle.ScenarioSeed(seed^hestonStreamKey, id)
	rng := rand.New(rand.NewPCG(stockSeed, secondSeed))
	independentWeight := math.Sqrt(1 - p.Rho*p.Rho)
	var paths convergencePaths
	var states [convergenceGridCount]convergenceState
	var pending [convergenceGridCount]brownianDrivers
	for i := range states {
		states[i] = convergenceState{logSpot: math.Log(initialSpot), variance: p.InitialVariance}
		paths[i][0] = initialSpot
	}

	for tick := 1; tick <= convergenceFinest; tick++ {
		drivers := brownianDrivers{stock: rng.NormFloat64(), independent: rng.NormFloat64()}
		for level := len(grids) - 1; level >= 0; level-- {
			grid := grids[level]
			if level < len(grids)-1 {
				// Merge completed child intervals without scaling their sums.
				pending[level].add(drivers)
				if tick%grid.stride != 0 {
					break
				}
				drivers, pending[level] = pending[level], brownianDrivers{}
			}
			// These sums represent Brownian increments in units of the fine
			// standard deviation. The step expects standard normal inputs.
			zStock := drivers.stock * grid.normalScale
			zIndependent := drivers.independent * grid.normalScale
			zVariance := p.Rho*zStock + independentWeight*zIndependent
			state := &states[level]
			state.logSpot, state.variance = p.step(state.logSpot, state.variance, grid.dt, zStock, zVariance)
		}
		const ticksPerInterval = convergenceFinest / convergenceIntervals
		if tick%ticksPerInterval == 0 {
			for level, state := range states {
				spot := math.Exp(state.logSpot)
				if !validSpot(spot) || !finite(state.variance) {
					return paths, fmt.Errorf("scenario %d: invalid Heston state at step %d of %d", id, tick/grids[level].stride, grids[level].steps)
				}
				paths[level][tick/ticksPerInterval] = spot
			}
		}
	}
	return paths, nil
}

type convergenceOutcome struct {
	price float64
	loss  float64
}

type convergenceObservation [convergenceGridCount]convergenceOutcome

func (h convergenceHedge) settle(path []float64) convergenceOutcome {
	var deltas [convergenceIntervals - 1]float64
	for i, date := range h.dates {
		deltas[i] = date.delta(path[i+1])
	}
	payoff := callPayoff(path[len(path)-1])
	ledger := applyPlan(path, deltas[:], h.plan, h.initial, payoff)
	return convergenceOutcome{price: h.discount * payoff, loss: -ledger.netHedgeError(h.feeFraction)}
}

func convergenceBlock(ctx context.Context, seed uint64, workers int, observations []convergenceObservation, h convergenceHedge) error {
	workers = min(workers, len(observations))
	errs := make([]error, workers)
	grids, parameters := convergenceGrids(), FixedHestonParameters()
	var pending sync.WaitGroup
	for i := range workers {
		begin := i * len(observations) / workers
		end := (i + 1) * len(observations) / workers
		pending.Go(func() {
			for id := begin; id < end; id++ {
				if err := ctx.Err(); err != nil {
					errs[i] = err
					return
				}
				paths, err := coupledHestonPaths(seed, uint64(id), parameters, grids)
				if err != nil {
					errs[i] = err
					return
				}
				for level := range paths {
					outcome := h.settle(paths[level][:])
					if !finite(outcome.price) || !finite(outcome.loss) {
						errs[i] = fmt.Errorf("scenario %d: payoff or ledger overflow at %d steps", id, grids[level].steps)
						return
					}
					observations[id][level] = outcome
				}
			}
		})
	}
	pending.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
