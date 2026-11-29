package quantaspindle

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

func rationalPortfolioLoss(initial, final, holdings []float64) float64 {
	sum := new(big.Rat)
	for i, price := range initial {
		difference := new(big.Rat).Sub(new(big.Rat).SetFloat64(price), new(big.Rat).SetFloat64(final[i]))
		difference.Mul(difference, new(big.Rat).SetFloat64(holdings[i]))
		sum.Add(sum, difference)
	}
	value, _ := sum.Float64()
	return value
}

func TestPortfolioLossDifferenceAndProductResiduals(t *testing.T) {
	upper := math.Nextafter(25, 26)
	h := math.Ldexp(1, 48)
	unit := math.Nextafter(1, 2)
	for _, tc := range []struct {
		name                     string
		initial, final, holdings []float64
	}{
		{"reported unit holdings", []float64{100, 100}, []float64{25, upper}, []float64{1, -1}},
		{"reported scaled holdings", []float64{100, 100}, []float64{25, upper}, []float64{h, -h}},
		{"fractional holdings", []float64{100, 100}, []float64{25, upper}, []float64{.25, -.25}},
		{"product residual", []float64{3, 2}, []float64{math.Nextafter(2, 0), 1}, []float64{unit, -math.Nextafter(unit, 2)}},
		{"overflowing products retain difference", []float64{math.MaxFloat64, math.MaxFloat64}, []float64{1, math.Nextafter(1, 2)}, []float64{math.MaxFloat64, -math.MaxFloat64}},
		{"underflowing products aggregate", []float64{2 * math.SmallestNonzeroFloat64, 2 * math.SmallestNonzeroFloat64}, []float64{math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64}, []float64{.5, .5}},
		{"true zero", []float64{100, 100, 100}, []float64{25, upper, math.Nextafter(upper, 26)}, []float64{h, -2 * h, h}},
		{"extreme cancellation", []float64{2, 2, 2}, []float64{1, 1, 1}, []float64{math.MaxFloat64, -math.MaxFloat64, math.SmallestNonzeroFloat64}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := rationalPortfolioLoss(tc.initial, tc.final, tc.holdings)
			var permute func(int)
			permute = func(start int) {
				if start == len(tc.initial) {
					got, err := PortfolioLoss(tc.initial, tc.final, tc.holdings)
					if err != nil || got != want {
						t.Fatalf("loss %.17g, want exact rational %.17g; error %v", got, want, err)
					}
					return
				}
				for i := start; i < len(tc.initial); i++ {
					for _, values := range [][]float64{tc.initial, tc.final, tc.holdings} {
						values[start], values[i] = values[i], values[start]
					}
					permute(start + 1)
					for _, values := range [][]float64{tc.initial, tc.final, tc.holdings} {
						values[start], values[i] = values[i], values[start]
					}
				}
			}
			permute(0)
		})
	}
}

func TestPortfolioLossRationalFiniteRangeSamples(t *testing.T) {
	rng := rand.New(rand.NewPCG(60, 61))
	prices := []float64{math.SmallestNonzeroFloat64, 1e-300, 1e-150, .25, 1, math.Nextafter(1, 2), 25, math.Nextafter(25, 26), 100, 1e150, 1e300, math.MaxFloat64}
	holdings := []float64{0, .1, -.25, math.Nextafter(1, 2), -1, 0x1p48, -0x1p48, 1e-300, -1e300, math.MaxFloat64}
	for sample := 0; sample < 1000; sample++ {
		initial, final, positions := make([]float64, 4), make([]float64, 4), make([]float64, 4)
		for i := range initial {
			initial[i], final[i] = prices[rng.IntN(len(prices))], prices[rng.IntN(len(prices))]
			positions[i] = holdings[rng.IntN(len(holdings))]
		}
		want := rationalPortfolioLoss(initial, final, positions)
		got, err := PortfolioLoss(initial, final, positions)
		if !finite(want) {
			if err == nil {
				t.Fatalf("sample %d accepted true overflow", sample)
			}
			continue
		}
		// Two adjacent-float steps for ordinary compensated arithmetic;
		// range-boundary and severe-cancellation recomputation rounds once.
		tolerance := 2 * math.Abs(want-math.Nextafter(want, 0))
		if err != nil || !finite(got) || math.Abs(got-want) > tolerance {
			t.Fatalf("sample %d: loss %.17g, rational %.17g, tolerance %g, error %v", sample, got, want, tolerance, err)
		}
	}
}

