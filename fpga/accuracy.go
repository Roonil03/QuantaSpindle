package fpga

import (
	"fmt"
	"math"
	"sort"

	"github.com/Roonil03/QuantaSpindle"
)

// MetricAccuracy separates signed errors in one empirical tail-risk measure.
// The oracle midpoint uses the contract-rounded losses and independent bins.
type MetricAccuracy struct {
	OriginalExact       float64 `json:"original_exact"`
	QuantizedExact      float64 `json:"quantized_exact"`
	OracleMidpoint      float64 `json:"oracle_midpoint"`
	QuantizationError   float64 `json:"quantization_error"`   // QuantizedExact minus OriginalExact.
	BinningError        float64 `json:"binning_error"`        // OracleMidpoint minus QuantizedExact.
	ImplementationError float64 `json:"implementation_error"` // Reported midpoint minus OracleMidpoint.
	OriginalInBounds    bool    `json:"original_in_bounds"`
	QuantizedInBounds   bool    `json:"quantized_in_bounds"`
}

// AccuracyReport checks the input words, observed bin counts, and tail risk
// against independently rounded and binned losses. Count mismatches compare
// against the actual words to isolate counting from encoding errors.
type AccuracyReport struct {
	ComparedSamples        int            `json:"compared_samples"`
	Confidence             float64        `json:"confidence"`
	WordMismatches         int            `json:"word_mismatches"`
	BinCountMismatches     int            `json:"bin_count_mismatches"`
	ExpectedObservedCounts Counts         `json:"-"`
	VaR                    MetricAccuracy `json:"var"`
	ExpectedShortfall      MetricAccuracy `json:"expected_shortfall"`
}

// CompareAccuracy is an offline check that retains the losses and calls the
// exact Go sorted risk computation on both originals and oracle-rounded values.
// words are the actual input to the device and observed are the returned counts.
func CompareAccuracy(original []float64, words []int32, observed Counts, confidence float64) (AccuracyReport, error) {
	if len(original) != len(words) || len(original) == 0 || len(original) > MaxSamples {
		return AccuracyReport{}, fmt.Errorf("accuracy requires matching loss and word vectors of length 1..%d", MaxSamples)
	}
	report := AccuracyReport{ComparedSamples: len(original), Confidence: confidence}
	quantized := make([]float64, len(original))
	var oracleCounts Counts
	for i, loss := range original {
		if math.IsNaN(loss) || loss < MinLoss || loss > MaxLoss {
			return AccuracyReport{}, fmt.Errorf("accuracy loss %d is outside the finite range [%d, %d]", i, MinLoss, MaxLoss)
		}
		if words[i] < MinLoss*Scale || words[i] > MaxLoss*Scale {
			return AccuracyReport{}, fmt.Errorf("accuracy word %d is outside the loss range", i)
		}
		word := oracleWord(loss)
		if words[i] != word {
			report.WordMismatches++
		}
		quantized[i] = float64(word) / Scale
		oracleCounts[oracleBin(quantized[i])]++
		report.ExpectedObservedCounts[oracleBin(float64(words[i])/Scale)]++
	}
	var observedTotal uint64
	for i, expected := range report.ExpectedObservedCounts {
		observedTotal += uint64(observed[i])
		if observed[i] != expected {
			report.BinCountMismatches++
		}
	}
	if observedTotal != uint64(len(words)) {
		return AccuracyReport{}, fmt.Errorf("observed histogram has %d counts for %d input words", observedTotal, len(words))
	}
	referenceOriginal, err := quantaspindle.RiskFromLosses(original, confidence)
	if err != nil {
		return AccuracyReport{}, err
	}
	referenceQuantized, err := quantaspindle.RiskFromLosses(quantized, confidence)
	if err != nil {
		return AccuracyReport{}, err
	}
	risk, err := Risk(observed, confidence)
	if err != nil {
		return AccuracyReport{}, fmt.Errorf("observed histogram: %w", err)
	}
	report.VaR = compareMetric(referenceOriginal.VaR, referenceQuantized.VaR,
		float64(oracleBin(referenceQuantized.VaR)+MinLoss)+0.5, risk.VaR)
	report.ExpectedShortfall = compareMetric(referenceOriginal.ExpectedShortfall, referenceQuantized.ExpectedShortfall,
		oracleTailMidpoint(oracleCounts, referenceQuantized.TailCount), risk.ExpectedShortfall)
	return report, nil
}

func oracleWord(loss float64) int32 {
	scaled := loss * Scale
	lower := math.Floor(scaled)
	midpoint := lower + 0.5
	if scaled > midpoint || (scaled == midpoint && int32(lower)%2 != 0) {
		lower++
	}
	return int32(lower)
}

func oracleBin(decoded float64) int {
	return sort.Search(Bins-1, func(index int) bool {
		return decoded < float64(MinLoss+index+1)
	})
}

func oracleTailMidpoint(counts Counts, tailCount int) float64 {
	// Sum twice each selected midpoint to keep the sum exact through division.
	var twiceSum int64
	remaining := tailCount
	for i := Bins - 1; i >= 0 && remaining > 0; i-- {
		take := min(remaining, int(counts[i]))
		twiceSum += int64(take) * int64(2*(MinLoss+i)+1)
		remaining -= take
	}
	return float64(twiceSum) / float64(2*tailCount)
}

func compareMetric(original, quantized, midpoint float64, reported MetricReport) MetricAccuracy {
	return MetricAccuracy{
		OriginalExact:       original,
		QuantizedExact:      quantized,
		OracleMidpoint:      midpoint,
		QuantizationError:   quantized - original,
		BinningError:        midpoint - quantized,
		ImplementationError: reported.MidpointEstimate - midpoint,
		OriginalInBounds:    reported.OriginalBounds.Lower <= original && original <= reported.OriginalBounds.Upper,
		QuantizedInBounds:   reported.QuantizedBounds.Lower <= quantized && quantized <= reported.QuantizedBounds.Upper,
	}
}
