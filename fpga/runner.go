package fpga

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// HostProtocolVersion identifies the little-endian simulator frames.
const HostProtocolVersion = 1

// MaxStallPeriod is the largest valid RTL-simulation backpressure setting.
const MaxStallPeriod = 1_000_000

const (
	requestMagic      = 0x31485351 // QSH1
	replyMagic        = 0x31525351 // QSR1
	requestHeaderSize = 4 * 4
	replyHeaderSize   = 9 * 4
	replyMetricsSize  = 5 * 8
	replySize         = replyHeaderSize + replyMetricsSize + Bins*4 + 8
)

// SimulatedCycles are RTL clock cycles between handshakes. Total counts from
// the start handshake through the last output handshake, inclusive.
type SimulatedCycles struct {
	Total  uint64 `json:"total"`
	Input  uint64 `json:"input"`
	Output uint64 `json:"output"`
}

// SimulatorTimings are elapsed wall times. Read, Processing, and Write are
// measured by the child process. Overhead is the remaining subprocess time.
type SimulatorTimings struct {
	Preparation time.Duration
	Read        time.Duration
	Processing  time.Duration
	Write       time.Duration
	Validation  time.Duration
	Process     time.Duration
	Overhead    time.Duration
}

// SimulatorResult contains one complete job's bin counts and execution metrics.
type SimulatorResult struct {
	Variant  string
	Accepted int
	Counts   Counts
	Cycles   SimulatedCycles
	Timing   SimulatorTimings
}

// RunSimulator submits one bounded job to the specified RTL simulator
// executable. It launches a fresh process with no arguments. Stall period zero
// permits uninterrupted traffic. A period of K withholds new input offers and
// output ready on every Kth simulated job cycle. Offered input is held until
// accepted. Context cancellation kills the simulator process and discards the
// reply. A caller can use Count to verify every bin against the Go reference.
func RunSimulator(ctx context.Context, executable string, words []int32, stallPeriod uint32) (SimulatorResult, error) {
	start := time.Now()
	if ctx == nil {
		return SimulatorResult{}, fmt.Errorf("RTL simulator requires a context")
	}
	if err := ctx.Err(); err != nil {
		return SimulatorResult{}, err
	}
	if executable == "" {
		return SimulatorResult{}, fmt.Errorf("RTL simulator executable is required")
	}
	if len(words) < 1 || len(words) > MaxSamples {
		return SimulatorResult{}, fmt.Errorf("RTL simulator sample count %d is outside [1,%d]", len(words), MaxSamples)
	}
	if stallPeriod == 1 || stallPeriod > MaxStallPeriod {
		return SimulatorResult{}, fmt.Errorf("RTL simulator stall period must be 0 or in [2,%d]", MaxStallPeriod)
	}

	request := make([]byte, requestHeaderSize+len(words)*4)
	binary.LittleEndian.PutUint32(request, requestMagic)
	binary.LittleEndian.PutUint32(request[4:], HostProtocolVersion)
	binary.LittleEndian.PutUint32(request[8:], uint32(len(words)))
	binary.LittleEndian.PutUint32(request[12:], stallPeriod)
	for i, word := range words {
		if word < int32(MinLoss*Scale) || word > int32(MaxLoss*Scale) {
			return SimulatorResult{}, fmt.Errorf("RTL simulator sample %d is outside the Q16.16 loss range: %d", i, word)
		}
		binary.LittleEndian.PutUint32(request[requestHeaderSize+4*i:], uint32(word))
	}
	preparation := time.Since(start)
	if err := ctx.Err(); err != nil {
		return SimulatorResult{}, err
	}

	cmd := exec.CommandContext(ctx, executable)
	cmd.Stdin = bytes.NewReader(request)
	stdout, stderr := boundedOutput{limit: replySize}, boundedOutput{limit: 4096}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Bound pipe cleanup when a runner exits with inherited descriptors open.
	cmd.WaitDelay = time.Second
	processStart := time.Now()
	err := cmd.Run()
	elapsed := time.Since(processStart)
	if contextErr := ctx.Err(); contextErr != nil {
		return SimulatorResult{}, fmt.Errorf("RTL simulator interrupted: %w", contextErr)
	}
	if err != nil {
		diagnostic := strings.TrimSpace(stderr.buf.String())
		if stderr.exceeded {
			diagnostic += " [truncated]"
		}
		if diagnostic != "" {
			return SimulatorResult{}, fmt.Errorf("RTL simulator process: %w: %q", err, diagnostic)
		}
		return SimulatorResult{}, fmt.Errorf("RTL simulator process: %w", err)
	}
	if stdout.exceeded {
		return SimulatorResult{}, fmt.Errorf("RTL simulator reply exceeds %d bytes", replySize)
	}

	validationStart := time.Now()
	result, err := parseSimulatorReply(stdout.buf.Bytes(), len(words), stallPeriod, elapsed)
	if err != nil {
		return SimulatorResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SimulatorResult{}, fmt.Errorf("RTL simulator interrupted: %w", err)
	}
	result.Timing.Preparation = preparation
	result.Timing.Validation = time.Since(validationStart)
	return result, nil
}