func rationalSalePrice(mid, spread, temporary float64) float64 {
	fraction := new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).SetFloat64(spread))
	fraction.Sub(fraction, new(big.Rat).SetFloat64(temporary))
	fraction.Mul(fraction, new(big.Rat).SetFloat64(mid))
	price, _ := fraction.Float64()
	return price
}

func TestSquareRootImpactPositiveSaleBoundary(t *testing.T) {
	for _, mid := range []float64{16, 1.25, 0x1p-1020, 0x1p500, math.MaxFloat64} {
		for _, spread := range []float64{.25, .5, .75} {
			for _, quantity := range []float64{-1, -0x1p-100, -0x1p100} {
				// Exclude genuinely overflowing costs from the positive-price cases.
				if !finite(mid * math.Abs(quantity)) {
					continue
				}
				t.Run(fmt.Sprintf("%g/%g/%g", mid, spread, quantity), func(t *testing.T) {
					temporary := math.Nextafter(1-spread, 0)
					model := SquareRootImpact{Volatility: 1, DailyVolume: math.Abs(quantity), HalfSpread: spread, Temporary: temporary}
					want := rationalSalePrice(mid, spread, temporary)
					got, err := model.Execute(mid, quantity)
					if want == 0 {
						if err == nil {
							t.Fatal("accepted price that rounds to zero")
						}
						return
					}
					if err != nil || got.ExecutionPrice != want || got.CashChange != -quantity*want || got.PostTradeMid != mid || got.TemporaryImpact != temporary {
						t.Fatalf("execution %+v error %v; rational price %.17g", got, err, want)
					}
					adjustment := new(big.Rat).Add(new(big.Rat).SetFloat64(spread), new(big.Rat).SetFloat64(temporary))
					adjustment.Mul(adjustment, new(big.Rat).SetFloat64(mid))
					adjustment.Mul(adjustment, new(big.Rat).SetFloat64(-quantity))
					cost, _ := adjustment.Float64()
					if math.Abs(got.Cost-cost) > math.Abs(cost-math.Nextafter(cost, 0)) {
						t.Fatalf("cost %.17g, rational %.17g", got.Cost, cost)
					}
					if mid == 16 && spread == .5 && quantity == -1 && got.Cost != 16 {
						t.Fatalf("reported sale cost %g, want 16", got.Cost)
					}
				})
			}
		}
	}
}

func TestSquareRootImpactStillRejectsNonpositiveSaleBoundary(t *testing.T) {
	for _, temporary := range []float64{.5, math.Nextafter(.5, 1), .75} {
		model := SquareRootImpact{Volatility: 1, DailyVolume: 1, HalfSpread: .5, Temporary: temporary}
		if price := rationalSalePrice(16, .5, temporary); price > 0 {
			t.Fatal("fixture must have a nonpositive exact price")
		}
		if _, err := model.Execute(16, -1); err == nil {
			t.Fatal("accepted genuine zero or negative sale price")
		}
	}
	model := SquareRootImpact{Volatility: 1, DailyVolume: 1, HalfSpread: .5, Temporary: math.Nextafter(.5, 0)}
	if _, err := model.Execute(0x1p-1021, -1); err == nil {
		t.Fatal("accepted positive price that underflows to zero")
	}
}

func TestOrdinaryRoundingPathsAllocateNoMemory(t *testing.T) {
	model := SquareRootImpact{Volatility: .2, DailyVolume: 100, HalfSpread: .01, Temporary: .1}
	if allocations := testing.AllocsPerRun(100, func() {
		if _, err := model.Execute(100, -1); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("ordinary execution allocated %g times", allocations)
	}
	initial, final, holdings := []float64{100, 80, 60}, []float64{99.25, 79.5, 59.25}, []float64{.1, -.2, .3}
	if allocations := testing.AllocsPerRun(100, func() {
		if _, err := PortfolioLoss(initial, final, holdings); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("ordinary portfolio allocated %g times", allocations)
	}
}
