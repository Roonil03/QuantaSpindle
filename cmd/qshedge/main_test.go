package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Roonil03/QuantaSpindle/internal/hedge"
)

func TestRunRecords(t *testing.T) {
	type cliRecord struct {
		Version         int                     `json:"schema_version"`
		Operation       string                  `json:"operation"`
		Model           string                  `json:"model"`
		Backend         string                  `json:"backend"`
		Premium         float64                 `json:"premium"`
		ModelParameters *hedge.HestonParameters `json:"model_parameters"`
		Reference       priceReference          `json:"price_reference"`
		Build           struct {
			Available *bool `json:"available"`
		} `json:"build"`
		Price struct {
			Count int `json:"count"`
		} `json:"monte_carlo_price"`
		Hedges []struct {
			Rebalances int     `json:"rebalances"`
			CostBPS    float64 `json:"cost_bps"`
			TailCount  int     `json:"tail_count"`
		} `json:"results"`
		Ledger []struct {
			Event       string  `json:"event"`
			SharesAfter float64 `json:"shares_after"`
		} `json:"ledger"`
	}
	recordFor := func(t *testing.T, args ...string) cliRecord {
		t.Helper()
		var output, diagnostics bytes.Buffer
		if err := run(t.Context(), args, &output, &diagnostics); err != nil {
			t.Fatalf("run: %v\n%s", err, &diagnostics)
		}
		if bytes.Count(output.Bytes(), []byte{'\n'}) != 1 {
			t.Fatalf("expected one JSONL record, got %q", &output)
		}
		var record cliRecord
		if err := json.Unmarshal(output.Bytes(), &record); err != nil {
			t.Fatalf("decode record: %v", err)
		}
		if record.Version != 1 || record.Build.Available == nil {
			t.Fatalf("unexpected record metadata: %+v", record)
		}
		return record
	}

	t.Run("fixture", func(t *testing.T) {
		record := recordFor(t, "-fixture")
		if record.Operation != "fixture" || len(record.Ledger) != 3 || len(record.Hedges) != 0 {
			t.Fatalf("unexpected fixture: %+v", record)
		}
		if close := record.Ledger[2]; close.Event != "liquidate_and_settle" || close.SharesAfter != 0 {
			t.Fatalf("unexpected closing ledger event: %+v", close)
		}
	})

	t.Run("trial", func(t *testing.T) {
		record := recordFor(t, "-paths", "100", "-steps", "64", "-workers", "1")
		if record.Operation != "trial" || record.Model != "gbm" || record.Price.Count != 100 || len(record.Hedges) != 9 {
			t.Fatalf("unexpected trial: %+v", record)
		}
		for _, row := range record.Hedges {
			if row.TailCount != 1 {
				t.Fatalf("unexpected 99%% loss tail: %+v", row)
			}
		}
	})

	t.Run("heston trial", func(t *testing.T) {
		record := recordFor(t, "-model", "heston", "-paths", "100", "-steps", "126", "-workers", "1")
		if record.Operation != "trial" || record.Model != "heston" || record.Backend != hedge.HestonBackend ||
			record.Premium != hedge.HestonPremium || record.Price.Count != 100 || len(record.Hedges) != 9 {
			t.Fatalf("unexpected Heston trial: %+v", record)
		}
		if record.ModelParameters == nil || *record.ModelParameters != hedge.FixedHestonParameters() {
			t.Fatalf("unexpected Heston parameters: %+v", record.ModelParameters)
		}
		ref := record.Reference
		if ref.Method != "quantlib-analytic-heston" || ref.Version != "1.40" ||
			ref.Integration != "gatheral-gauss-laguerre-144" || ref.Source == "" {
			t.Fatalf("unexpected Heston reference provenance: %+v", ref)
		}
	})
}
