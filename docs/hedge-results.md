# European call hedging results

At 262,144 paths and a one-way fee of 5 basis points, increasing the number of interior rebalances from 5 to 63 lowered 99% expected shortfall from 9.639 to 3.199 per contract under GBM and from 12.776 to 6.882 under Heston. Gross turnover increased in both cases. Both experiments sell the same one-year European call and use the same fixed-volatility Black–Scholes stock hedge. [Contract, ledger and simulation conventions](hedging.md)

## Pricing and coverage

The analytic premium funds the short call at entry. The Monte Carlo estimate averages discounted option payoffs over the paths shared by all nine hedge policies. The table shows the signed difference between that estimate and the model's analytic premium, with its Monte Carlo standard error (MCSE). The primary matrix uses 252 steps and seed 42. Each timed repetition replays the same paths.

| Model | Paths | Analytic premium | MC estimate | Price error | MCSE |
| --- | ---: | ---: | ---: | ---: | ---: |
| GBM | 4,096 | 9.413403 | 9.690854 | +0.277451 | 0.224811 |
| GBM | 16,384 | 9.413403 | 9.484195 | +0.070792 | 0.111036 |
| GBM | 65,536 | 9.413403 | 9.468288 | +0.054885 | 0.055352 |
| GBM | 262,144 | 9.413403 | 9.457842 | +0.044439 | 0.027642 |
| Heston | 4,096 | 9.242521 | 9.311950 | +0.069429 | 0.179742 |
| Heston | 16,384 | 9.242521 | 9.292635 | +0.050114 | 0.090799 |
| Heston | 65,536 | 9.242521 | 9.250676 | +0.008155 | 0.045296 |
| Heston | 262,144 | 9.242521 | 9.273164 | +0.030643 | 0.022718 |

