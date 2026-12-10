# Credits

QuantaSpindle is independently written. These entries identify material references and tools, not endorsements. Research was recorded on 2026-11-15. No external Go module dependencies, market datasets, or FPGA bitstreams are bundled.

## Dependencies and libraries

- Go standard library, https://pkg.go.dev/std, Go 1.27.1. Provides concurrency, math, JSON, process control, and testing. GBM CPU random generation uses the project's SplitMix64-v1/Box-Muller implementation in rng.go with standard-library math functions. The Heston study uses `math/rand/v2` PCG and normal sampling. Go is BSD-3-Clause licensed. Used as a toolchain/runtime dependency; its source was not copied into this repository.
- NVIDIA cuRAND, https://docs.nvidia.com/cuda/archive/13.2.0/curand/device-api-overview.html, CUDA 13.2. Provides GPU random streams in the optional native runner. NVIDIA's toolkit license applies. Vendor source and libraries are not bundled. Runner calls use the documented API.
- QuantLib 1.40, https://www.quantlib.org/. Its modified BSD-licensed analytic Heston engine provides the fixed-call reference price through its optional PyPI wheel. The wheel and library source are neither bundled nor required to build or run the Go study. [Wheel release and checksums](https://pypi.org/project/QuantLib/1.40/#files)

## Toolchains

- Go, https://go.dev/, 1.27.1 for recorded local checks and the pinned CPU container. Standard supported compiler and runtime, without modifications.
- NVIDIA CUDA Toolkit, https://developer.nvidia.com/cuda-toolkit, installed nvcc 13.2.51. Optional device compilation and runtime. Governed by NVIDIA's proprietary toolkit terms at https://docs.nvidia.com/cuda/eula/index.html. No vendor binaries are redistributed.
- NVIDIA CUDA 12.4.131 and GCC 11.4.0, https://docs.nvidia.com/cuda/archive/12.4.1/ and https://gcc.gnu.org/. Used for the GPU-enabled Ubuntu 22.04.4 container checks and measurements. The toolkit came from an already installed local image identified in docs/validation.md; unrelated application code and data were not used. NVIDIA toolkit terms and GCC's GPL/runtime exceptions apply. Neither compiler nor runtime is bundled with this Go module.
- Microsoft Visual C++, https://learn.microsoft.com/en-us/cpp/build/building-on-the-command-line, installed Visual Studio 2022 tools for Windows CUDA host compilation. Microsoft license applies; not bundled.
- Docker Engine, https://docs.docker.com/engine/, local 29.9.3. Runs pinned Go CPU checks. Engine components and Docker Desktop have distinct licenses; no Docker software or base image is included in the repository.
- GitHub Actions checkout and setup-go, https://github.com/actions/checkout and https://github.com/actions/setup-go, v4 and v5. CI workflow actions under MIT licenses. Referenced by workflow, not vendored.
- The optional FPGA workflow uses [Verilator](https://verilator.org/) for simulation, [Icarus Verilog](https://steveicarus.github.io/iverilog/) for independent RTL checks, [Yosys](https://yosyshq.net/yosys/) for synthesis and SAT verification, and [nextpnr](https://github.com/YosysHQ/nextpnr) with [Project Trellis](https://github.com/YosysHQ/prjtrellis) for ECP5 routing. These are external build tools. Generated models and device databases stay outside the source distribution. [Versions and measurements](docs/fpga-results.md)

## Papers, standards, and technical documentation

- Fischer Black and Myron Scholes, “The Pricing of Options and Corporate Liabilities” (1973). The hedging experiment uses the European call formula as an independent price reference and its stock delta as the trading rule. [Paper](https://doi.org/10.1086/260062)
- Steven L. Heston, “A Closed-Form Solution for Options with Stochastic Volatility with Applications to Bond and Currency Options” (1993). Defines the stochastic-volatility model and analytic European call valuation. [Paper](https://doi.org/10.1093/rfs/6.2.327)
- Roger Lord, Remmert Koekkoek and Dick van Dijk, “A Comparison of Biased Simulation Schemes for Stochastic Volatility Models” (2010). Defines the variance full-truncation scheme used in the study. [Paper](https://doi.org/10.1080/14697680802392496)
- Hansjörg Albrecher, Philipp Mayer, Wim Schoutens and Jurgen Tistaert, “The Little Heston Trap” (2007). Provides the stable characteristic function used in the independent reference calculation. [Paper](https://www.ma.imperial.ac.uk/~ajacquie/IC_Num_Methods/IC_Num_Methods_Docs/Literature/HestonTrap.pdf)
- Alan L. Lewis, “A Simple Option Formula for General Jump-Diffusion and Other Exponential Lévy Processes” (2001). Provides the Fourier inversion used in the independent reference calculation. A separate Lewis benchmark price from the QuantLib 1.40 test suite cross-checks the two analytic calculations. [Paper](https://www.maths.univ-evry.fr/pages_perso/crepey/Finance/ExpLevy.pdf), [Reference case](https://github.com/lballabio/QuantLib/blob/v1.40/test-suite/hestonmodel.cpp)
- Columbia Monte Carlo notes, https://www.columbia.edu/~mh2078/MonteCarlo/MCS_Generate_RVars.pdf. Consulted for normal sampling and GBM moment checks. No text, code, or figures reused.
- Go rand/v2 design discussion, https://go.dev/blog/randv2. Consulted for local seeded random generators. No code copied.
- Gonum matrix documentation, https://pkg.go.dev/gonum.org/v1/gonum/mat. Consulted to compare numerical infrastructure and Cholesky factorization. Gonum is BSD-3-Clause licensed. No dependency or source copied.
- markovchain authors' vignette, https://cran.r-project.org/web/packages/markovchain/vignettes/an_introduction_to_markovchain_package.pdf. Consulted for finite-state transition conventions. No code or documentation copied.
- Almgren and Chriss, Optimal Execution of Portfolio Transactions, https://static1.squarespace.com/static/5df018ec4c9d61288094246c/t/5e39db229a16b072d97fce9b/1580849954431/Optimal%2BExecution%2Bof%2BPortfolio%2BTransaction%2B_%2BAlmgren%26Chriss%2B1999.pdf. Consulted for separation of execution impact from path dynamics. The project's simple impact estimate is not the paper's complete model. No code, data, figures, or text copied.
- Basel market-risk framework, https://www.bis.org/committees/bcbs/basel-framework/standard/mar. Consulted to distinguish empirical risk summaries from regulatory calculations. No material copied.
- Go module publication guide, https://go.dev/doc/modules/publishing. Informs the release checklist. No text copied.

## Data and benchmarks

All test inputs are synthetic. There is no bundled market data, calibration data, or third-party benchmark dataset. Benchmark source generates its own fixed-seed workload. Local generated results stay in ignored directories; measured summaries identify their environment and limits.

## Conceptual project references

- stock-simulations, https://github.com/e-wrobel/stock-simulations and https://pkg.go.dev/github.com/e-wrobel/stock-simulations. Conceptual reference through accessible indexed documentation only. Repository access returned 404. Indexed GPL-3.0 metadata was observed. No source code, tests, data, assets, configuration, documentation, or structure were copied or modified. Its copyright notices were not inherited.
- QuantLib, https://www.quantlib.org/. Official project description used for scope comparison. See also the analytic price reference above.
- MSwM, https://cran.r-project.org/package=MSwM. Scope comparison for regime estimation, which QuantaSpindle does not provide. No dependency or material reused.

See docs/competitive-landscape.md for naming-search sources and limits. No trademark clearance is claimed.
