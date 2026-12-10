// One binary job per process. Every count comes from a Verilated RTL output beat.
#include "Vhistogram.h"
#include <array>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <vector>

namespace {
using Clock = std::chrono::steady_clock;
constexpr uint32_t bins = 256, limit = 1u << 20, scale = 1u << 16;
constexpr uint32_t request = 0x31485351, response = 0x31525351, version = 1;
constexpr uint32_t badRequest = 5, internalError = 6;

uint64_t elapsed(Clock::time_point start) {
    return std::chrono::duration_cast<std::chrono::nanoseconds>(Clock::now() - start).count();
}

uint32_t load(const uint8_t *p) {
    return uint32_t(p[0]) | uint32_t(p[1]) << 8 | uint32_t(p[2]) << 16 | uint32_t(p[3]) << 24;
}

void put32(uint32_t x) {
    for (int i = 0; i < 4; ++i) std::putchar((x >> (8 * i)) & 255);
}

void put64(uint64_t x) {
    put32(uint32_t(x));
    put32(uint32_t(x >> 32));
}

void header(uint32_t status, uint32_t count, uint32_t stall) {
    for (uint32_t x : {response, version, uint32_t(QS_VARIANT), status, bins, limit, scale, count, stall})
        put32(x);
}

int fail(uint32_t status, uint32_t stall) {
    header(status, 0, stall);
    return std::fflush(stdout) || std::ferror(stdout) ? 1 : 0;
}

struct Result {
    std::array<uint32_t, bins> counts{};
    uint64_t cycles = 0, input = 0, output = 0;
};

void tick(Vhistogram &core) {
    core.clk = 1;
    core.eval();
    core.clk = 0;
    core.eval();
}

uint32_t simulate(const uint8_t *data, uint32_t n, uint32_t stall, Result &result) {
    VerilatedContext context;
    context.threads(1);
    Vhistogram core(&context);
    core.clk = core.cancel = core.start_valid = core.in_valid = core.in_last = 0;
    core.in_loss = 0;
    core.start_count = n;
    core.error_ready = core.out_ready = core.rst = 1;
    core.eval();
    tick(core);
    core.rst = 0;
    core.start_valid = 1;
    core.eval();
    if (!core.start_ready) return internalError;
    tick(core);
    core.start_valid = 0;
    result.cycles = 1;
    uint32_t sent = 0, received = 0;
    uint64_t firstInput = 0, firstOutput = 0, sum = 0;
    bool offered = false;
    while (++result.cycles <= 8ull * n + 8192) {
        const bool pause = stall && result.cycles % stall == 0;
        core.out_ready = !pause;
        // A stalled producer must retain both valid and its data until accepted.
        if (sent < n && !pause) offered = true;
        core.in_valid = offered;
        core.in_last = offered && sent + 1 == n;
        if (offered) core.in_loss = load(data + 4 * sent);
        core.eval();
        if (core.error_valid) return core.error_code ? core.error_code : internalError;
        if (core.in_ready && !firstInput) firstInput = result.cycles;
        if (offered && core.in_ready) {
            ++sent;
            offered = false;
            if (sent == n) result.input = result.cycles - firstInput + 1;
        }
        if (core.out_valid && !firstOutput) firstOutput = result.cycles;
        if (core.out_valid && core.out_ready) {
            if (sent != n || core.accepted_count != n || core.out_bin != received ||
                bool(core.out_last) != (received == bins - 1)) return internalError;
            result.counts[received++] = core.out_count;
            sum += core.out_count;
        }
        tick(core);
        if (received == bins) {
            result.output = result.cycles - firstOutput + 1;
            core.final();
            return sum == n ? 0 : internalError;
        }
    }
    return internalError;
}
} // namespace

int main() {
    const auto begin = Clock::now();
    uint8_t prefix[16];
    if (std::fread(prefix, 1, sizeof prefix, stdin) != sizeof prefix) return fail(badRequest, 0);
    const uint32_t n = load(prefix + 8), stall = load(prefix + 12);
    if (load(prefix) != request || load(prefix + 4) != version || stall == 1 || stall > 1000000)
        return fail(badRequest, stall);
    if (!n || n > limit) return fail(1, stall);
    std::vector<uint8_t> data(4 * n);
    if (std::fread(data.data(), 1, data.size(), stdin) != data.size() ||
        std::getchar() != EOF || std::ferror(stdin)) return fail(badRequest, stall);
    const auto readNS = elapsed(begin);

    Result result;
    const auto start = Clock::now();
    const uint32_t status = simulate(data.data(), n, stall, result);
    const auto computeNS = elapsed(start);
    if (status) return fail(status, stall);

    const auto write = Clock::now();
    header(0, n, stall);
    for (auto x : {result.cycles, result.input, result.output, readNS, computeNS}) put64(x);
    for (auto count : result.counts) put32(count);
    if (std::fflush(stdout)) return 1;
    put64(elapsed(write));
    return std::fflush(stdout) || std::ferror(stdout) ? 1 : 0;
}
