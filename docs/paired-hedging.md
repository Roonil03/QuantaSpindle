# Paired Heston convergence and delta-band hedging

Both experiments sell one European call on a stock initially worth 100, with strike 100, one year to expiry, a 3% continuously compounded financing rate and zero dividends. The seller receives the model's analytic premium. The hedge holds the 20% Black–Scholes stock delta under both models. Reported losses are in currency units per one-share contract. A positive loss means the seller owes money after liquidating the stock and paying the call. [Contract, model parameters and ledger conventions](hedging.md)

## Heston convergence

Each of 10 seed blocks (9001–9010) contains 65,536 independent paths. On each path, the simulator draws both Brownian drivers on the 1,008-step grid and sums adjacent increments for the other three grids. Each grid evolves its own stock and variance with full-truncation Euler. All grids buy the initial hedge, rebalance at the five exact sixths of a year, liquidate at expiry and charge 5 bp per one-way trade. This holds both the underlying shocks and the hedge dates fixed when comparing discretizations.

For each grid pair, the price difference is the mean pathwise difference in discounted call payoffs. The hedge-loss difference is the mean pathwise difference in terminal losses after fees. The paired standard error is the sample standard deviation of those differences divided by the square root of the path count. The equal-budget independent-grid comparison estimates `sqrt((s_fine² + s_coarse²) / N)` from the marginal sample variances. That is the uncertainty expected with independent draws and the same number of paths per grid. It does not require a second simulation. All differences below are finer minus coarser.

| Grids | Price difference | Paired SE | Independent SE | SE reduction | Mean loss difference | Paired SE | Independent SE | SE reduction |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 126 → 252 | −0.000690 | 0.000712 | 0.020262 | 96.48% | −0.000416 | 0.000271 | 0.005507 | 95.07% |
| 252 → 504 | −0.000155 | 0.000496 | 0.020260 | 97.55% | −0.000015 | 0.000191 | 0.005512 | 96.53% |
| 504 → 1,008 | −0.000445 | 0.000349 | 0.020259 | 98.28% | −0.000125 | 0.000135 | 0.005515 | 97.55% |
| 126 → 1,008 | −0.001290 | 0.000932 | 0.020261 | 95.40% | −0.000555 | 0.000355 | 0.005510 | 93.55% |

All eight paired 95% intervals include zero. The finer grids produce smaller point estimates in this sample, but even with pairing the direction of the grid effect is unresolved. The absolute prices share sampling noise across grids. Each lies within 0.51 standard errors of the continuous-time reference, 9.242521074, independently reproduced using QuantLib 1.40 and Fourier integration.

| Steps | Call price | Price SE | Price minus reference | Mean terminal loss | 99% loss ES |
|---:|---:|---:|---:|---:|---:|
| 126 | 9.236593 | 0.014328 | −0.005928 | 0.104722 | 12.861 |
| 252 | 9.235903 | 0.014326 | −0.006618 | 0.104307 | 12.881 |
| 504 | 9.235748 | 0.014325 | −0.006773 | 0.104292 | 12.889 |
| 1,008 | 9.235303 | 0.014325 | −0.007218 | 0.104167 | 12.892 |

Each grid's pooled 99% ES uses the worst 6,554 of 655,360 terminal losses. Each block's estimate uses 656 of 65,536. The command emits the block estimates as well as the pooled estimates.

## Adaptive stock hedge

At each of the 251 interior grid points the adaptive policy observes the current stock price, time to expiry and shares held. It trades to the current Black–Scholes delta only when the absolute difference between delta and holdings exceeds the frozen band width. Entry and terminal liquidation apply to every policy. Each model and seed supplies one path sample to all competing policies and all fee levels.

The development sample uses seeds 35101–35104 and 4,096 paths per seed and model. For each model and each scheduled policy, band selection minimizes the gap in mean gross turnover. Widths run from 0 to 0.3000 shares in increments of 0.0005, with ties going to the wider band. The four held-out seeds (87101–87104) supply 16,384 paths per seed and model. The comparison calls turnover similar when the relative difference is at most 2%. Expected shortfall (ES) averages the worst 1% of pooled terminal losses, rounded up to a whole number of paths. Nominal fees include entry, interior trades and liquidation. RMSE and ES include the financing of those fees to expiry.

