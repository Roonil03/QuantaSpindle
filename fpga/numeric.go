// Package fpga defines the QuantaSpindle streaming loss-histogram contract.
package fpga

import (
	"fmt"
	"math"

	"github.com/Roonil03/QuantaSpindle"
)

const (
	// MinLoss and MaxLoss are the inclusive limits in portfolio cash units.
	MinLoss = -128
	MaxLoss = 128
	// Scale converts cash units to signed Q16.16 words.
	Scale = 1 << 16
	// HalfQuantum is the maximum distance from a loss to its rounded word.
	HalfQuantum = 0.5 / Scale
	// Bins is the number of unit-width bins, ordered from MinLoss to MaxLoss.
	Bins = MaxLoss - MinLoss
	// MaxSamples is the maximum number of values in one histogram job.
	MaxSamples = 1 << 20
)

// Counts stores bin occupancies in ascending loss order.
type Counts [Bins]uint32

// Quantize validates the cash loss and converts it to Q16.16 using nearest-even
// rounding. Values outside the contract are rejected before rounding.
func Quantize(loss float64) (int32, error) {
	if math.IsNaN(loss) || loss < MinLoss || loss > MaxLoss {
		return 0, fmt.Errorf("loss %g is outside the finite range [%d, %d]", loss, MinLoss, MaxLoss)
	}
	return int32(math.RoundToEven(loss * Scale)), nil
}

// Bin returns the bin for an in-range signed Q16.16 word. An exact interior
// edge goes to the bin on its right. MaxLoss belongs to the final bin.
func Bin(word int32) (int, error) {
	if word < MinLoss*Scale || word > MaxLoss*Scale {
		return 0, fmt.Errorf("Q16.16 word %d is outside [%d, %d]", word, MinLoss*Scale, MaxLoss*Scale)
	}
	return min(int((word-MinLoss*Scale)/Scale), Bins-1), nil
}

// Count accumulates a complete job of Q16.16 losses. Invalid jobs yield no
// partial result.
func Count(words []int32) (Counts, error) {
	var counts Counts
	if len(words) == 0 || len(words) > MaxSamples {
		return counts, fmt.Errorf("histogram job requires 1..%d words, got %d", MaxSamples, len(words))
	}
	for i, word := range words {
		bin, err := Bin(word)
		if err != nil {
			return Counts{}, fmt.Errorf("word %d: %w", i, err)
		}
		counts[bin]++
	}
	return counts, nil
}

// MetricReport gives a bin-based midpoint estimate and closed bounds, in cash
// units, for the quantized and the original empirical losses.
type MetricReport struct {
	MidpointEstimate float64                    `json:"midpoint_estimate"`
	QuantizedBounds  quantaspindle.RiskInterval `json:"quantized_bounds"`
	OriginalBounds   quantaspindle.RiskInterval `json:"original_bounds"`
}

// RiskReport reports empirical VaR and expected shortfall for one histogram.
type RiskReport struct {
	Count             uint64       `json:"count"`
	Confidence        float64      `json:"confidence"`
	TailCount         uint64       `json:"tail_count"`
	VaR               MetricReport `json:"var"`
	ExpectedShortfall MetricReport `json:"expected_shortfall"`
}

// Risk uses the Go loss histogram's rank, tail count and bin-bound semantics.
// OriginalBounds apply when the counted words came from Quantize.
func Risk(counts Counts, confidence float64) (RiskReport, error) {
	var wide [Bins]uint64
	var total uint64
	for i, count := range counts {
		wide[i] = uint64(count)
		total += wide[i]
	}
	if total == 0 || total > MaxSamples {
		return RiskReport{}, fmt.Errorf("histogram job requires 1..%d counts, got %d", MaxSamples, total)
	}
	histogram, err := quantaspindle.NewLossHistogramFromCounts(MinLoss, MaxLoss, wide[:])
	if err != nil {
		return RiskReport{}, err
	}
	bounds, err := histogram.Risk(confidence)
	if err != nil {
		return RiskReport{}, err
	}
	return RiskReport{
		Count:             bounds.Count,
		Confidence:        bounds.Confidence,
		TailCount:         bounds.TailCount,
		VaR:               metricReport(bounds.VaR),
		ExpectedShortfall: metricReport(bounds.ExpectedShortfall),
	}, nil
}

func metricReport(bounds quantaspindle.RiskInterval) MetricReport {
	return MetricReport{
		MidpointEstimate: (bounds.Lower + bounds.Upper) / 2,
		QuantizedBounds:  bounds,
		OriginalBounds: quantaspindle.RiskInterval{
			Lower: max(MinLoss, math.Nextafter(bounds.Lower-HalfQuantum, math.Inf(-1))),
			Upper: min(MaxLoss, math.Nextafter(bounds.Upper+HalfQuantum, math.Inf(1))),
		},
	}
}
