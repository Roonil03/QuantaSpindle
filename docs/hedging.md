# European call hedging study

The measured hedge risk, pricing coverage, Heston grid sensitivity, and CPU resource use are in the [results and reproduction guide](hedge-results.md).

From the repository root, run the CPU study or inspect the deterministic ledger fixture.

```sh
go run ./cmd/qshedge -model gbm -paths 4096 -steps 252 -seed 42 -workers 4 -batch-size 128
go run ./cmd/qshedge -model heston -paths 4096 -steps 252 -seed 42 -workers 4 -batch-size 128
go run ./cmd/qshedge -fixture
```

Each successful invocation writes one JSONL record to standard output. GBM is the default model, with 4,096 scenarios, 252 steps, seed 1, batches of 128, and up to eight CPU workers based on `GOMAXPROCS`. The step grid needs at least 64 intervals to fit all the hedge schedules. The fixture uses a fixed path and its own fee and event times. The CPU supplies intermediate spot prices for the ledger. The current CUDA backend requires `StorePaths=false`, so it cannot supply the same path data for a matched comparison.

## Contract and cash flows

The study sells one cash-settled European call with a unit multiplier, spot and strike both 100, maturity one year, and no dividends. The constant continuously compounded risk-free rate is 3%. The GBM paths use risk-neutral drift equal to the risk-free rate and volatility of 20%. The short call receives its model's analytic price as the initial cash premium. Both experiments use the same Black–Scholes delta with volatility of 20% for the stock position at entry and at each later rebalance.

For a schedule of `m` interior rebalances and a grid with `n` steps, rebalance `j` uses the nearest grid index to `j*n/(m+1)` for `j = 1, …, m`, rounding ties up. The explicitly separate entry and liquidation trades occur at indices zero and `n`. Each of the schedules with 5, 21, and 63 interior rebalances is crossed with one-way trading fees of 0, 1, and 5 basis points. All nine policies use the same simulated paths as the payoff estimate.

Cash earns or pays the risk-free rate between events. At a trade, the cash balance decreases by the signed share change times spot plus the fee. The fee is the absolute trade notional times the basis-point rate divided by 10,000. Turnover and nominal fees include entry, every rebalance, and liquidation. At expiry, the whole stock position is sold and the short call pays `max(S_T − K, 0)`. The resulting cash balance is the terminal hedge error, with a positive value denoting gain. The terminal value of fees carries each fee forward to expiry at the risk-free rate. On the same path and schedule, gross hedge error minus net hedge error equals this terminal fee amount.

The deterministic fixture has stock prices 100, 110, and 120, with its sole interior rebalance at half a year and a 10 bp fee. It reports the individual cash flows, positions, gross and net terminal hedge error, and both nominal and terminal-value costs. Reconcile ledger identities to absolute tolerance `1e-12` in cash units.

## Heston paths and reference premium

Heston uses initial variance `v₀ = 0.04`, mean-reversion speed `κ = 2`, long-run variance `θ = 0.04`, volatility of variance `σᵥ = 0.3`, and correlation `ρ = −0.7` between stock and variance shocks. Given independent standard normals `Zₛ` and `Z`, the variance shock is `Zᵥ = ρZₛ + sqrt(1−ρ²)Z`. Each step uses the start-of-step nonnegative part `v⁺ = max(v, 0)` in the log-spot and variance equations.

```text
log(S_next) = log(S) + (r − v⁺/2) Δt + sqrt(v⁺ Δt) Zₛ
v_next      = v + κ(θ − v⁺) Δt + σᵥ sqrt(v⁺ Δt) Zᵥ
```

