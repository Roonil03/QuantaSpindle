# Brownian paths and short-call hedge ledgers

Use the conventions below to generate independent synthetic cases. Record the input parameters, random-number generator and seed, time grid, and comparison tolerance with each case. Use years for time, decimal annual rates and volatility, cash per share for stock and option prices, and basis points for one-way transaction fees. The hedging study uses one share per contract and zero dividends. [Study conventions](docs/hedging.md)

## Brownian paths

On a grid with interval length `dt`, sample independent standard normals `Z` and set each Brownian increment to `dW = sqrt(dt) × Z`. A Brownian path starts at zero and accumulates the increments. For risk-neutral geometric Brownian motion with constant rate `r`, volatility `sigma`, and zero dividends, the exact grid update is `S_next = S × exp((r − sigma²/2) × dt + sigma × dW)`.

For a paired comparison across nested grids, draw the finest Brownian increments once. Sum each group of consecutive increments within a coarse interval. Dividing that sum by the square root of the coarse interval length gives the coarse standard normal. Generate a fresh set of increments for each independent path. An independent generator can validate Brownian and lognormal moments or paired-grid identities. To check the application's own replay, repeat the same public CLI run with a different worker count and batch size and compare records by scenario ID. [CLI and replay conventions](README.md)

This example uses a new seed and synthetic model inputs. The two GBM paths share Brownian increments and meet at the coarse grid points up to floating-point rounding.

```python
import math
import random

rng = random.Random(18_407)
initial_spot, rate, volatility = 83.0, 0.025, 0.18
years, fine_steps, group = 0.75, 12, 3
dt = years / fine_steps
fine = [math.sqrt(dt) * rng.gauss(0.0, 1.0) for _ in range(fine_steps)]
coarse = [math.fsum(fine[i:i + group]) for i in range(0, fine_steps, group)]

def spot_path(increments, interval):
    drift = (rate - volatility**2 / 2) * interval
    spots = [initial_spot]
    for d_w in increments:
        spots.append(spots[-1] * math.exp(drift + volatility * d_w))
    return spots

fine_spots = spot_path(fine, dt)
coarse_spots = spot_path(coarse, group * dt)
assert all(math.isclose(a, b, rel_tol=1e-12) for a, b in zip(fine_spots[::group], coarse_spots))
```

For stochastic variance, generate a second independent stream. Given stock increment `dW_s`, independent increment `dW_i`, and correlation `rho`, the variance increment is `rho × dW_s + sqrt(1 − rho²) × dW_i`. Build coarse increments by aggregating each stream over the same intervals. A discretized variance path can differ across grids because the coefficients depend on the simulated variance at each step. For distribution checks, compare sample means and variances to their model values using tolerances chosen before sampling. Under GBM, `log(S_T/S_0)` has mean `(r − sigma²/2) × T` and variance `sigma² × T`.

## Ledger cases

Start with zero shares and zero cash just before selling the call. At entry, receive the premium and buy the initial hedge. Before each later trade or settlement, grow the previous cash balance by `exp(r × elapsed_years)`. For a target position, the signed trade quantity is target shares minus current shares. The cash flow from shares is minus that quantity times spot. The fee is the absolute trade notional times the fee in bps divided by 10,000.

At expiry, trade to zero shares and subtract the cash payoff `max(S_T − strike, 0)`. The resulting cash balance is the terminal hedge error. Positive hedge error is a gain for the short call position, and loss is the negative of hedge error. Turnover sums absolute notional across all trades. Nominal fees sum each fee as paid. Terminal-value fees compound each fee from its payment time to expiry. On a fixed path and with fixed share targets, the zero-fee terminal cash minus the fee-paying terminal cash equals the terminal value of the fees.

The example supplies invented share targets to isolate the accounting. To check a delta policy, calculate the share targets independently from the policy formula and compare them at entry and each rebalance as a separate step.

For a zero-dividend call with remaining time `tau > 0`, the stock delta is `Phi((log(S/K) + (r + sigma²/2) × tau) / (sigma × sqrt(tau)))`, where `Phi` is the standard normal CDF. For a delta band of width `w` shares, keep the current inventory when its distance from delta is at most `w`. Otherwise trade to delta. Two invented spot paths that share the same prefix should produce identical trades throughout that prefix, even if their later prices settle on opposite sides of the strike. At expiry both cases liquidate their remaining inventory and settle their own payoff.

```python
import math

rate, premium, strike = 0.04, 4.50, 85.0
schedule = [(0.0, 82.0, 0.35), (0.25, 88.0, 0.60), (0.75, 91.0, 0.0)]
expiry = schedule[-1][0]

def ledger(fee_bps):
    cash = shares = previous_time = 0.0
    turnover = nominal_fees = terminal_fees = 0.0
    for i, (time, spot, target) in enumerate(schedule):
        cash *= math.exp(rate * (time - previous_time))
        if i == 0:
            cash += premium
        trade_cash = -(target - shares) * spot
        notional = abs(trade_cash)
        fee = notional * fee_bps / 10_000
        cash += trade_cash - fee
        turnover += notional
        nominal_fees += fee
        terminal_fees += fee * math.exp(rate * (expiry - time))
        if time == expiry:
            cash -= max(spot - strike, 0.0)
        shares, previous_time = target, time
    return cash, turnover, nominal_fees, terminal_fees

gross, gross_turnover, _, _ = ledger(0)
net, net_turnover, fees_paid, terminal_fees = ledger(7)
assert math.isclose(gross - net, terminal_fees, abs_tol=1e-12)
assert gross_turnover == net_turnover
assert math.isclose(fees_paid, net_turnover * 7 / 10_000, abs_tol=1e-12)
```

Build additional cases with a terminal spot on each side of the strike, a negative cash balance that accrues financing, and both buy and sell rebalances. For a zero-rate case, terminal-value fees equal nominal fees. For a row-by-row check, keep time, spot, shares before and after, interest, premium, share trade, fee, payoff, and ending cash.
