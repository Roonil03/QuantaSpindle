package hedge

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/Roonil03/QuantaSpindle"
)

const (
	HestonBackend = "cpu-heston-full-truncation-v1-pcg"
	// HestonPremium is the independently reproduced QuantLib 1.40 reference.
	// Run scripts/heston-reference.py to verify the fixed contract premium.
	HestonPremium = 9.242521073959066
	// Domain key for the second seed word of the Heston scenario stream.
	hestonStreamKey uint64 = 0x484553544f4e0001
)

// HestonParameters reports the fixed risk-neutral variance process and the
// correlation of the stock and variance Brownian increments.
type HestonParameters struct {
	InitialVariance float64 `json:"initial_variance"`
	Kappa           float64 `json:"kappa"`
	Theta           float64 `json:"theta"`
	VolOfVariance   float64 `json:"vol_of_variance"`
	Rho             float64 `json:"rho"`
}

func FixedHestonParameters() HestonParameters {
	return HestonParameters{InitialVariance: 0.04, Kappa: 2, Theta: 0.04, VolOfVariance: 0.3, Rho: -0.7}
}

// RunHeston applies the same Black-Scholes delta policy as Run. It prices the
// fixed option against HestonPremium and uses its own CPU path generator.
func RunHeston(ctx context.Context, c Config) (Report, error) {
	return RunPaths(ctx, c, HestonPremium, func(ctx context.Context, first uint64, count int) ([][]float64, error) {
		return hestonPaths(ctx, c, first, count)
	})
}

func hestonPaths(ctx context.Context, c Config, first uint64, count int) ([][]float64, error) {
	parameters := FixedHestonParameters()
	dt := maturity / float64(c.Steps)
	independentWeight := math.Sqrt(1 - parameters.Rho*parameters.Rho)
	initialLogSpot := math.Log(initialSpot)
	paths := make([][]float64, count)
	for i := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := first + uint64(i)
		firstSeed := quantaspindle.ScenarioSeed(c.Seed, id)
		secondSeed := quantaspindle.ScenarioSeed(c.Seed^hestonStreamKey, id)
		rng := rand.New(rand.NewPCG(firstSeed, secondSeed))
		logSpot, variance := initialLogSpot, parameters.InitialVariance
		path := make([]float64, c.Steps+1)
		path[0] = initialSpot
		for step := 1; step <= c.Steps; step++ {
			if step%64 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			stockNormal := rng.NormFloat64()
			varianceNormal := parameters.Rho*stockNormal + independentWeight*rng.NormFloat64()
			logSpot, variance = parameters.step(logSpot, variance, dt, stockNormal, varianceNormal)
			spot := math.Exp(logSpot)
			if !validSpot(spot) || !finite(variance) {
				return nil, fmt.Errorf("scenario %d has invalid Heston state at step %d", id, step)
			}
			path[step] = spot
		}
		paths[i] = path
	}
	return paths, ctx.Err()
}

func (p HestonParameters) step(logSpot, variance, dt, stockNormal, varianceNormal float64) (float64, float64) {
	positiveVariance := max(variance, 0)
	diffusion := math.Sqrt(positiveVariance * dt)
	// Keep the provisional variance. Full truncation uses its positive part
	// in both coefficients at the start of the next step.
	return logSpot + (rate-0.5*positiveVariance)*dt + diffusion*stockNormal,
		variance + p.Kappa*(p.Theta-positiveVariance)*dt + p.VolOfVariance*diffusion*varianceNormal
}
