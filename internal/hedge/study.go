package hedge

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/Roonil03/QuantaSpindle"
)

// Config controls sample size, path storage and costs. Each seed determines the
// same scenario ID sequence at any supported worker count or batch size.
type Config struct {
	Scenarios int       `json:"scenarios"`
	Seed      uint64    `json:"seed"`
	BatchSize int       `json:"batch_size"`
	Steps     int       `json:"steps"`
	Workers   int       `json:"workers"`
	CostsBPS  []float64 `json:"costs_bps"`
}

func DefaultConfig() Config {
	return Config{
		Scenarios: 4096, Seed: 1, BatchSize: 128, Steps: 252,
		Workers: min(runtime.GOMAXPROCS(0), 8), CostsBPS: []float64{0, 1, 5},
	}
}

// ValidateConfig bounds stored paths per wave and exact risk observations.
func ValidateConfig(c Config) error {
	switch {
	case c.Scenarios < 1 || c.Scenarios > 1_000_000:
		return fmt.Errorf("scenarios must be in [1,1000000]")
	case c.Steps < 64 || c.Steps > 16384:
		return fmt.Errorf("steps must be in [64,16384] to support 63 intermediate hedges")
	case c.Workers < 1 || c.Workers > 1024:
		return fmt.Errorf("workers must be in [1,1024]")
	case c.BatchSize < 1 || c.BatchSize > 16384:
		return fmt.Errorf("batch size must be in [1,16384]")
	case len(c.CostsBPS) < 1 || len(c.CostsBPS) > 16:
		return fmt.Errorf("provide 1 to 16 cost levels in basis points")
	case int64(c.Scenarios)*int64(c.Steps) > 300_000_000:
		return fmt.Errorf("scenario-step count exceeds 300 million")
	case int64(c.Scenarios)*int64(len(c.CostsBPS))*scheduleCount > 32_000_000:
		return fmt.Errorf("scenario-schedule-cost count exceeds 32 million")
	}
	seenCosts := make(map[float64]bool, len(c.CostsBPS))
	for _, cost := range c.CostsBPS {
		if !finite(cost) || cost < 0 || cost > 10000 {
			return fmt.Errorf("cost levels must be finite and in [0,10000] basis points")
		}
		if seenCosts[cost] {
			return fmt.Errorf("duplicate cost level %g basis points", cost)
		}
		seenCosts[cost] = true
	}
	// Each CPU path retains one price and one state per node. Include its
	// per-scenario overhead, the retained ledgers and the risk work buffers.
	wavePaths := min(c.Scenarios, c.Workers*c.BatchSize)
	pathBytes := int64(wavePaths) * int64(512+16*(c.Steps+1))
	studyBytes := int64(c.Scenarios) * (scheduleCount*24 + 24)
	if pathBytes+studyBytes > 256<<20 {
		return fmt.Errorf("estimated working storage exceeds 256 MiB; reduce scenarios, steps, workers or batch size")
	}
	return nil
}

