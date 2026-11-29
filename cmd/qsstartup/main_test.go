package main

import (
	"encoding/json"
	"flag"
	"io"
	"math"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	qs "github.com/Roonil03/QuantaSpindle"
)

func TestBuildCasesPreservesUniqueExperimentOrder(t *testing.T) {
	cases, err := buildCases("cpu-default,cpu,cuda-cold,cuda-reuse,auto-cold,auto-reuse,cpu-default,cpu", []int{2, 2, 1}, []int{1, 1, 2}, []int{64, 64, 128})
	if err != nil {
		t.Fatal(err)
	}
	type identity struct {
		mode                  string
		paths, workers, batch int
	}
	var got, want []identity
	defaults := qs.DefaultConfig()
	for _, count := range []int{2, 1} {
		want = append(want, identity{"cpu-default", count, defaults.Workers, defaults.BatchSize})
		for _, worker := range []int{1, 2} {
			for _, batch := range []int{64, 128} {
				want = append(want, identity{"cpu", count, worker, batch})
			}
		}
		want = append(want, identity{"cuda-cold", count, 1, 16384}, identity{"cuda-reuse", count, 1, 16384}, identity{"auto-cold", count, defaults.Workers, defaults.BatchSize}, identity{"auto-reuse", count, defaults.Workers, defaults.BatchSize})
	}
	for _, item := range cases {
		cfg := item.config
		got = append(got, identity{item.mode, cfg.Paths, cfg.Workers, cfg.BatchSize})
		model := qs.DefaultConfig()
		model.Paths, model.Workers, model.BatchSize = cfg.Paths, cfg.Workers, cfg.BatchSize
		if !reflect.DeepEqual(cfg, model) {
			t.Fatalf("case identity changed the requested model: %+v", cfg)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("case order = %v, want %v", got, want)
	}
}

func TestBuildCasesNormalizesNumbersAndKeepsModesDistinct(t *testing.T) {
	counts, err := positiveInts("256,0256,+256")
	if err != nil {
		t.Fatal(err)
	}
	defaults := qs.DefaultConfig()
	cases, err := buildCases("cpu-default,cpu,cpu-default", counts, []int{defaults.Workers, defaults.Workers}, []int{defaults.BatchSize, defaults.BatchSize})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || cases[0].mode != "cpu-default" || cases[1].mode != "cpu" || !reflect.DeepEqual(cases[0].config, cases[1].config) {
		t.Fatalf("equivalent numbers or distinct modes grouped incorrectly: %+v", cases)
	}
}

func TestBuildCasesValidatesBeforeMeasurement(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		counts  []int
		workers []int
		batches []int
	}{
		{"cpu-default,unknown", []int{1}, []int{1}, []int{64}},
		{"cpu-default", []int{0}, []int{1}, []int{64}},
		{"cpu", []int{1}, []int{1025}, []int{64}},
		{"cpu", []int{1}, []int{1}, []int{16385}},
	} {
		if _, err := buildCases(tc.mode, tc.counts, tc.workers, tc.batches); err == nil {
			t.Fatalf("accepted invalid sweep: %+v", tc)
		}
	}
}

func startupRecords(t *testing.T, args []string, now func() time.Time) []map[string]json.RawMessage {
	t.Helper()
	oldFlags, oldArgs, oldOutput := flag.CommandLine, os.Args, os.Stdout
	t.Cleanup(func() { flag.CommandLine, os.Args, os.Stdout = oldFlags, oldArgs, oldOutput })
	flag.CommandLine = flag.NewFlagSet("qsstartup", flag.ContinueOnError)
	os.Args = append([]string{"qsstartup"}, args...)
	output, err := os.CreateTemp(t.TempDir(), "startup-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	os.Stdout = output
	if err := runWithClock(now); err != nil {
		t.Fatal(err)
	}
	if _, err := output.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(output)
	var records []map[string]json.RawMessage
	for {
		var record map[string]json.RawMessage
		if err := decoder.Decode(&record); err == io.EOF {
			return records
		} else if err != nil {
			t.Fatalf("invalid benchmark JSONL: %v", err)
		}
		records = append(records, record)
	}
}

func TestStartupZeroDurationKeepsAllTrialsAndMeasuredClocks(t *testing.T) {
	frozen := func() time.Time { return time.Unix(123, 0) }
	records := startupRecords(t, []string{"-modes", "cpu-default", "-paths", "1", "-trials", "5"}, frozen)
	if len(records) != 5 {
		t.Fatalf("short benchmark emitted %d trials, want 5", len(records))
	}
	for i, record := range records {
		for _, field := range []string{"elapsed_ns", "amortized_ns", "prepare_ns", "close_ns", "first_run_ns"} {
			if string(record[field]) != "0" {
				t.Fatalf("invented %s for a below-resolution sample: %s", field, record[field])
			}
		}
		if string(record["run_elapsed_ns"]) != "[0]" || record["scenarios_per_second"] != nil || string(record["trial"]) != strconv.Itoa(i+1) {
			t.Fatalf("zero-duration record lost clocks or fabricated a rate: %+v", record)
		}
	}
}

func TestStartupDeduplicatesCasesAndReversesMeasuredOrder(t *testing.T) {
	frozen := func() time.Time { return time.Unix(123, 0) }
	records := startupRecords(t, []string{"-modes", "cpu,cpu", "-paths", "1,1,2", "-workers", "1,1,2", "-cpu-batches", "1,1", "-trials", "2"}, frozen)
	if len(records) != 8 {
		t.Fatalf("duplicate cases were measured: got %d records", len(records))
	}
	want := [][2]int{{1, 1}, {1, 2}, {2, 1}, {2, 2}, {2, 2}, {2, 1}, {1, 2}, {1, 1}}
	for i, record := range records {
		var cfg qs.Config
		var trial, order int
		if err := json.Unmarshal(record["config"], &cfg); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(record["trial"], &trial); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(record["order"], &order); err != nil {
			t.Fatal(err)
		}
		if cfg.Paths != want[i][0] || cfg.Workers != want[i][1] || trial != i/4+1 || order != i%4+1 {
			t.Fatalf("record %d breaks first-seen or reverse-trial order: %+v", i, record)
		}
	}
}

func TestMeasurePositiveDurationRetainsRate(t *testing.T) {
	cfg := qs.DefaultConfig()
	cfg.Paths = 1
	now := time.Unix(123, 0)
	record, err := measureWithClock(benchCase{"cpu-default", cfg}, "", 1, func() time.Time { now = now.Add(10 * time.Nanosecond); return now })
	if err != nil {
		t.Fatal(err)
	}
	rate, ok := record["scenarios_per_second"].(float64)
	if !ok || rate <= 0 || math.IsInf(rate, 0) || math.IsNaN(rate) || record["elapsed_ns"] != int64(50) {
		t.Fatalf("positive duration lost its finite throughput: %+v", record)
	}
	if _, err := json.Marshal(record); err != nil {
		t.Fatalf("positive sample is not JSON-safe: %v", err)
	}
}
