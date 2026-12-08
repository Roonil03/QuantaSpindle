package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"time"

	"github.com/Roonil03/QuantaSpindle/cuda"
	"github.com/Roonil03/QuantaSpindle/internal/benchmeta"
)

type buildIdentity = benchmeta.BuildIdentity

func identifyBuild(info *debug.BuildInfo, ok bool) buildIdentity {
	return benchmeta.IdentifyBuild(info, ok)
}

type runnerIdentity struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Error     string `json:"error,omitempty"`
}

func identifyRunner(runner string) runnerIdentity {
	path, err := cuda.ResolveRunner(runner)
	if err != nil {
		return runnerIdentity{Error: err.Error()}
	}
	return hashRunner(path, os.Open)
}

func hashRunner(path string, open func(string) (*os.File, error)) runnerIdentity {
	identity := runnerIdentity{Path: path}
	f, err := open(path)
	if err != nil {
		identity.Error = err.Error()
		return identity
	}
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		identity.Error = err.Error()
		return identity
	}
	identity.Available = true
	identity.SHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	return identity
}

type benchmarkDependencies struct {
	build  func() (*debug.BuildInfo, bool)
	runner func(string) runnerIdentity
	now    func() time.Time
	since  func(time.Time) time.Duration
}

func defaultBenchmarkDependencies() benchmarkDependencies {
	return benchmarkDependencies{debug.ReadBuildInfo, identifyRunner, time.Now, time.Since}
}