The path generator carries the provisional variance, including negative values, into the next full-truncation Euler step. The spot and variance updates share the same starting variance. The fixed-volatility delta exposes the replication error of that policy under stochastic variance. [Heston (1993)](https://doi.org/10.1093/rfs/6.2.327), [Lord, Koekkoek and van Dijk (2010)](https://doi.org/10.1080/14697680802392496)

The Heston CPU path source uses Go `math/rand/v2` PCG and its normal sampler. For scenario ID `i`, the two state words are `ScenarioSeed(seed, i)` and `ScenarioSeed(seed XOR 0x484553544f4e0001, i)`. The draw order is stock normal followed by independent normal at each step. GBM uses the in-tree SplitMix64-v1/Box–Muller stream. Each model replays its paths when worker count or batch size changes at fixed seed and grid. A shared master seed across models does not give common random numbers.

The fixed Heston premium is **9.242521073959066** per share from QuantLib 1.40 `AnalyticHestonEngine` using Gatheral's complex logarithm and 144-point Gauss–Laguerre integration. A second Laguerre order, adaptive Gauss–Lobatto integration and put–call parity agree within `5.33e-15`. The independent Python calculation gives `9.242521073959068` using the stable Heston characteristic function, Lewis's half-shifted call integral and composite Simpson quadrature. Both implementations also reproduce the published Lewis ATM test price `16.070154917028834` within `2e-14`. [QuantLib engine](https://github.com/lballabio/QuantLib/blob/v1.40/ql/pricingengines/vanilla/analytichestonengine.hpp), [Lewis reference case](https://github.com/lballabio/QuantLib/blob/v1.40/test-suite/hestonmodel.cpp), [The Little Heston Trap](https://www.ma.imperial.ac.uk/~ajacquie/IC_Num_Methods/IC_Num_Methods_Docs/Literature/HestonTrap.pdf), [Lewis (2001), §3](https://www.maths.univ-evry.fr/pages_perso/crepey/Finance/ExpLevy.pdf)

Use a dedicated Python environment to replay the external reference. The recorded run used CPython 3.12.13 and `quantlib-1.40-cp38-abi3-win_amd64.whl`, SHA-256 `993745cdd0e3318b095975dc3b35f8cc2a7de74c215ac5b228a5048acc9bce49`. The Go CLI uses the verified premium as a constant, so the external replay has its own timing and installation. [PyPI 1.40 release files](https://pypi.org/project/QuantLib/1.40/#files)

```sh
python -m pip install --only-binary=:all: --no-deps QuantLib==1.40
python scripts/heston-reference.py
```

## Reading a trial

- `premium` is the analytic call price. `monte_carlo_price` describes the discounted call payoffs and its `mean` is the estimated price. `price_error` is estimate minus analytic price. `price_std_error` uses the sample standard deviation divided by the square root of the scenario count.
- `model` and `backend` identify the path model and CPU implementation. `model_parameters` gives the fixed variance-process parameters for Heston, while `contract.volatility` is the Black–Scholes hedge volatility. `price_reference` identifies the analytic benchmark used for the premium.
- `schedules` lists the grid indices and `results` has a row for each schedule and fee. `hedge_error.count` is the number of sampled paths in each row. Hedge errors, RMSE, and `mean_terminal_transaction_cost` are in terminal cash units. `mean_transaction_cost` averages the sum of nominal fees per path and `mean_turnover` averages the gross notional traded per contract. RMSE is the square root of the mean squared terminal hedge error.
- The `hedge_error` and `loss` distributions use nearest-rank quantiles. Loss reverses the sign of hedge error. The 99% loss VaR is the value at ascending rank `ceil(0.99 × scenarios)`. Loss ES averages the worst `ceil(0.01 × scenarios)` outcomes, with at least one outcome in the tail. `tail_count` gives that sample count. Rank calculations round products within `1e-12` relative tolerance of an integer to that integer before taking the ceiling.
- `timings.pricing_ns` includes `path_generation_ns` and `payoff_aggregation_ns`, so count it only once. `hedge_aggregation_ns` covers the ledger and hedge statistics on already sampled paths. `total_ns` covers the full study run, including setup and bookkeeping. Build metadata collection, Go memory-stat reads, and JSON encoding happen outside those timings.
- `go_allocated_bytes` and `go_allocations` give the difference in Go process counters over the run. `build`, `go`, `os`, `arch`, and `gomaxprocs` record the executable's available provenance. `build` follows the same semantics as [qsbench build identity](benchmarks.md#direct-qsbench-provenance).

## Primary matrix protocol

For each model, use 4,096, 16,384, 65,536, and 262,144 scenarios, each with seed 42, 252 steps, four workers, and batches of 128. Run three timed repetitions per model and sample size using the same seed. Compare the median and range of elapsed times and retain the build provenance and Go allocation deltas. Each repetition replays the same paths, so the sample size for pricing and hedge statistics remains the specified scenario count. Within each trial, compare the three schedules and three fees on the shared paths. At 4,096 paths each loss tail contains 41 paths. The larger trials use 164, 656, and 2,622 paths respectively in each tail estimate.

## Heston step sensitivity protocol

Use 262,144 scenarios per grid, four workers, and batches of 128. Sample three grids with separate master seeds.

- 126 steps, seed 8101, absolute pricing allowance 0.08 per share.
- 252 steps, seed 8102, absolute pricing allowance 0.03 per share.
- 504 steps, seed 8103, absolute pricing allowance 0.01 per share.

For each run report the discounted call payoff mean, sample standard error, and signed difference from the QuantLib premium. Require a standard error at most 0.04 and absolute difference at most four standard errors plus the grid's preregistered allowance. Compare the fine and coarse means using the difference `mean₅₀₄ − mean₁₂₆` and standard error `sqrt(SE₅₀₄² + SE₁₂₆²)`. Sampling uncertainty can obscure time-step bias, so a difference comparable to its standard error leaves the direction and rate of that bias unresolved.

## Pricing coverage protocol

For each model use the 30 distinct master seeds 1 through 30, 16,384 scenarios per seed, 252 steps, four workers, and batches of 128. Keep the contract and nine policies fixed. For each seed, count a hit when the model's analytic price lies within the inclusive interval `estimate ± 1.96 × standard error`. Record a separate hit count out of 30 for each model and keep the underlying JSONL. This finite replication is a diagnostic for the normal-approximation interval. A realized hit rate can differ from its nominal 95% coverage. The Heston interval measures sampling uncertainty at the fixed grid and can also miss the continuous-time reference because of discretization bias.

For example, build the executable once and run the protocol from PowerShell.

```powershell
New-Item -ItemType Directory -Force benchmarks/generated | Out-Null
go build -buildvcs=true -o benchmarks/generated/qshedge.exe ./cmd/qshedge
if ($LASTEXITCODE -ne 0) { throw 'qshedge build failed' }
foreach ($model in 'gbm', 'heston') {
    $records = foreach ($seed in 1..30) {
        & ./benchmarks/generated/qshedge.exe -model $model -paths 16384 -steps 252 -seed $seed -workers 4 -batch-size 128
        if ($LASTEXITCODE -ne 0) { throw "qshedge failed for $model at seed $seed" }
    }
    $recordPath = Join-Path (Get-Location) "benchmarks/generated/hedging-$model-coverage.jsonl"
    [IO.File]::WriteAllLines($recordPath, [string[]]$records)
    $hits = 0
    foreach ($line in $records) {
        $trial = $line | ConvertFrom-Json
        $errorMagnitude = [Math]::Abs($trial.price_error)
        if ($errorMagnitude -le 1.96 * $trial.price_std_error) { $hits++ }
    }
    "$model $hits of $($records.Count) intervals cover the analytic price"
}
```
