package quantaspindle

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"testing"
)

func TestCPUAdjacentDeterministicVolatility(t *testing.T) {
	for _, pair := range [][2]float64{
		{1, math.Nextafter(1, 2)},
		{-1, math.Nextafter(-1, -2)},
		{1e-170, math.Nextafter(1e-170, 1)},
		{1e-300, math.Nextafter(1e-300, 1)},
		{math.SmallestNonzeroFloat64, 2 * math.SmallestNonzeroFloat64},
	} {
		for _, steps := range []int{2, 3, 64} {
			for _, reverse := range []bool{false, true} {
				t.Run(fmt.Sprintf("%g/steps=%d/reverse=%t", pair[0], steps, reverse), func(t *testing.T) {
					a, b := pair[0], pair[1]
					if reverse {
						a, b = b, a
					}
					c := onePathConfig()
					c.Steps, c.DT = steps, 1
					c.Regimes = []Regime{{Mu: []float64{a}, Sigma: []float64{0}}, {Mu: []float64{b}, Sigma: []float64{0}}}
					c.Transition = [][]float64{{0, 1}, {0, 1}}
					got, err := (CPU{}).Batch(context.Background(), c, 0, 1)
					if err != nil {
						t.Fatal(err)
					}
					// One observation a followed by steps-1 observations b has
					// sample variance (a-b)^2/steps. For two, this is d/sqrt(2).
					want := math.Abs(a-b) / math.Sqrt(float64(steps))
					volatilityClose(t, got[0].RealizedVolatility[0], want)
				})
			}
		}
	}
}

// Exact binary rational arithmetic evaluates the variance without an offset
// mean or float64 products; only its final square root/division are rounded.
func referenceStreamingVolatility(values []float64, sqrtDT float64) float64 {
	sum, squares := new(big.Rat), new(big.Rat)
	for _, value := range values {
		x := new(big.Rat).SetFloat64(value)
		sum.Add(sum, x)
		squares.Add(squares, new(big.Rat).Mul(x, x))
	}
	n := int64(len(values))
	variance := new(big.Rat).Mul(squares, big.NewRat(n, 1))
	variance.Sub(variance, new(big.Rat).Mul(sum, sum))
	variance.Quo(variance, big.NewRat(n*(n-1), 1))
	stddev := new(big.Float).SetPrec(256).SetRat(variance)
	stddev.Sqrt(stddev)
	stddev.Quo(stddev, new(big.Float).SetPrec(256).SetFloat64(sqrtDT))
	result, _ := stddev.Float64()
	return result
}

func volatilityClose(t *testing.T, got, want float64) {
	t.Helper()
	if math.IsInf(want, 1) {
		if got != want {
			t.Fatalf("volatility %.17g, want overflow", got)
		}
		return
	}
	if !finite(got) || (want == 0 && got != 0) || (want > 0 && got <= 0) || math.Abs(got-want) > math.Max(2e-15*want, math.SmallestNonzeroFloat64) {
		t.Fatalf("volatility %.17g, want %.17g", got, want)
	}
}

func TestStreamingVolatilityOffsetsAndScales(t *testing.T) {
	for _, base := range []float64{1, -1, 1e-170, 1e-300, 0x1p-1050, 1e300, -1e300} {
		values := []float64{base, math.Nextafter(base, math.Inf(1)), math.Nextafter(base, math.Inf(-1)), base}
		for _, sqrtDT := range []float64{1, .5, 1e-150, 1e150} {
			want := referenceStreamingVolatility(values, sqrtDT)
			var permute func(int)
			permute = func(first int) {
				if first < len(values) {
					for i := first; i < len(values); i++ {
						values[first], values[i] = values[i], values[first]
						permute(first + 1)
						values[first], values[i] = values[i], values[first]
					}
					return
				}
				m := scaledMoments{inverse: 1}
				for i, value := range values {
					m.add(value, i+1)
				}
				volatilityClose(t, m.annualizedStdDev(len(values), sqrtDT), want)
			}
			permute(0)
		}
	}
}

func TestStreamingVolatilityMixedScales(t *testing.T) {
	for _, values := range [][]float64{
		{-.3, .4, .1, -.2},
		{1e-300, -1e-300, 2e-300, 0},
		{1e300, 1e300, 1e300, 1e-300},
		{1e-300, 1e-300, 1e-300, 1e300},
		{0, 0, 0, 1e-300},
		{1e-300, 1e-300, 1e-300, 0},
		{1e300, 1e300, 1e300, 0},
		{-1e300, -1e300, -1e300, 1e-300},
		{math.MaxFloat64, math.MaxFloat64, math.MaxFloat64, math.SmallestNonzeroFloat64},
		{math.MaxFloat64, -math.MaxFloat64},
		{math.MaxFloat64, math.MaxFloat64},
		{math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64},
		{0, 0, 0, 0},
	} {
		m := scaledMoments{inverse: 1}
		for i, value := range values {
			m.add(value, i+1)
		}
		volatilityClose(t, m.annualizedStdDev(len(values), 1), referenceStreamingVolatility(values, 1))
	}
	for _, reverse := range []bool{false, true} {
		values := make([]float64, 1025)
		for i := range values {
			values[i] = 1e300
		}
		values[len(values)-1] = 1e-300
		if reverse {
			values[0], values[len(values)-1] = values[len(values)-1], values[0]
		}
		m := scaledMoments{inverse: 1}
		for i, value := range values {
			m.add(value, i+1)
		}
		volatilityClose(t, m.annualizedStdDev(len(values), 1), referenceStreamingVolatility(values, 1))
	}
}

var benchmarkStreamingVolatility float64

func BenchmarkStreamingVolatility(b *testing.B) {
	for _, magnitude := range []float64{1, 1e-300} {
		b.Run(fmt.Sprintf("scale=%g", magnitude), func(b *testing.B) {
			var values [252]float64
			rng := random{state: 1}
			for i := range values {
				values[i] = magnitude * rng.normal()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m := scaledMoments{inverse: 1}
				for j, value := range values {
					m.add(value, j+1)
				}
				benchmarkStreamingVolatility = m.annualizedStdDev(len(values), 1)
			}
		})
	}
}