All six held-out comparisons met the turnover criterion. The largest gap was 0.45% rounded up. The adaptive policy had lower observed RMSE and ES in every model, schedule and fee comparison. For example, at 5 bp under Heston, the band matched to the 21-rebalance schedule traded 9 times on average. Mean turnover was 261.60 versus 262.72 and 99% ES was 6.44 versus 8.52. These are held-out point estimates under the specified models.

Each triplet below is in fee order **0 / 1 / 5 bp**. Width is in shares. Trades count interior rebalances. Each pooled tail contains 656 of 65,536 paths per model. Each individual seed's tail contains 164 of 16,384.

| Model | Target | Policy (width) | Mean trades | Mean turnover | Mean nominal fees | Hedge RMSE | 99% loss ES |
|---|---:|---|---:|---:|---|---|---|
| GBM | 5 | Schedule | 5.00 | 188.55 | 0 / 0.0189 / 0.0943 | 2.690 / 2.691 / 2.698 | 9.578 / 9.602 / 9.696 |
| GBM | 5 | Band (0.2775) | 2.39 | 188.72 | 0 / 0.0189 / 0.0944 | 2.443 / 2.444 / 2.451 | 7.279 / 7.305 / 7.408 |
| GBM | 21 | Schedule | 21.00 | 264.52 | 0 / 0.0265 / 0.1323 | 1.451 / 1.452 / 1.464 | 5.008 / 5.044 / 5.186 |
| GBM | 21 | Band (0.1240) | 9.73 | 264.42 | 0 / 0.0264 / 0.1322 | 1.288 / 1.289 / 1.300 | 4.233 / 4.263 / 4.386 |
| GBM | 63 | Schedule | 63.00 | 370.02 | 0 / 0.0370 / 0.1850 | 0.867 / 0.869 / 0.894 | 2.946 / 2.998 / 3.207 |
| GBM | 63 | Band (0.0585) | 30.63 | 368.95 | 0 / 0.0369 / 0.1845 | 0.726 / 0.728 / 0.758 | 2.150 / 2.198 / 2.396 |
| Heston | 5 | Schedule | 5.00 | 190.45 | 0 / 0.0190 / 0.0952 | 3.134 / 3.135 / 3.136 | 12.618 / 12.639 / 12.724 |
| Heston | 5 | Band (0.2860) | 2.11 | 189.85 | 0 / 0.0190 / 0.0949 | 2.870 / 2.871 / 2.875 | 9.379 / 9.399 / 9.481 |
| Heston | 21 | Schedule | 21.00 | 262.72 | 0 / 0.0263 / 0.1314 | 2.128 / 2.129 / 2.135 | 8.339 / 8.376 / 8.522 |
| Heston | 21 | Band (0.1260) | 9.00 | 261.60 | 0 / 0.0262 / 0.1308 | 1.893 / 1.895 / 1.909 | 6.201 / 6.248 / 6.441 |
| Heston | 63 | Schedule | 63.00 | 361.35 | 0 / 0.0361 / 0.1807 | 1.734 / 1.736 / 1.753 | 6.470 / 6.526 / 6.751 |
| Heston | 63 | Band (0.0585) | 28.60 | 359.75 | 0 / 0.0360 / 0.1799 | 1.633 / 1.638 / 1.666 | 5.701 / 5.773 / 6.063 |

## Reproduce

Run from the repository root with Go 1.27.1. The measurements used Windows/amd64. Both commands run on CPU and use the Go standard library. These shell commands keep every generated record in the ignored local directory.

```sh
mkdir -p local/paired
go run ./cmd/qsconverge -paths-per-block 65536 -blocks 10 -first-seed 9001 -workers 8 -cost-bps 5 > local/paired/convergence.json
go run ./cmd/qsband develop > local/paired/development.json
go run ./cmd/qsband freeze -development local/paired/development.json > local/paired/frozen.json
go run ./cmd/qsband evaluate -frozen local/paired/frozen.json > local/paired/evaluation.json
```

For a quick convergence run, use `-blocks 2 -paths-per-block 128`. The adaptive stages use the pinned sample sizes above. Preserve the frozen file before evaluation. The evaluation records its SHA-256 and the development file's SHA-256. Replaying all three adaptive stages with two workers and batches of 97 reproduced the four-worker, batch-128 outputs byte for byte on the measured platform. For an independently generated ledger, reconcile funded cash, stock inventory, fees and the terminal payoff at each event. [Public case-generation instructions](../text-context.md)
