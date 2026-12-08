package hedge

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func near(t *testing.T, got, want, tolerance float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > tolerance {
		t.Errorf("got %.16g, want %.16g within %g", got, want, tolerance)
	}
}

func TestHandReconciledFixture(t *testing.T) {
	got, err := Fixture()
	if err != nil {
		t.Fatal(err)
	}
	near(t, got.Premium, 9.413403383853016, 1e-12)
	near(t, got.Payoff, 20, 0)
	// Reference deltas and cash balances come from the closed-form deltas
	// and a separate hand calculation using half-year growth exp(0.015).
	checks := [...]struct {
		event             string
		shares, cash, fee float64
	}{
		{"open", 0.5987063256829237, -50.51709981700765, 0.05987063256829237},
		{"rebalance", 0.8025379447573484, -73.72446758702571, 0.022421478098186717},
		{"liquidate_and_settle", 0, 1.3695785880830194, 0.09630455337088181},
	}
	for i, want := range checks {
		row := got.Ledger[i]
		if row.Event != want.event {
			t.Errorf("row %d event = %q, want %q", i, row.Event, want.event)
		}
		near(t, row.SharesAfter, want.shares, 1e-12)
		near(t, row.CashAfter, want.cash, 1e-12)
		near(t, row.TransactionCost, want.fee, 1e-12)
		near(t, row.CashAfter, row.CashBefore+row.Interest+row.PremiumCashFlow+
			row.TradeCashFlow-row.TransactionCost+row.PayoffCashFlow, 1e-12)
		if i > 0 {
			near(t, row.CashBefore, got.Ledger[i-1].CashAfter, 0)
			near(t, row.CashBefore+row.Interest, row.CashBefore*math.Exp(0.015), 1e-12)
		}
	}
	near(t, got.Turnover, 178.59666403736088, 1e-12)
	near(t, got.TransactionCost, got.Turnover*0.001, 1e-12)
	near(t, got.TerminalTransactionCost, 0.18075885349700832, 1e-12)
	near(t, got.GrossHedgeError, 1.5503374415800277, 1e-12)
	near(t, got.HedgeError, got.GrossHedgeError-got.TerminalTransactionCost, 1e-12)
}

func TestScheduleDates(t *testing.T) {
	for _, steps := range []int{64, 65, 252, 504} {
		plans, dates := makePlans(steps)
		for j, plan := range plans {
			count := rebalances[j]
			schedule := plan.schedule
			if schedule.Rebalances != count || len(schedule.Steps) != count || len(schedule.Times) != count {
				t.Fatalf("steps=%d, schedule=%+v, want %d trades", steps, schedule, count)
			}
			previous := 0
			for i, step := range schedule.Steps {
				wantStep := int(math.Round(float64((i+1)*steps) / float64(count+1)))
				if step != wantStep || step <= previous || step >= steps || dates[plan.trades[i].deltaIndex].step != step {
					t.Errorf("steps=%d, rebalances=%d, trade=%d: step %d, want interior step %d", steps, count, i, step, wantStep)
				}
				near(t, schedule.Times[i], float64(step)/float64(steps), 0)
				previous = step
			}
		}
	}
}

