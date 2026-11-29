package quantaspindle

import (
	"math"
	"math/big"
	"slices"
	"testing"
)

func TestRiskPreservesFiniteCancellationResidual(t *testing.T) {
	losses := []float64{-math.MaxFloat64, -1e308, 1, 1e308, math.MaxFloat64}
	sum := new(big.Rat)
	for _, value := range losses {
		sum.Add(sum, new(big.Rat).SetFloat64(value))
	}
	want, _ := sum.Quo(sum, big.NewRat(int64(len(losses)), 1)).Float64()
	tolerance := math.Nextafter(want, math.Inf(1)) - want
	failures := 0
	checked := 0
	var checkPermutations func(int)
	checkPermutations = func(start int) {
		if start != len(losses) {
			for next := start; next < len(losses); next++ {
				losses[start], losses[next] = losses[next], losses[start]
				checkPermutations(start + 1)
				losses[start], losses[next] = losses[next], losses[start]
			}
			return
		}
		checked++
		before := slices.Clone(losses)
		result, err := RiskFromLosses(losses, 0.1)
		if err != nil || result.TailCount != len(losses) ||
			!finite(result.StdDevLoss) || !slices.Equal(losses, before) {
			t.Fatalf("RiskFromLosses(%v) = %+v, %v; input after call: %v", before, result, err, losses)
		}
		if math.Abs(result.MeanLoss-want) > tolerance ||
			math.Abs(result.ExpectedShortfall-want) > tolerance {
			if failures == 0 {
				t.Errorf("for %v: mean=%g, shortfall=%g, want %g", losses, result.MeanLoss, result.ExpectedShortfall, want)
			}
			failures++
		}
	}
	checkPermutations(0)
	if failures > 0 {
		t.Errorf("%d of %d permutations exceeded one ULP", failures, checked)
	}
}