// Keep the entire successful reply but bound allocations for a faulty runner.
type boundedOutput struct {
	limit    int
	buf      bytes.Buffer
	exceeded bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	count := min(len(p), b.limit-b.buf.Len())
	b.exceeded = b.exceeded || count < len(p)
	_, _ = b.buf.Write(p[:count])
	return len(p), nil
}

func parseSimulatorReply(frame []byte, samples int, stallPeriod uint32, elapsed time.Duration) (SimulatorResult, error) {
	if len(frame) < replyHeaderSize {
		return SimulatorResult{}, fmt.Errorf("RTL simulator reply header truncated: %d bytes", len(frame))
	}
	word := func(index int) uint32 { return binary.LittleEndian.Uint32(frame[4*index:]) }
	if word(0) != replyMagic || word(1) != HostProtocolVersion {
		return SimulatorResult{}, fmt.Errorf("RTL simulator reply magic or version incompatible: 0x%08x, v%d", word(0), word(1))
	}
	var variant string
	switch word(2) {
	case 1:
		variant = "baseline"
	case 2:
		variant = "pipeline"
	default:
		return SimulatorResult{}, fmt.Errorf("RTL simulator reply has unknown variant %d", word(2))
	}
	if word(4) != Bins || word(5) != MaxSamples || word(6) != Scale || word(8) != stallPeriod {
		return SimulatorResult{}, fmt.Errorf("RTL simulator capabilities or stall settings differ: bins=%d max_samples=%d scale=%d stall=%d",
			word(4), word(5), word(6), word(8))
	}
	if status := word(3); status != 0 {
		if len(frame) != replyHeaderSize || word(7) != 0 {
			return SimulatorResult{}, fmt.Errorf("RTL simulator error reply has unexpected payload or accepted count")
		}
		return SimulatorResult{}, simulatorStatusError(status)
	}
	if len(frame) != replySize {
		return SimulatorResult{}, fmt.Errorf("RTL simulator success reply has %d bytes, expected %d", len(frame), replySize)
	}
	if word(7) != uint32(samples) {
		return SimulatorResult{}, fmt.Errorf("RTL simulator accepted %d losses, expected %d", word(7), samples)
	}

	metric := func(index int) uint64 { return binary.LittleEndian.Uint64(frame[replyHeaderSize+8*index:]) }
	cycles := SimulatedCycles{Total: metric(0), Input: metric(1), Output: metric(2)}
	if cycles.Total > uint64(8*samples+8192) || cycles.Input < uint64(samples) ||
		cycles.Output < Bins || cycles.Input > cycles.Total || cycles.Output > cycles.Total-cycles.Input {
		return SimulatorResult{}, fmt.Errorf("RTL simulator reply has inconsistent cycle counts: %+v", cycles)
	}
	readNS := metric(3)
	processNS := metric(4)
	writeNS := binary.LittleEndian.Uint64(frame[replySize-8:])
	elapsedNS := uint64(elapsed)
	if readNS > elapsedNS || processNS > elapsedNS-readNS || writeNS > elapsedNS-readNS-processNS {
		return SimulatorResult{}, fmt.Errorf("RTL simulator phase timings exceed subprocess elapsed time")
	}

	var counts Counts
	firstCount := replyHeaderSize + replyMetricsSize
	var sum uint64
	for i := range counts {
		counts[i] = binary.LittleEndian.Uint32(frame[firstCount+4*i:])
		sum += uint64(counts[i])
	}
	if sum != uint64(samples) {
		return SimulatorResult{}, fmt.Errorf("RTL simulator returned %d counts, expected %d", sum, samples)
	}
	return SimulatorResult{
		Variant:  variant,
		Accepted: samples,
		Counts:   counts,
		Cycles:   cycles,
		Timing: SimulatorTimings{
			Read:       time.Duration(readNS),
			Processing: time.Duration(processNS),
			Write:      time.Duration(writeNS),
			Process:    elapsed,
			Overhead:   time.Duration(elapsedNS - readNS - processNS - writeNS),
		},
	}, nil
}

func simulatorStatusError(status uint32) error {
	var reason string
	switch status {
	case 1:
		reason = "invalid sample count"
	case 2:
		reason = "out-of-range loss"
	case 3:
		reason = "RTL input last marker disagrees with the announced count"
	case 4:
		reason = "cancelled job"
	case 5:
		reason = "invalid wire-level request framing, version, or stall period"
	case 6:
		reason = "internal simulator failure"
	default:
		reason = "unknown status"
	}
	return fmt.Errorf("RTL simulator rejected job (status %d): %s", status, reason)
}