func TestGBMCommonPathsAndPrice(t *testing.T) {
	config := DefaultConfig()
	config.Workers, config.BatchSize = 3, 96
	first, err := Run(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	config.Workers, config.BatchSize = 1, 127
	second, err := Run(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	if first.Timings.PricingNS != first.Timings.PathGenerationNS+first.Timings.PayoffAggregationNS ||
		first.Timings.TotalNS < first.Timings.PricingNS+first.Timings.HedgeAggregationNS {
		t.Fatalf("overlapping or inconsistent timings: %+v", first.Timings)
	}
	first.Config, second.Config = Config{}, Config{}
	first.Timings, second.Timings = Timings{}, Timings{}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("seeded numerical results changed with the batch or worker count")
	}
	if first.PriceStdError <= 0 || math.Abs(first.PriceError) > 3*first.PriceStdError {
		t.Fatalf("Monte Carlo premium %g vs analytic %g (SE %g)", first.MonteCarloPrice.Mean, first.Premium, first.PriceStdError)
	}
	n := len(config.CostsBPS)
	for i := 0; i < len(first.Results); i += n {
		rows := first.Results[i : i+n]
		free := rows[0]
		for j, row := range rows {
			if row.TailCount != 41 || row.LossVaR99 != row.Loss.P99 || row.LossES99 < row.LossVaR99 {
				t.Fatalf("invalid loss summary for %d rebalances at %g bps: %+v", row.Rebalances, row.CostBPS, row)
			}
			near(t, row.MeanHedgeError, free.MeanHedgeError-row.MeanTerminalTransactionCost, 1e-12)
			near(t, row.MeanTurnover, free.MeanTurnover, 0)
			near(t, row.MeanTransactionCost, row.MeanTurnover*row.CostBPS*0.0001, 1e-12)
			if j > 0 && row.LossES99 <= rows[j-1].LossES99 {
				t.Fatal("positive marginal fees should increase losses in this sample")
			}
		}
	}
}

func TestExactExpectedShortfallBothSigns(t *testing.T) {
	ledgers := make([][scheduleCount]pathLedger, 101)
	for i := range ledgers {
		// Finishing with a gain still gives a valid negative loss and ES.
		for j := range ledgers[i] {
			ledgers[i][j] = pathLedger{grossHedgeError: 101 - float64(i), turnover: 100, terminalTurnover: 100}
		}
	}
	rows, err := summarizeHedges(context.Background(), ledgers, []float64{0, 500})
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		if row.TailCount != 2 {
			t.Fatalf("tail count = %d, want 2", row.TailCount)
		}
		shift := float64(i%2) * 5
		near(t, row.LossVaR99, shift-2, 0)
		near(t, row.LossES99, shift-1.5, 0)
		near(t, row.Loss.Median, shift-51, 0)
		near(t, row.HedgeError.Median, 51-shift, 0)
	}
}

func TestCustomPathsUseExternalPremiumAndFixedPolicy(t *testing.T) {
	config := DefaultConfig()
	config.Scenarios, config.Steps, config.Workers = 1, 64, 1
	source := func(_ context.Context, first uint64, count int) ([][]float64, error) {
		if first != 0 || count != 1 {
			return nil, fmt.Errorf("unexpected path request first=%d count=%d", first, count)
		}
		path := make([]float64, config.Steps+1)
		for i := range path {
			path[i] = 100 + 20*float64(i)/float64(config.Steps)
		}
		return [][]float64{path}, nil
	}
	base, err := RunPaths(context.Background(), config, 8, source)
	if err != nil {
		t.Fatal(err)
	}
	higher, err := RunPaths(context.Background(), config, 9, source)
	if err != nil {
		t.Fatal(err)
	}
	near(t, base.MonteCarloPrice.Mean, 20*math.Exp(-0.03), 1e-14)
	near(t, base.PriceError, base.MonteCarloPrice.Mean-8, 0)
	if base.MonteCarloPrice != higher.MonteCarloPrice || base.PriceStdError != 0 {
		t.Fatal("chosen premium must not change discounted payoffs")
	}
	for i, row := range base.Results {
		near(t, higher.Results[i].MeanHedgeError-row.MeanHedgeError, math.Exp(0.03), 1e-12)
		near(t, higher.Results[i].MeanTurnover, row.MeanTurnover, 0)
	}
}

func TestBoundsAndFailedPathSource(t *testing.T) {
	config := DefaultConfig()
	config.Steps = 63
	if err := ValidateConfig(config); err == nil {
		t.Fatal("63 steps cannot fit 63 intermediate hedges")
	}
	config = DefaultConfig()
	config.CostsBPS = []float64{math.NaN()}
	if err := ValidateConfig(config); err == nil {
		t.Fatal("accepted nonfinite costs")
	}
	config = DefaultConfig()
	config.Workers, config.BatchSize, config.Steps = 1024, 16384, 16384
	if err := ValidateConfig(config); err == nil || !strings.Contains(err.Error(), "storage") {
		t.Fatalf("expected path memory bound, got %v", err)
	}
	config = DefaultConfig()
	config.Scenarios, config.BatchSize = 3, 2
	sourceError := errors.New("test source failure")
	_, err := RunPaths(context.Background(), config, 9, func(_ context.Context, _ uint64, _ int) ([][]float64, error) {
		return nil, sourceError
	})
	if !errors.Is(err, sourceError) {
		t.Fatalf("expected source failure, got %v", err)
	}
	_, err = RunPaths(context.Background(), config, 9, func(_ context.Context, _ uint64, _ int) ([][]float64, error) {
		return nil, nil
	})
	if err == nil || !strings.Contains(err.Error(), "paths") {
		t.Fatalf("expected incomplete batch failure, got %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Run(cancelled, config)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