Across 30 seeds per model with 16,384 paths each, the nominal 95% intervals (`estimate ± 1.96 × MCSE`) contained the analytic premium in **30 of 30 GBM** and **29 of 30 Heston** trials. Heston seed 14 gave an interval of [9.251792, 9.612423] around an estimate of 9.432108. Thirty intervals give a coarse diagnostic of coverage. The Heston intervals quantify sampling variability at a fixed time grid, while their inclusion test uses the continuous-time reference. [Prespecified coverage protocol](hedging.md#pricing-coverage-protocol)

## Heston step sensitivity

The three grids use 262,144 paths apiece and separate seeds. Each row met the prespecified check of MCSE at most 0.04 and absolute price error at most `4 × MCSE + allowance`. The analytic reference is 9.242521073959066 from QuantLib 1.40.

| Steps | Seed | MC estimate | Price error | MCSE | Allowance |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 126 | 8101 | 9.267782 | +0.025261 | 0.022650 | 0.08 |
| 252 | 8102 | 9.252707 | +0.010186 | 0.022695 | 0.03 |
| 504 | 8103 | 9.251835 | +0.009314 | 0.022679 | 0.01 |

The 504-step estimate minus the 126-step estimate was −0.015947 with combined MCSE 0.032052, a difference of −0.50 combined standard errors. Sampling uncertainty leaves the direction and rate of the discretization bias unresolved. The comparison below describes the two simulated models at the 252-step grid, using each model's own premium and random stream. [Reference verification](hedging.md#heston-paths-and-reference-premium)

## Hedge risk at 262,144 paths

Each row uses 262,144 terminal hedge errors and 2,622 outcomes for the 99% expected shortfall (ES). The mean error is the signed terminal balance after liquidation and call settlement, with positive values indicating gains. Value at risk (VaR) and ES use losses, which reverse that sign. All monetary values are per contract. Turnover is the mean gross stock notional including entry and liquidation. Terminal fees carry all trading fees forward to expiry. The matrix tails at 4,096, 16,384 and 65,536 paths use 41, 164 and 656 observations per policy respectively. [Risk and fee definitions](hedging.md#reading-a-trial)

### GBM

| Rebalances | Fee (bp) | Mean error | RMSE | 99% VaR | 99% ES | Turnover | Nominal fees | Terminal fees |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 5 | 0 | -0.0004 | 2.684 | 7.585 | 9.521 | 188.86 | 0.0000 | 0.0000 |
| 5 | 1 | -0.0196 | 2.686 | 7.606 | 9.544 | 188.86 | 0.0189 | 0.0192 |
| 5 | 5 | -0.0962 | 2.692 | 7.704 | 9.639 | 188.86 | 0.0944 | 0.0958 |
| 21 | 0 | -0.0007 | 1.450 | 3.975 | 4.998 | 264.75 | 0.0000 | 0.0000 |
| 21 | 1 | -0.0275 | 1.451 | 4.009 | 5.033 | 264.75 | 0.0265 | 0.0269 |
| 21 | 5 | -0.1350 | 1.462 | 4.148 | 5.175 | 264.75 | 0.1324 | 0.1344 |
| 63 | 0 | +0.0007 | 0.867 | 2.348 | 2.938 | 369.98 | 0.0000 | 0.0000 |
| 63 | 1 | -0.0369 | 0.869 | 2.397 | 2.990 | 369.98 | 0.0370 | 0.0376 |
| 63 | 5 | -0.1871 | 0.894 | 2.602 | 3.199 | 369.98 | 0.1850 | 0.1878 |

### Heston

| Rebalances | Fee (bp) | Mean error | RMSE | 99% VaR | 99% ES | Turnover | Nominal fees | Terminal fees |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 5 | 0 | +0.0037 | 3.146 | 9.875 | 12.669 | 190.30 | 0.0000 | 0.0000 |
| 5 | 1 | -0.0156 | 3.146 | 9.895 | 12.691 | 190.30 | 0.0190 | 0.0193 |
| 5 | 5 | -0.0928 | 3.148 | 9.977 | 12.776 | 190.30 | 0.0952 | 0.0965 |
| 21 | 0 | +0.0037 | 2.130 | 6.493 | 8.372 | 262.41 | 0.0000 | 0.0000 |
| 21 | 1 | -0.0229 | 2.131 | 6.532 | 8.408 | 262.41 | 0.0262 | 0.0266 |
| 21 | 5 | -0.1294 | 2.137 | 6.669 | 8.554 | 262.41 | 0.1312 | 0.1331 |
| 63 | 0 | +0.0006 | 1.748 | 5.195 | 6.600 | 361.13 | 0.0000 | 0.0000 |
| 63 | 1 | -0.0360 | 1.750 | 5.247 | 6.657 | 361.13 | 0.0361 | 0.0366 |
| 63 | 5 | -0.1826 | 1.767 | 5.452 | 6.882 | 361.13 | 0.1806 | 0.1832 |

Within a model and schedule, the same stock trades produce the same turnover at every fee rate. The mean terminal error falls by the mean terminal fee, leaving a larger mean loss at 63 rebalances than at 5 for either positive fee. At every tested fee, 63 rebalances had the lowest RMSE and ES of the three schedules in both models.

At 63 rebalances and zero fees, Heston had RMSE 1.748 and 99% ES 6.600, compared with 0.867 and 2.938 under GBM. The fixed-volatility delta is the hedge policy in both simulations. These differences quantify its behavior under the two synthetic path models and include sampling and Heston grid effects. Each VaR and ES is a finite-sample estimate from one master seed.

## CPU timings and memory

The host was an Intel Core i9-11900H at 2.50 GHz with 16 logical CPUs, running Windows 11 (10.0.26300) on amd64. The clean executable used Go 1.27.1 with `GOAMD64=v1` and `CGO_ENABLED=0`. The harness used CPython 3.12.14 and set `GOMAXPROCS=4` for the child. The executable's SHA-256 was `e914eeacecf0be70b43cdbd8d609f7a4e9f381b2c0e4f547540c22f213af4e90`.

Pricing time includes path generation and discounted-payoff aggregation, including summary statistics. Hedge time covers the ledger and hedge statistics on those sampled paths. Study time covers the entire Go study call. Process wall time also covers executable startup, JSON output and process exit. The Heston reference premium was computed separately and embedded in the executable. Windows peak RSS is the highest resident working set over the child process lifetime from `GetProcessMemoryInfo.PeakWorkingSetSize`. The raw records also report Go allocation counters over the study call.

Timing and memory columns give the median of three fresh processes on this host, calculated independently for each metric. Parentheses give the minimum and maximum process wall time. The published sweep started after the local test jobs had stopped. An earlier validation sweep supplied no timing samples to this table.

| Model | Paths | Pricing (ms) | Hedge (ms) | Study (ms) | Process wall (ms) | Peak RSS (MiB) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| GBM | 4,096 | 92.7 | 93.6 | 186.2 | 221.4 (201.4–240.3) | 12.5 |
| GBM | 16,384 | 354.4 | 306.6 | 661.0 | 701.2 (673.9–743.9) | 15.0 |
| GBM | 65,536 | 1,308.7 | 1,253.9 | 2,563.1 | 2,602.0 (2,439.4–2,870.0) | 26.6 |
| GBM | 262,144 | 5,616.9 | 5,907.3 | 11,524.2 | 11,610.7 (10,882.3–16,360.4) | 73.5 |
| Heston | 4,096 | 66.2 | 93.0 | 162.0 | 204.7 (196.7–213.3) | 12.2 |
| Heston | 16,384 | 269.8 | 367.1 | 636.9 | 675.7 (646.6–688.7) | 12.8 |
| Heston | 65,536 | 998.9 | 1,484.7 | 2,492.2 | 2,531.2 (2,351.8–2,554.6) | 25.3 |
| Heston | 262,144 | 3,897.5 | 6,252.1 | 10,213.7 | 10,295.2 (10,197.8–10,552.5) | 69.7 |

At 262,144 paths, hedge time was just over half the median study time in GBM and about 61% in Heston. Cumulative Go allocation medians were 1.182 GB for GBM and 0.590 GB for Heston. GBM uses the general CPU engine, which generates additional per-scenario statistics. Heston generates price paths directly for this study.

The hedge needs intermediate stock prices. The current CUDA backend requires `StorePaths=false` and supports fixed-coefficient GBM only, so both models ran on CPU.

## Reproduce the study

The measured executable came from clean source `37a254f30d6f6716ef8f6717689216e314f0d1e8`. From a current checkout containing the scripts, the following PowerShell commands use a separate checkout for the measured Go source. The harness requires Python 3.11 or newer and a clean executable stamped by Go.

```powershell
$revision = '37a254f30d6f6716ef8f6717689216e314f0d1e8'
git worktree add --detach ../QuantaSpindle-hedge-source $revision
$source = (Resolve-Path ../QuantaSpindle-hedge-source).Path
New-Item -ItemType Directory -Force benchmarks/generated | Out-Null
$exe = Join-Path (Get-Location) 'benchmarks/generated/qshedge.exe'
$env:CGO_ENABLED = '0'
go -C $source build -buildvcs=true -o $exe ./cmd/qshedge
if ($LASTEXITCODE -ne 0) { throw 'qshedge build failed' }
python scripts/hedge_study.py run --exe $exe --output benchmarks/generated/hedge-rerun.jsonl
python scripts/hedge_study.py summarize benchmarks/generated/hedge-rerun.jsonl --output benchmarks/generated/hedge-rerun-summary.json
```

Run from a clean checkout using `go build -buildvcs=true` with the same output path to evaluate its current source. The matrix uses four workers and batches of 128, with 3 fresh processes per sample size per model. The harness runs 24 matrix trials, 60 coverage trials, and 3 Heston grid trials. It can resume a run from its output JSONL and checks that existing records match the recorded build and configuration. [Study harness](../scripts/hedge_study.py)

The manifest identifies the public pull request comments that contain the 87 raw trial records. The fetch verifies the declared byte and record counts and SHA-256 `8ce9d08ecc4aaa08de31969c325d1c045c8f9fdd8f384586ca67ec8f4f386de1` before replacing the destination file. It accepts manifests up to 16 KiB with up to 64 comment IDs, and JSONL up to 16 MiB with up to 4,096 records. The summary command can then reproduce the tables' inputs from that JSONL. [Published trial manifest](hedge-records.json)

```powershell
python scripts/fetch_hedge_results.py docs/hedge-records.json benchmarks/generated/hedge-published.jsonl
python scripts/hedge_study.py summarize benchmarks/generated/hedge-published.jsonl --output benchmarks/generated/hedge-published-summary.json
```
