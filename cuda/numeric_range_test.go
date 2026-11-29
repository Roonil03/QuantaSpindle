package cuda

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	qs "github.com/Roonil03/QuantaSpindle"
)

func TestCUDAIntegrationPriceExponentialRange(t *testing.T) {
	b := integrationBackend(t)
	for _, tc := range []struct {
		name              string
		initial, mu, want float64
		steps             int
	}{
		// The first two fixtures also exercise the CPU's retained regression.
		{"exponential underflow", 1e300, -750, 1.90168496347500644e-26, 1},
		{"subnormal exponential", 1e300, -740, 4.18873988004804894e-22, 1},
		{"two finite shrinking steps", 1e300, -500, 5.0759588975494568e-135, 2},
		{"smallest price remains positive", math.SmallestNonzeroFloat64, -.5, math.SmallestNonzeroFloat64, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := qs.DefaultConfig()
			cfg.Paths, cfg.BatchSize, cfg.Workers, cfg.Steps, cfg.DT = 3, 2, 1, tc.steps, 1
			cfg.Assets = []qs.Asset{{InitialPrice: tc.initial, Mu: tc.mu}}
			cpu, err := (qs.CPU{}).Batch(context.Background(), cfg, 0, 3)
			if err != nil {
				t.Fatal(err)
			}
			direct, err := b.Batch(context.Background(), cfg, 0, 3)
			if err != nil {
				t.Fatal(err)
			}
			for i, s := range direct {
				got := s.FinalPrices[0]
				if got <= 0 || math.IsNaN(got) || math.IsInf(got, 0) || (tc.want == math.SmallestNonzeroFloat64 && got != tc.want) || (tc.want != math.SmallestNonzeroFloat64 && math.Abs(got/tc.want-1) > 2e-13) {
					t.Fatalf("terminal price %.17g, want %.17g", got, tc.want)
				}
				if math.Abs(got/cpu[i].FinalPrices[0]-1) > 2e-13 || s.Returns[0] != cpu[i].Returns[0] || s.RealizedVolatility[0] != 0 || s.MaxDrawdown[0] != cpu[i].MaxDrawdown[0] {
					t.Fatalf("deterministic CPU/device metrics differ: CPU=%+v CUDA=%+v", cpu[i], s)
				}
			}
			var streamed []qs.Scenario
			if _, err := qs.Run(context.Background(), cfg, b, func(s qs.Scenario) error { streamed = append(streamed, s); return nil }); err != nil || !reflect.DeepEqual(streamed, direct) {
				t.Fatalf("streaming replay changed range-safe results: %v", err)
			}
			p, err := b.Prepare(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			prepared, err := p.Batch(context.Background(), cfg, 1, 2)
			if err != nil || !reflect.DeepEqual(prepared, direct[1:]) {
				t.Fatalf("prepared replay changed range-safe results: %v", err)
			}
		})
	}
	t.Logf("actual CUDA device: %+v", b.LastMetadata())
}

func TestCUDAIntegrationPriceRangeStillRejectsUnrepresentable(t *testing.T) {
	b := integrationBackend(t)
	for _, tc := range []struct {
		name        string
		initial, mu float64
	}{
		{"true exponential underflow", 1, -750},
		{"smallest price underflow", math.SmallestNonzeroFloat64, -1},
		{"terminal overflow", 1e300, 750},
		// A recovered terminal price cannot make an overflowing simple return
		// representable. This must still fail the required summary check.
		{"return overflow", 1e-300, 750},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := qs.DefaultConfig()
			cfg.Paths, cfg.BatchSize, cfg.Workers, cfg.Steps, cfg.DT = 1, 1, 1, 1, 1
			cfg.Assets = []qs.Asset{{InitialPrice: tc.initial, Mu: tc.mu}}
			if out, err := b.Batch(context.Background(), cfg, 0, 1); !errors.Is(err, ErrExecution) || out != nil {
				t.Fatalf("unrepresentable output accepted: %+v, %v", out, err)
			}
			if _, err := (qs.CPU{}).Batch(context.Background(), cfg, 0, 1); err == nil {
				t.Fatal("negative control should also be unrepresentable on CPU")
			}
			p, err := b.Prepare(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if out, err := p.Batch(context.Background(), cfg, 0, 1); !errors.Is(err, ErrExecution) || out != nil {
				t.Fatalf("prepared unrepresentable output accepted: %+v, %v", out, err)
			}
		})
	}
}