// Distribution describes a signed sample. Percentiles use empirical
// nearest-rank, and StdDev uses the sample denominator N-1.
type Distribution struct {
	Count  int     `json:"count"`
	Mean   float64 `json:"mean"`
	StdDev float64 `json:"std_dev"`
	Min    float64 `json:"min"`
	P01    float64 `json:"p01"`
	P05    float64 `json:"p05"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	P99    float64 `json:"p99"`
	Max    float64 `json:"max"`
}

// Result summarizes one schedule and fee combination. Hedge error is cash
// after liquidation and settlement (positive is gain). Loss is its negative.
// Turnover and fees are cash amounts per contract.
type Result struct {
	Rebalances                  int          `json:"rebalances"`
	CostBPS                     float64      `json:"cost_bps"`
	MeanHedgeError              float64      `json:"mean_hedge_error"`
	RMSE                        float64      `json:"rmse"`
	MeanTurnover                float64      `json:"mean_turnover"`
	MeanTransactionCost         float64      `json:"mean_transaction_cost"`
	MeanTerminalTransactionCost float64      `json:"mean_terminal_transaction_cost"`
	HedgeError                  Distribution `json:"hedge_error"`
	Loss                        Distribution `json:"loss"`
	LossVaR99                   float64      `json:"loss_var_99"`
	LossES99                    float64      `json:"loss_es_99"`
	TailCount                   int          `json:"tail_count"`
}

// Timings are wall times. PricingNS is the sum of path generation and payoff
// aggregation. HedgeAggregationNS covers additional hedge and risk work.
type Timings struct {
	PathGenerationNS    int64 `json:"path_generation_ns"`
	PayoffAggregationNS int64 `json:"payoff_aggregation_ns"`
	PricingNS           int64 `json:"pricing_ns"`
	HedgeAggregationNS  int64 `json:"hedge_aggregation_ns"`
	TotalNS             int64 `json:"total_ns"`
}

type Report struct {
	Config          Config       `json:"config"`
	Contract        Contract     `json:"contract"`
	Premium         float64      `json:"premium"`
	MonteCarloPrice Distribution `json:"monte_carlo_price"`
	PriceError      float64      `json:"price_error"`
	PriceStdError   float64      `json:"price_std_error"`
	Schedules       []Schedule   `json:"schedules"`
	Results         []Result     `json:"results"`
	Timings         Timings      `json:"timings"`
}

// PathSource produces consecutive paths beginning at first, with the initial
// spot stored at index zero and the terminal spot at index Config.Steps.
// Sources own their random streams and must support concurrent calls.
type PathSource func(ctx context.Context, first uint64, count int) ([][]float64, error)

// Run generates risk-neutral GBM paths with the in-tree CPU engine and prices
// the option independently with Black-Scholes.
func Run(ctx context.Context, c Config) (Report, error) {
	start := time.Now()
	if err := ValidateConfig(c); err != nil {
		return Report{}, err
	}

	payoffStart := time.Now()
	premium, delta := BlackScholes(initialSpot, maturity)
	payoffNS := time.Since(payoffStart).Nanoseconds()
	pathStart := time.Now()
	source, err := gbmPathSource(ctx, c)
	if err != nil {
		return Report{}, err
	}
	pathNS := time.Since(pathStart).Nanoseconds()
	return runStudy(ctx, c, premium, delta, source, start, Timings{PathGenerationNS: pathNS, PayoffAggregationNS: payoffNS})
}

func gbmPathSource(ctx context.Context, c Config) (PathSource, error) {
	prepared, err := (quantaspindle.CPU{}).Prepare(ctx, quantaspindle.Config{
		Paths: c.Scenarios, Steps: c.Steps, DT: maturity / float64(c.Steps),
		Seed: c.Seed, Workers: 1, BatchSize: c.BatchSize, StorePaths: true,
		Assets: []quantaspindle.Asset{{Name: "stock", InitialPrice: initialSpot, Mu: rate, Sigma: volatility}},
	})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, first uint64, count int) ([][]float64, error) {
		batch, err := prepared.Batch(ctx, first, count)
		if err != nil {
			return nil, err
		}
		paths := make([][]float64, len(batch))
		for i, scenario := range batch {
			// PreparedCPU uses ScenarioSeed(c.Seed, first+uint64(i)).
			paths[i] = scenario.Prices[0]
		}
		return paths, nil
	}, nil
}

// RunPaths applies the fixed Black-Scholes delta policy to custom paths,
// sharing the externally supplied premium and path sample across every row.
func RunPaths(ctx context.Context, c Config, premium float64, source PathSource) (Report, error) {
	start := time.Now()
	if err := ValidateConfig(c); err != nil {
		return Report{}, err
	}
	if !finite(premium) || premium < 0 {
		return Report{}, fmt.Errorf("premium must be finite and nonnegative")
	}
	if source == nil {
		return Report{}, fmt.Errorf("path source is nil")
	}
	hedgeStart := time.Now()
	_, delta := BlackScholes(initialSpot, maturity)
	hedgeNS := time.Since(hedgeStart).Nanoseconds()
	return runStudy(ctx, c, premium, delta, source, start, Timings{HedgeAggregationNS: hedgeNS})
}

func runStudy(ctx context.Context, c Config, premium, initialDelta float64, source PathSource, start time.Time, timings Timings) (Report, error) {
	if ctx == nil {
		return Report{}, fmt.Errorf("context is nil")
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	c.CostsBPS = append([]float64(nil), c.CostsBPS...)
	out := Report{Config: c, Contract: FixedContract(), Premium: premium}
	priceStart := time.Now()
	prices := make([]float64, c.Scenarios)
	discount := math.Exp(-rate * maturity)
	timings.PayoffAggregationNS += time.Since(priceStart).Nanoseconds()

	hedgeStart := time.Now()
	plans, dates := makePlans(c.Steps)
	deltas := make([]float64, len(dates))
	ledgers := make([][scheduleCount]pathLedger, c.Scenarios)
	initial := position{cash: premium}
	initial.trade(initialSpot, initialDelta, 1, math.Exp(rate*maturity))
	out.Schedules = make([]Schedule, len(plans))
	for i, plan := range plans {
		out.Schedules[i] = plan.schedule
	}
	timings.HedgeAggregationNS += time.Since(hedgeStart).Nanoseconds()

	var offset int
	for offset < c.Scenarios {
		numberOfBatches := min(c.Workers, (c.Scenarios-offset+c.BatchSize-1)/c.BatchSize)
		pathStart := time.Now()
		wave, err := generateWave(ctx, c, offset, numberOfBatches, source)
		timings.PathGenerationNS += time.Since(pathStart).Nanoseconds()
		if err != nil {
			return Report{}, err
		}
		for _, batch := range wave {
			priceStart = time.Now()
			for i, path := range batch {
				if len(path) != c.Steps+1 || path[0] != initialSpot || !validSpot(path[c.Steps]) {
					return Report{}, fmt.Errorf("scenario %d has invalid path length or endpoint", offset+i)
				}
				prices[offset+i] = discount * callPayoff(path[c.Steps])
			}
			timings.PayoffAggregationNS += time.Since(priceStart).Nanoseconds()

			hedgeStart = time.Now()
			for i, path := range batch {
				if err := ctx.Err(); err != nil {
					return Report{}, err
				}
				for j, date := range dates {
					spot := path[date.step]
					if !validSpot(spot) {
						return Report{}, fmt.Errorf("scenario %d has invalid spot at hedge step %d", offset+i, date.step)
					}
					deltas[j] = date.delta(spot)
				}
				payoff := callPayoff(path[c.Steps])
				for j, plan := range plans {
					ledgers[offset+i][j] = applyPlan(path, deltas, plan, initial, payoff)
				}
			}
			timings.HedgeAggregationNS += time.Since(hedgeStart).Nanoseconds()
			offset += len(batch)
		}
	}

	priceStart = time.Now()
	mean, stdDev := meanAndStdDev(prices)
	if !finite(mean) || !finite(stdDev) {
		return Report{}, fmt.Errorf("discounted payoff moments overflow")
	}
	sort.Float64s(prices)
	out.MonteCarloPrice = summarizeSorted(prices, mean, stdDev)
	out.PriceError = mean - premium
	out.PriceStdError = stdDev / math.Sqrt(float64(c.Scenarios))
	timings.PayoffAggregationNS += time.Since(priceStart).Nanoseconds()

	hedgeStart = time.Now()
	var err error
	out.Results, err = summarizeHedges(ctx, ledgers, c.CostsBPS)
	if err != nil {
		return Report{}, err
	}
	timings.HedgeAggregationNS += time.Since(hedgeStart).Nanoseconds()
	timings.PricingNS = timings.PathGenerationNS + timings.PayoffAggregationNS
	timings.TotalNS = time.Since(start).Nanoseconds()
	out.Timings = timings
	return out, nil
}

func generateWave(ctx context.Context, c Config, offset, count int, source PathSource) ([][][]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	batches := make([][][]float64, count)
	errs := make([]error, count)
	waveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var pending sync.WaitGroup
	for i := range batches {
		next := offset + i*c.BatchSize
		size := min(c.BatchSize, c.Scenarios-next)
		pending.Go(func() {
			batch, err := source(waveCtx, uint64(next), size)
			if err == nil && len(batch) != size {
				err = fmt.Errorf("expected %d paths, got %d", size, len(batch))
			}
			if err != nil {
				errs[i] = fmt.Errorf("batch starting at scenario %d: %w", next, err)
				cancel()
				return
			}
			batches[i] = batch
		})
	}
	pending.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return nil, err
		}
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return batches, nil
}

func finite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func validSpot(spot float64) bool {
	return spot > 0 && finite(spot)
}

func meanAndStdDev(values []float64) (mean, stdDev float64) {
	var m2 float64
	for i, value := range values {
		difference := value - mean
		mean += difference / float64(i+1)
		m2 += difference * (value - mean)
	}
	if len(values) > 1 {
		stdDev = math.Sqrt(m2 / float64(len(values)-1))
	}
	return mean, stdDev
}

func summarizeSorted(values []float64, mean, stdDev float64) Distribution {
	n := len(values)
	quantile := func(percent int) float64 {
		return values[(percent*n+99)/100-1]
	}
	return Distribution{
		Count: n, Mean: mean, StdDev: stdDev, Min: values[0], Max: values[n-1],
		P01: quantile(1), P05: quantile(5), Median: quantile(50), P95: quantile(95), P99: quantile(99),
	}
}

func summarizeHedges(ctx context.Context, ledgers [][scheduleCount]pathLedger, costs []float64) ([]Result, error) {
	out := make([]Result, 0, scheduleCount*len(costs))
	losses := make([]float64, len(ledgers))
	sampleToPopulation := math.Sqrt(float64(len(ledgers)-1) / float64(len(ledgers)))
	for schedule, count := range rebalances {
		var turnover, terminalTurnover float64
		for i, ledger := range ledgers {
			n := float64(i + 1)
			turnover += (ledger[schedule].turnover - turnover) / n
			terminalTurnover += (ledger[schedule].terminalTurnover - terminalTurnover) / n
		}
		if !finite(turnover) || !finite(terminalTurnover) {
			return nil, fmt.Errorf("%d rebalances: turnover overflow", count)
		}
		for _, cost := range costs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			fraction := cost * basisPoint
			for i, ledger := range ledgers {
				losses[i] = -ledger[schedule].netHedgeError(fraction)
				if !finite(losses[i]) {
					return nil, fmt.Errorf("scenario %d with %d rebalances and %g bps: nonfinite loss", i, count, cost)
				}
			}
			// Sort once for quantiles. RiskFromLosses copies the sample and
			// uses its existing finite-sample loss conventions.
			sort.Float64s(losses)
			summary, err := quantaspindle.RiskFromLosses(losses, tailLevel)
			if err != nil {
				return nil, fmt.Errorf("%d rebalances at %g bps: %w", count, cost, err)
			}
			lossDistribution := summarizeSorted(losses, summary.MeanLoss, summary.StdDevLoss)
			for i, j := 0, len(losses)-1; i <= j; i, j = i+1, j-1 {
				losses[i], losses[j] = -losses[j], -losses[i]
			}
			mean := -summary.MeanLoss
			out = append(out, Result{
				Rebalances: count, CostBPS: cost, MeanHedgeError: mean,
				RMSE:         math.Hypot(mean, summary.StdDevLoss*sampleToPopulation),
				MeanTurnover: turnover, MeanTransactionCost: turnover * fraction,
				MeanTerminalTransactionCost: terminalTurnover * fraction,
				HedgeError:                  summarizeSorted(losses, mean, summary.StdDevLoss),
				Loss:                        lossDistribution,
				LossVaR99:                   summary.VaR, LossES99: summary.ExpectedShortfall, TailCount: summary.TailCount,
			})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
