// Command qsband develops, freezes, and evaluates a delta-band hedge policy.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/Roonil03/QuantaSpindle/internal/hedge"
)

type frozenArtifact struct {
	DevelopmentSHA256 string `json:"development_sha256"`
	hedge.BandFrozen
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "qsband: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output, diagnostics io.Writer) error {
	if len(args) == 0 {
		return errors.New("choose a stage: develop, freeze or evaluate (-help for usage)")
	}
	stage := args[0]
	if stage == "-h" || stage == "-help" || stage == "--help" {
		fmt.Fprintln(diagnostics, "usage: qsband develop | freeze -development FILE | evaluate -frozen FILE")
		fmt.Fprintln(diagnostics, "develop and evaluate also accept -workers N and -batch-size N")
		return nil
	}
	flags := flag.NewFlagSet("qsband "+stage, flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	var workers, batchSize int
	var input string
	switch stage {
	case "develop", "evaluate":
		flags.IntVar(&workers, "workers", 4, "CPU path workers")
		flags.IntVar(&batchSize, "batch-size", 128, "scenarios per CPU batch")
	case "freeze":
	default:
		return fmt.Errorf("unknown stage %q (choose develop, freeze or evaluate)", stage)
	}
	if stage == "freeze" {
		flags.StringVar(&input, "development", "", "JSON file produced by develop")
	} else if stage == "evaluate" {
		flags.StringVar(&input, "frozen", "", "JSON file produced by freeze")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected positional argument %q", flags.Arg(0))
	}
	encode := json.NewEncoder(output)
	encode.SetIndent("", "  ")
	switch stage {
	case "develop":
		development, err := hedge.DevelopBands(ctx, workers, batchSize)
		if err != nil {
			return err
		}
		return encode.Encode(development)
	case "freeze":
		if input == "" {
			return errors.New("freeze requires -development FILE")
		}
		development, hash, err := readArtifact[hedge.BandDevelopment](input)
		if err != nil {
			return err
		}
		frozen, err := hedge.FreezeBands(development)
		if err != nil {
			return err
		}
		return encode.Encode(frozenArtifact{DevelopmentSHA256: hash, BandFrozen: frozen})
	case "evaluate":
		if input == "" {
			return errors.New("evaluate requires -frozen FILE")
		}
		frozen, hash, err := readArtifact[frozenArtifact](input)
		if err != nil {
			return err
		}
		if digest, err := hex.DecodeString(frozen.DevelopmentSHA256); err != nil || len(digest) != sha256.Size {
			return errors.New("frozen file has an invalid development SHA-256")
		}
		results, err := hedge.EvaluateBands(ctx, frozen.BandFrozen, workers, batchSize)
		if err != nil {
			return err
		}
		return encode.Encode(struct {
			DevelopmentSHA256 string `json:"development_sha256"`
			FrozenSHA256      string `json:"frozen_sha256"`
			hedge.BandEvaluation
		}{DevelopmentSHA256: frozen.DevelopmentSHA256, FrozenSHA256: hash, BandEvaluation: results})
	}
	return fmt.Errorf("unknown stage %q", stage)
}

func readArtifact[T any](path string) (T, string, error) {
	var value T
	file, err := os.Open(path)
	if err != nil {
		return value, "", err
	}
	defer file.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return value, "", err
	}
	if len(data) > limit {
		return value, "", fmt.Errorf("%s exceeds the 1 MiB artifact limit", path)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, "", fmt.Errorf("%s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return value, "", fmt.Errorf("%s: expected one JSON document", path)
	}
	return value, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
