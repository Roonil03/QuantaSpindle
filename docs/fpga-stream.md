# FPGA histogram stream

The synthesizable `histogram` module takes one frame of signed Q16.16 portfolio losses and emits 256 unsigned histogram counts. It operates on one rising-edge clock and accepts one job at a time. Every ready/valid transfer occurs on a rising edge when both signals are high. The sender holds the payload and `valid` while waiting for `ready`. Signal values outside valid transfers carry no new payload.

## Frame timing

1. Transfer `start_count` with `start_valid` and `start_ready`. The 21-bit count must be in `1..1,048,576`. The core clears one counter per cycle for 256 cycles before raising `in_ready`.
2. Transfer each `in_loss` with `in_valid` and `in_ready`. The sender must assert `in_last` on exactly the declared final transfer. `accepted_count` starts at zero on each start transfer and advances with each in-range, correctly framed sample, including a sample with a write pending.
3. Transfer each `out_bin`, `out_count`, and `out_last` with `out_valid` and `out_ready`. Bins are emitted in ascending order from 0 to 255, including zero counts. Counts are 21 bits wide. The core keeps the output beat stable under backpressure. The `out_last` transfer completes the job, after which `start_ready` can rise for the next job.

The core starts output only after receiving the complete, valid input frame and committing all its samples. The receiver holds a provisional result until the `out_last` handshake. A source that pauses is allowed to resume at any time. The host cancels a frame when its own deadline expires, including when a sender stops before completing the frame.

The default `OPTIMIZED=0` uses one cycle to read the addressed counter and a second to write the increment, accepting one sample every two cycles. With `OPTIMIZED=1`, the read and write overlap, so the core can accept a sample every cycle. Consecutive samples in the same bin use the increment from the pending write and skip the colliding memory read. Both implementations emit result beats at the same cadence of one beat every two cycles when `out_ready` stays high.

## Loss mapping

`in_loss` is the signed 32-bit integer representing a scaled loss. A code of 65,536 represents one unit. The legal codes are −8,388,608 through +8,388,608 inclusive, representing −128 through +128 units. Bin `b` covers `[b − 128, b − 127)` for bins 0 through 254. Bin 255 covers `[127, 128]`. An interior edge belongs to the bin on its right. For example, code −1 maps to bin 127 and code 0 maps to bin 128. All samples can fall into one bin without overflow at the maximum frame size.

## Aborted frames

`error_valid` and `error_ready` acknowledge an error. `error_code` stays stable until the error transfer and has these meanings when `error_valid` is high.

- `1` for a declared count outside `1..1,048,576`.
- `2` for a transferred loss outside the legal code range.
- `3` for an early `in_last` or a missing `in_last` on the declared final sample. If that same beat also has an out-of-range loss, the range error takes precedence.
- `4` for cancellation of an active job.

A failing input beat leaves `accepted_count` at the number of prior valid samples. Assert `cancel` across a rising edge to abort an active job. Cancellation suppresses start, input, and result transfers on that edge, including a final beat that would otherwise complete the job. The receiver discards provisional output on cancellation or error. Cancellation while an error is pending leaves the error unchanged. A new job may start after the error transfer and uses freshly cleared counters.

`rst` is active high and synchronous. It suppresses all transfers while high. On a rising edge it abandons the current job, clears progress and error status, and returns the core to idle. The source and receiver discard their partial frame state on that edge. The following valid job clears every counter before processing input.
