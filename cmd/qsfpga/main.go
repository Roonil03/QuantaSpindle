// Command qsfpga runs and checks opt-in portfolio loss histograms.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/Roonil03/QuantaSpindle/fpga"
)

const schemaVersion = 1

type options struct {
	mode, runner, source string
	paths, jobSize       int
	seed                 uint64
	stall                uint64
	timeout              time.Duration
}

type timing struct {
	Generation      time.Duration `json:"generation"`
	Preparation     time.Duration `json:"preparation"`
	Transfer        time.Duration `json:"transfer"`
	Processing      time.Duration `json:"processing"`
	Finish          time.Duration `json:"finish"`
	Total           time.Duration `json:"total"`
	Audit           time.Duration `json:"audit"`
	SimulatorRead   time.Duration `json:"simulator_read,omitempty"`
	SimulatorWrite  time.Duration `json:"simulator_write,omitempty"`
	ProcessElapsed  time.Duration `json:"process_elapsed,omitempty"`
	ProcessOverhead time.Duration `json:"process_overhead,omitempty"`
}

type riskResult struct {
	fpga.RiskReport
	Accuracy fpga.AccuracyReport `json:"accuracy"`
}

type report struct {
	SchemaVersion    int                   `json:"schema_version"`
	ExecutionPath    string                `json:"execution_path"`
	ProtocolVersion  int                   `json:"host_protocol_version,omitempty"`
	GoVersion        string                `json:"go_version"`
	Source           string                `json:"source"`
	GeneratorVersion string                `json:"generator_version"`
	Seed             *uint64               `json:"seed"`
	Job              uint64                `json:"job"`
	Offset           uint64                `json:"offset"`
	Samples          int                   `json:"samples"`
	Accepted         int                   `json:"accepted"`
	LossSHA256       string                `json:"loss_sha256"`
	WordSHA256       string                `json:"word_sha256"`
	SimulatorVariant string                `json:"simulator_variant,omitempty"`
	StallPeriod      uint32                `json:"stall_period"`
	SimulatedCycles  *fpga.SimulatedCycles `json:"simulated_cycles,omitempty"`
	Timing           timing                `json:"timing_ns"`
	Counts           fpga.Counts           `json:"counts"`
	Risk             [2]riskResult         `json:"risk"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "qsfpga:", err)
		os.Exit(1)
	}
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("qsfpga", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.mode, "mode", "go", "execution path: go or rtl-sim")
	flags.StringVar(&opts.runner, "runner", "", "RTL simulator executable (required in rtl-sim mode)")
	flags.StringVar(&opts.source, "source", "portfolio", "loss source: portfolio, stdin, ordinary, heavy, boundary, spread, or hot")
	flags.IntVar(&opts.paths, "paths", 4096, "generated sample count, or the number of stdin losses per job")
	flags.IntVar(&opts.jobSize, "job-size", 0, "maximum job size for generated losses (zero uses paths)")
	flags.Uint64Var(&opts.seed, "seed", 1, "generator seed")
	flags.Uint64Var(&opts.stall, "stall", 0, "RTL backpressure period in cycles (0 or 2..1000000)")
	flags.DurationVar(&opts.timeout, "timeout", 30*time.Second, "deadline for each job including source and audit")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() != 0 {
		return opts, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	switch opts.mode {
	case "go":
		if opts.runner != "" || opts.stall != 0 {
			return opts, fmt.Errorf("-runner and nonzero -stall require -mode rtl-sim")
		}
	case "rtl-sim":
		if opts.runner == "" {
			return opts, fmt.Errorf("-mode rtl-sim requires -runner")
		}
	case "hardware", "fpga":
		return opts, fmt.Errorf("FPGA hardware execution is unsupported; use -mode rtl-sim with a simulator executable")
	default:
		return opts, fmt.Errorf("unknown mode %q; choose go or rtl-sim", opts.mode)
	}
	if opts.stall == 1 || opts.stall > fpga.MaxStallPeriod {
		return opts, fmt.Errorf("-stall must be 0 or in [2,%d]", fpga.MaxStallPeriod)
	}
	if opts.timeout <= 0 {
		return opts, fmt.Errorf("-timeout must be positive")
	}
	switch opts.source {
	case "stdin":
		if opts.jobSize != 0 {
			return opts, fmt.Errorf("for -source stdin, set the job size with -paths")
		}
		if opts.paths < 1 || opts.paths > fpga.MaxSamples {
			return opts, fmt.Errorf("for -source stdin, -paths must be in [1,%d]", fpga.MaxSamples)
		}
		opts.jobSize = opts.paths
	case "portfolio", "ordinary", "heavy", "boundary", "spread", "hot":
		const maxPaths = 1_000_000_000
		if opts.paths < 1 || opts.paths > maxPaths {
			return opts, fmt.Errorf("-paths must be in [1,%d]", maxPaths)
		}
		if opts.jobSize == 0 {
			opts.jobSize = opts.paths
		}
		if opts.jobSize < 1 || opts.jobSize > fpga.MaxSamples {
			return opts, fmt.Errorf("generated jobs must have 1..%d samples; set -job-size to split a larger run", fpga.MaxSamples)
		}
	default:
		return opts, fmt.Errorf("unknown source %q", opts.source)
	}
	return opts, nil
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	opts, err := parseOptions(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	generator, next := newSource(opts, stdin)
	out := json.NewEncoder(stdout)

	var offset uint64
	for job := uint64(1); ; job++ {
		count := opts.jobSize
		if opts.source != "stdin" {
			count = min(count, opts.paths-int(offset))
			if count == 0 {
				return nil
			}
		}
		jobCtx, cancel := context.WithTimeout(ctx, opts.timeout)
		record, err := runJob(jobCtx, opts, job, offset, count, generator, next)
		if err == nil {
			err = jobCtx.Err()
		}
		cancel()
		if err == io.EOF {
			if offset == 0 {
				return fmt.Errorf("stdin did not contain any losses")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("job %d at loss offset %d: %w", job, offset, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := out.Encode(record); err != nil {
			return fmt.Errorf("write result for job %d: %w", job, err)
		}
		offset += uint64(record.Samples)
	}
}

func runJob(ctx context.Context, opts options, job, offset uint64, count int, generator string, next lossSource) (report, error) {
	start := time.Now()
	losses, err := next(ctx, offset, count)
	if err != nil {
		return report{}, err
	}
	generation := time.Since(start)

	prepareStart := time.Now()
	words, lossHash, wordHash, err := prepare(ctx, losses)
	if err != nil {
		return report{}, err
	}
	record := report{
		SchemaVersion: schemaVersion, ExecutionPath: "go-cpu", GoVersion: runtime.Version(),
		Source: opts.source, GeneratorVersion: generator, Job: job, Offset: offset, Samples: len(losses),
		LossSHA256: lossHash, WordSHA256: wordHash, StallPeriod: uint32(opts.stall),
		Timing: timing{Generation: generation, Preparation: time.Since(prepareStart)},
	}
	if opts.source != "stdin" {
		record.Seed = &opts.seed
	}
	var validation time.Duration
	if opts.mode == "rtl-sim" {
		result, err := fpga.RunSimulator(ctx, opts.runner, words, record.StallPeriod)
		if err != nil {
			return report{}, err
		}
		record.ExecutionPath, record.ProtocolVersion = "rtl-sim", fpga.HostProtocolVersion
		record.SimulatorVariant, record.SimulatedCycles = result.Variant, &result.Cycles
		record.Counts, record.Accepted = result.Counts, result.Accepted
		rt := result.Timing
		record.Timing.Preparation += rt.Preparation
		record.Timing.SimulatorRead, record.Timing.SimulatorWrite = rt.Read, rt.Write
		record.Timing.Transfer = rt.Read + rt.Write
		record.Timing.Processing = rt.Processing
		record.Timing.ProcessElapsed, record.Timing.ProcessOverhead = rt.Process, rt.Overhead
		validation = rt.Validation
	} else {
		processStart := time.Now()
		record.Counts, err = fpga.Count(words)
		record.Timing.Processing = time.Since(processStart)
		if err != nil {
			return report{}, err
		}
		record.Accepted = len(words)
	}

	finishStart := time.Now()
	for i, confidence := range [...]float64{0.95, 0.99} {
		risk, err := fpga.Risk(record.Counts, confidence)
		if err != nil {
			return report{}, err
		}
		if risk.Count != uint64(record.Accepted) {
			return report{}, fmt.Errorf("bin count sum %d differs from accepted count %d", risk.Count, record.Accepted)
		}
		record.Risk[i].RiskReport = risk
	}
	record.Timing.Finish = validation + time.Since(finishStart)
	record.Timing.Total = time.Since(start)

	auditStart := time.Now()
	if err := audit(ctx, losses, words, &record); err != nil {
		return report{}, err
	}
	record.Timing.Audit = time.Since(auditStart)
	return record, nil
}

func prepare(ctx context.Context, losses []float64) ([]int32, string, string, error) {
	words := make([]int32, len(losses))
	lossHash, wordHash := sha256.New(), sha256.New()
	var buf [8]byte
	for i, loss := range losses {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, "", "", err
			}
		}
		word, err := fpga.Quantize(loss)
		if err != nil {
			return nil, "", "", fmt.Errorf("sample %d: %w", i, err)
		}
		words[i] = word
		binary.LittleEndian.PutUint64(buf[:], math.Float64bits(loss))
		lossHash.Write(buf[:])
		binary.LittleEndian.PutUint32(buf[:], uint32(word))
		wordHash.Write(buf[:4])
	}
	return words, hex.EncodeToString(lossHash.Sum(nil)), hex.EncodeToString(wordHash.Sum(nil)), nil
}

func audit(ctx context.Context, losses []float64, words []int32, record *report) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.ExecutionPath == "rtl-sim" {
		expected, err := fpga.Count(words)
		if err != nil {
			return err
		}
		for i, count := range expected {
			if record.Counts[i] != count {
				return fmt.Errorf("RTL simulator bin %d contains %d samples; Go Count expects %d", i, record.Counts[i], count)
			}
		}
	}
	for i := range record.Risk {
		result := &record.Risk[i]
		accuracy, err := fpga.CompareAccuracy(losses, words, record.Counts, result.Confidence)
		if err != nil {
			return err
		}
		if accuracy.WordMismatches != 0 || accuracy.BinCountMismatches != 0 {
			return fmt.Errorf("audit found %d word and %d bin-count mismatches", accuracy.WordMismatches, accuracy.BinCountMismatches)
		}
		for _, metric := range [...]fpga.MetricAccuracy{accuracy.VaR, accuracy.ExpectedShortfall} {
			// Expected-shortfall midpoint averaging can round one final bit
			// differently from directly dividing the exact midpoint sum.
			if !metric.OriginalInBounds || !metric.QuantizedInBounds || math.Abs(metric.ImplementationError) > 1e-12 {
				return fmt.Errorf("tail-risk audit failed at confidence %.2f", result.Confidence)
			}
		}
		result.Accuracy = accuracy
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}
