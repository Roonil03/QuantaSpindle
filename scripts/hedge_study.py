#!/usr/bin/env python3
"""Run and reconcile the fixed qshedge study with Python 3.11 or newer."""

import argparse
from collections import Counter, defaultdict
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import re
import statistics
import subprocess
import sys
import tempfile
import time
from typing import NamedTuple


WORKERS = 4
BATCH_SIZE = 128
PATH_COUNTS = (4096, 16384, 65536, 262144)
REBALANCES = (5, 21, 63)
COSTS = (0, 1, 5)
STAGES = ("gbm-matrix", "gbm-coverage", "heston-sensitivity", "heston-matrix", "heston-coverage")
SENSITIVITY = ((126, 8101, 0.08), (252, 8102, 0.03), (504, 8103, 0.01))
CONTRACT = {
    "spot": 100, "strike": 100, "rate": 0.03, "volatility": 0.20,
    "maturity": 1, "dividend_yield": 0, "multiplier": 1,
}
BACKENDS = {"gbm": "cpu-splitmix64-v1-boxmuller", "heston": "cpu-heston-full-truncation-v1-pcg"}
HESTON_PARAMETERS = {"initial_variance": 0.04, "kappa": 2, "theta": 0.04, "vol_of_variance": 0.3, "rho": -0.7}
RUNTIME_ENV = ("GOMAXPROCS", "GOGC", "GOMEMLIMIT", "GODEBUG")
TARGET_SETTINGS = ("GOOS", "GOARCH", "GOAMD64", "GO386", "GOARM", "GOARM64", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM")
PUBLIC_BUILD_SETTINGS = (*TARGET_SETTINGS, "-buildmode", "-compiler", "-trimpath", "-race", "-msan", "-asan",
                         "-pgo", "CGO_ENABLED", "GOEXPERIMENT", "DefaultGODEBUG", "vcs", "vcs.time", "vcs.revision", "vcs.modified")
HEDGE_METRICS = (
    "mean_hedge_error", "rmse", "mean_turnover", "mean_transaction_cost",
    "mean_terminal_transaction_cost", "loss_var_99", "loss_es_99",
)
TIMINGS = ("path_generation_ns", "payoff_aggregation_ns", "pricing_ns", "hedge_aggregation_ns", "total_ns")
PROCESS_METRICS = ("wall_elapsed_ns", "peak_rss_bytes", "go_allocated_bytes", "go_allocations", *TIMINGS)


class Case(NamedTuple):
    stage: str
    model: str
    paths: int
    steps: int
    seed: int
    trial: int

    def flags(self):
        return [
            "-model", self.model, "-paths", str(self.paths), "-steps", str(self.steps),
            "-seed", str(self.seed), "-workers", str(WORKERS), "-batch-size", str(BATCH_SIZE),
        ]


def protocol():
    for stage in STAGES:
        model, study = stage.split("-", 1)
        if study == "matrix":
            for paths in PATH_COUNTS:
                for trial in range(1, 4):
                    yield Case(stage, model, paths, 252, 42, trial)
        elif study == "coverage":
            for seed in range(1, 31):
                yield Case(stage, model, 16384, 252, seed, 1)
        else:
            for steps, seed, _ in SENSITIVITY:
                yield Case(stage, model, 262144, steps, seed, 1)


CASES = tuple(protocol())
CASE_SET = set(CASES)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def close(actual, expected, name):
    require(math.isclose(actual, expected, abs_tol=1e-10, rel_tol=1e-10),
            f"{name} is {actual}, expected {expected}")


def json_loads(line):
    def reject_constant(value):
        raise ValueError(f"nonfinite JSON constant {value}")

    def unique_object(pairs):
        obj = dict(pairs)
        require(len(obj) == len(pairs), "duplicate JSON object member")
        return obj

    def finite_float(value):
        number = float(value)
        require(math.isfinite(number), f"nonfinite JSON number {value}")
        return number

    return json.loads(line, parse_constant=reject_constant, parse_float=finite_float, object_pairs_hook=unique_object)


def distribution(raw, count, name):
    require(raw["count"] == count, f"{name} must contain {count} paths")
    values = [raw[key] for key in ("min", "p01", "p05", "median", "p95", "p99", "max")]
    require(all(map(math.isfinite, (*values, raw["mean"], raw["std_dev"]))), f"nonfinite {name} distribution")
    require(values == sorted(values) and raw["std_dev"] >= 0, f"invalid {name} distribution")


def validate_trial(case, trial):
    require(trial["schema_version"] == 1 and trial["operation"] == "trial", "expected qshedge schema 1 trial")
    require(trial["model"] == case.model and trial["backend"] == BACKENDS[case.model], "unexpected model or backend")
    require(trial["gomaxprocs"] == WORKERS, f"GOMAXPROCS must equal {WORKERS}")
    expected_config = dict(scenarios=case.paths, steps=case.steps, seed=case.seed,
                           workers=WORKERS, batch_size=BATCH_SIZE, costs_bps=list(COSTS))
    require(trial["config"] == expected_config, f"unexpected trial config {trial['config']}")
    require(trial["contract"] == CONTRACT, "unexpected fixed call contract")
    reference = trial["price_reference"]
    if case.model == "heston":
        require(trial["model_parameters"] == HESTON_PARAMETERS, "unexpected Heston parameters")
        require(reference["method"] == "quantlib-analytic-heston" and reference["version"] == "1.40"
                and reference["integration"] == "gatheral-gauss-laguerre-144", "unexpected Heston reference method")
        close(trial["premium"], 9.242521073959066, "Heston reference premium")
    else:
        require(reference["method"] == "black-scholes", "unexpected GBM reference method")
        close(trial["premium"], 9.413403383853016, "GBM reference premium")
    price = trial["monte_carlo_price"]
    distribution(price, case.paths, "Monte Carlo price")
    close(trial["price_error"], price["mean"] - trial["premium"], "price error")
    close(trial["price_std_error"], price["std_dev"] / math.sqrt(case.paths), "price standard error")
    require(trial["price_std_error"] > 0, "expected a positive pricing standard error")

    schedules = trial["schedules"]
    require([schedule["rebalances"] for schedule in schedules] == list(REBALANCES), "unexpected schedules")
    for schedule in schedules:
        rebalances = schedule["rebalances"]
        denominator = rebalances + 1
        indices = [(j * case.steps + denominator // 2) // denominator for j in range(1, denominator)]
        require(schedule["steps"] == indices, f"wrong grid indices for {rebalances} rebalances")
        require(len(schedule["times"]) == rebalances, f"wrong times length for {rebalances} rebalances")
        for actual, index in zip(schedule["times"], indices):
            close(actual, index / case.steps, "rebalance time")

    tail_count = (case.paths + 99) // 100
    rows = trial["results"]
    expected_rows = [(rebalances, cost) for rebalances in REBALANCES for cost in COSTS]
    require([(row["rebalances"], row["cost_bps"]) for row in rows] == expected_rows,
            "expected exactly one row for each rebalance and cost combination")
    gross_by_schedule = {}
    for row in rows:
        for name in ("hedge_error", "loss"):
            distribution(row[name], case.paths, name)
        for metric in HEDGE_METRICS:
            require(math.isfinite(row[metric]), f"nonfinite {metric}")
        require(row["tail_count"] == tail_count, f"tail_count must equal {tail_count}")
        close(row["loss_var_99"], row["loss"]["p99"], "99% loss VaR")
        require(row["loss_es_99"] >= row["loss_var_99"] - 1e-10, "99% loss ES is below VaR")
        close(row["mean_hedge_error"], row["hedge_error"]["mean"], "mean hedge error")
        close(row["mean_hedge_error"], -row["loss"]["mean"], "mean signed loss")
        expected_rmse = math.hypot(row["mean_hedge_error"],
                                   row["hedge_error"]["std_dev"] * math.sqrt((case.paths - 1) / case.paths))
        close(row["rmse"], expected_rmse, "hedge RMSE")
        close(row["mean_transaction_cost"], row["mean_turnover"] * row["cost_bps"] / 10000, "mean fee")
        schedule = row["rebalances"]
        if row["cost_bps"] == 0:
            gross_by_schedule[schedule] = row
        gross = gross_by_schedule[schedule]
        close(row["mean_turnover"], gross["mean_turnover"], "turnover across fees")
        close(gross["mean_hedge_error"] - row["mean_hedge_error"],
              row["mean_terminal_transaction_cost"], "gross minus net mean hedge error")

    timings = trial["timings"]
    for name in TIMINGS:
        require(isinstance(timings[name], int) and timings[name] >= 0, f"invalid {name}")
    require(timings["pricing_ns"] == timings["path_generation_ns"] + timings["payoff_aggregation_ns"],
            "pricing time must equal path generation plus payoff aggregation")
    for name in ("go_allocated_bytes", "go_allocations"):
        require(isinstance(trial[name], int) and trial[name] > 0, f"invalid {name}")


def file_digest(path):
    with path.open("rb") as binary:
        return hashlib.file_digest(binary, "sha256").hexdigest()


def command_output(*args):
    return subprocess.run(args, capture_output=True, check=True, encoding="utf-8").stdout.strip()


def build_settings(text):
    settings = {}
    for line in text.splitlines():
        parts = line.split(maxsplit=1)
        if len(parts) == 2 and parts[0] == "build":
            key, value = parts[1].split("=", 1)
            settings[key] = value
    return settings


def vcs_revision(value):
    return re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", value)


def binary_identity(executable):
    version_metadata = command_output("go", "version", "-m", str(executable)).splitlines()
    settings = build_settings("\n".join(version_metadata))
    require(settings.get("vcs.modified") == "false", "build qshedge from clean committed source with -buildvcs=true")
    require(vcs_revision(settings.get("vcs.revision", "")), "missing embedded source revision")
    version = version_metadata[0].rsplit(maxsplit=1)[-1]
    public_metadata = [f"{executable.name}: {version}"]
    for line in version_metadata[1:]:
        if line.split(maxsplit=1)[0] in ("path", "mod"):
            public_metadata.append(line.rstrip())
    omitted = []
    for key, value in settings.items():
        public = key in PUBLIC_BUILD_SETTINGS and re.fullmatch(r"[A-Za-z0-9.,=:_+\-]+", value)
        if public and (key != "-pgo" or value in ("auto", "off")):
            public_metadata.append(f"\tbuild\t{key}={value}")
        else:
            omitted.append(key)
    return {
        "name": executable.name,
        "sha256": file_digest(executable),
        "source_revision": settings["vcs.revision"],
        "go_version_m": "\n".join(public_metadata),
        "omitted_build_settings": omitted,
        "inspection_go_version": command_output("go", "version"),
    }


def cpu_model():
    if sys.platform == "win32":
        import winreg

        key = r"HARDWARE\DESCRIPTION\System\CentralProcessor\0"
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, key) as cpu:
            return winreg.QueryValueEx(cpu, "ProcessorNameString")[0].strip()
    if sys.platform.startswith("linux"):
        cpuinfo = Path("/proc/cpuinfo").read_text(encoding="utf-8", errors="replace")
        for label in ("model name", "Hardware", "Processor"):
            match = re.search(rf"^{label}\s*:\s*(.+)$", cpuinfo, flags=re.MULTILINE)
            if match:
                return match[1].strip()
    if sys.platform == "darwin":
        return command_output("sysctl", "-n", "machdep.cpu.brand_string")
    return platform.processor().strip() or platform.machine()


def host_identity():
    try:
        processor = cpu_model()
    except (OSError, subprocess.CalledProcessError):
        processor = None
    identity = {
        "cpu_model": processor, "architecture": platform.machine(),
        "logical_cpu_count": os.cpu_count(), "os": platform.system(), "os_release": platform.release(),
        "os_version": platform.version(),
    }
    if hasattr(os, "sched_getaffinity"):
        identity["affinity"] = sorted(os.sched_getaffinity(0))
    return identity


def windows_peak_rss(process):
    import ctypes
    from ctypes import wintypes

    class ProcessMemoryCounters(ctypes.Structure):
        _fields_ = [
            ("cb", wintypes.DWORD), ("PageFaultCount", wintypes.DWORD),
            ("PeakWorkingSetSize", ctypes.c_size_t), ("WorkingSetSize", ctypes.c_size_t),
            ("QuotaPeakPagedPoolUsage", ctypes.c_size_t), ("QuotaPagedPoolUsage", ctypes.c_size_t),
            ("QuotaPeakNonPagedPoolUsage", ctypes.c_size_t), ("QuotaNonPagedPoolUsage", ctypes.c_size_t),
            ("PagefileUsage", ctypes.c_size_t), ("PeakPagefileUsage", ctypes.c_size_t),
        ]

    counters = ProcessMemoryCounters()
    counters.cb = ctypes.sizeof(counters)
    read_memory = ctypes.WinDLL("psapi", use_last_error=True).GetProcessMemoryInfo
    read_memory.argtypes = (wintypes.HANDLE, ctypes.POINTER(ProcessMemoryCounters), wintypes.DWORD)
    read_memory.restype = wintypes.BOOL
    if not read_memory(wintypes.HANDLE(int(process._handle)), ctypes.byref(counters), counters.cb):
        raise ctypes.WinError(ctypes.get_last_error())
    return counters.PeakWorkingSetSize


def measure(command, environment):
    # Files let wait4 collect the exact child's rusage without blocking on full pipes.
    with tempfile.TemporaryFile() as stdout, tempfile.TemporaryFile() as stderr:
        start = time.perf_counter_ns()
        with subprocess.Popen(command, stdin=subprocess.DEVNULL, stdout=stdout,
                              stderr=stderr, env=environment) as process:
            if sys.platform in ("linux", "darwin") and hasattr(os, "wait4"):
                _, status, usage = os.wait4(process.pid, 0)
                elapsed = time.perf_counter_ns() - start
                process.returncode = os.waitstatus_to_exitcode(status)
                rss = usage.ru_maxrss * (1024 if sys.platform == "linux" else 1)
                rss_method = f"wait4.ru_maxrss ({sys.platform})"
                rss_error = None
            else:
                process.wait()
                elapsed = time.perf_counter_ns() - start
                if sys.platform == "win32":
                    rss_method = "GetProcessMemoryInfo.PeakWorkingSetSize"
                    try:
                        rss, rss_error = windows_peak_rss(process), None
                    except (OSError, AttributeError) as error:
                        rss, rss_error = None, str(error)
                else:
                    rss, rss_method = None, None
                    rss_error = f"whole-lifetime peak RSS is unsupported on {sys.platform}"
        stderr.seek(0)
        diagnostic = stderr.read().decode("utf-8", errors="replace").strip()
        require(process.returncode == 0, f"qshedge exited with code {process.returncode}: {diagnostic}")
        if diagnostic:
            print(diagnostic, file=sys.stderr)
        stdout.seek(0)
        trial_json = stdout.read().decode("utf-8").strip()
        require("\n" not in trial_json and "\r" not in trial_json, "qshedge must write one JSONL trial")
        if rss == 0:
            rss, rss_error = None, "peak RSS counter returned zero"
        return trial_json, elapsed, rss, rss_method, rss_error


def validate_record(record):
    require(record["record_version"] == 1, "unsupported study record version")
    case = Case(**record["case"])
    require(case in CASE_SET, f"unexpected protocol case {case}")
    exe = record["executable"]
    require(re.fullmatch(r"[0-9a-f]{64}", exe["sha256"]), "invalid executable SHA-256")
    require(vcs_revision(exe["source_revision"]), "invalid source revision")
    settings = build_settings(exe["go_version_m"])
    require(settings.get("vcs.modified") == "false" and settings.get("vcs.revision") == exe["source_revision"],
            "embedded Go build metadata must identify the clean source revision")
    require(bool(exe["inspection_go_version"]), "missing inspection toolchain")
    require(exe["name"] and not re.search(r"[/\\]", exe["name"]), "expected the executable basename")
    require(record["command"] == [exe["name"], *case.flags()], "wrong executable command for the case")
    require(record["host"]["os"] and record["host"]["architecture"], "missing execution host metadata")
    require(record["python"]["version"] and record["python"]["implementation"], "missing runner Python identity")
    env = record["runtime_environment"]
    expected_env = dict.fromkeys(RUNTIME_ENV)
    expected_env["GOMAXPROCS"] = str(WORKERS)
    require(env == expected_env, "wrong runtime environment")
    trial = record["trial"]
    validate_trial(case, trial)
    require(trial["build"]["available"] is True and trial["build"]["vcs_modified"] is False,
            "trial must come from an executable with clean Go build provenance")
    require(trial["build"]["vcs_revision"] == exe["source_revision"], "trial source differs from executable metadata")
    require(trial["os"] == settings.get("GOOS") and trial["arch"] == settings.get("GOARCH"), "trial platform differs from executable metadata")
    require(exe["go_version_m"].splitlines()[0].rsplit(maxsplit=1)[-1] == trial["go"],
            "reported Go runtime differs from executable metadata")
    require(record["wall_elapsed_ns"] > 0, "invalid subprocess wall time")
    if record["peak_rss_bytes"] is None:
        require(bool(record["peak_rss_error"]), "unavailable peak RSS requires a reason")
    else:
        require(record["peak_rss_bytes"] > 0 and record["peak_rss_method"] and record["peak_rss_error"] is None,
                "invalid whole-process peak RSS")
    return case


def build_signature(executable, runtime_environment):
    settings = build_settings(executable["go_version_m"])
    return (
        executable["source_revision"], executable["go_version_m"].splitlines()[0].rsplit(maxsplit=1)[-1],
        {key: value for key, value in settings.items() if key not in TARGET_SETTINGS},
        sorted(executable["omitted_build_settings"]), runtime_environment,
    )


def compatible(records):
    signature = None
    digests = {}
    references = {}
    for case, record in records.items():
        trial = record["trial"]
        executable = record["executable"]
        current = (build_signature(executable, record["runtime_environment"]), trial["schema_version"],
                   trial["build"]["module_path"], trial["build"]["module_version"])
        if signature is None:
            signature = current
        require(current == signature, "mixed source, toolchain, build options, schema, or runtime environment")
        key = json.dumps((record["host"], trial["os"], trial["arch"]), sort_keys=True)
        digest = digests.setdefault(key, executable["sha256"])
        require(digest == executable["sha256"], "mixed executable hashes on the same host and platform")
        reference = references.setdefault(case.model, trial["price_reference"])
        require(trial["price_reference"] == reference, f"mixed {case.model} price references")


def load_records(paths):
    records = {}
    for path in paths:
        with path.open(encoding="utf-8") as raw:
            for i, line in enumerate(raw, 1):
                try:
                    require(line.endswith("\n"), "partial JSONL line at end of file")
                    record = json_loads(line)
                    case = validate_record(record)
                    require(case not in records, f"duplicate case {case}")
                    records[case] = record
                except (ValueError, KeyError, TypeError, IndexError) as error:
                    raise ValueError(f"{path}:{i}: {error}") from error
    compatible(records)
    return records


def require_stages(records, stages):
    missing = Counter(case.stage for case in CASES if case.stage in stages and case not in records)
    require(not missing, "incomplete protocol: " + ", ".join(f"{stage} missing {count}" for stage, count in missing.items()))


def pricing(trial):
    return {
        "reference": trial["premium"], "estimate": trial["monte_carlo_price"]["mean"],
        "error": trial["price_error"], "standard_error": trial["price_std_error"],
        "error_in_standard_errors": trial["price_error"] / trial["price_std_error"],
    }


def sensitivity(records):
    require_stages(records, ("heston-sensitivity",))
    rows = []
    for steps, seed, allowance in SENSITIVITY:
        case = Case("heston-sensitivity", "heston", 262144, steps, seed, 1)
        row = pricing(records[case]["trial"])
        limit = 4 * row["standard_error"] + allowance
        rows.append({**case._asdict(), **row, "discretization_allowance": allowance,
                     "absolute_error_limit": limit, "standard_error_limit": 0.04,
                     "passed": abs(row["error"]) <= limit and row["standard_error"] <= 0.04})
    difference = rows[-1]["estimate"] - rows[0]["estimate"]
    combined_se = math.hypot(rows[-1]["standard_error"], rows[0]["standard_error"])
    return {"rows": rows, "passed": all(row["passed"] for row in rows),
            "fine_minus_coarse": difference, "combined_standard_error": combined_se,
            "fine_minus_coarse_in_combined_standard_errors": difference / combined_se}


def require_heston_sensitivity(records):
    result = sensitivity(records)
    failed = [str(row["steps"]) for row in result["rows"] if not row["passed"]]
    require(not failed, f"Heston sensitivity gate failed at {', '.join(failed)} steps")
    return result


def run_stages(args):
    executable_path = args.exe.resolve(strict=True)
    executable = binary_identity(executable_path)
    output = args.output.resolve()
    inputs = [path.resolve(strict=True) for path in args.input]
    require(output not in inputs, "the output JSONL already serves as an input for resuming")
    if output.exists():
        inputs.append(output)
    records = load_records(inputs)
    environment = {key: value for key, value in os.environ.items() if key not in RUNTIME_ENV}
    environment["GOMAXPROCS"] = str(WORKERS)
    runtime_environment = {key: environment.get(key) for key in RUNTIME_ENV}
    host = host_identity()
    python = {"implementation": platform.python_implementation(), "version": platform.python_version()}
    if records:
        first = next(iter(records.values()))
        require(build_signature(executable, runtime_environment) == build_signature(first["executable"], first["runtime_environment"]),
                "new executable or environment is incompatible with existing records")
        settings = build_settings(executable["go_version_m"])
        for record in records.values():
            trial = record["trial"]
            if record["host"] == host and (trial["os"], trial["arch"]) == (settings["GOOS"], settings["GOARCH"]):
                require(executable["sha256"] == record["executable"]["sha256"], "new executable differs on the same host and platform")
    selected = args.stage or STAGES
    output.parent.mkdir(parents=True, exist_ok=True)
    for stage in STAGES:
        if stage not in selected:
            continue
        if stage.startswith("heston-"):
            require_stages(records, ("gbm-matrix", "gbm-coverage"))
        if stage in ("heston-matrix", "heston-coverage"):
            require_heston_sensitivity(records)
        for case in CASES:
            if case.stage != stage or case in records:
                continue
            command = [str(executable_path), *case.flags()]
            trial_json, elapsed, rss, rss_method, rss_error = measure(command, environment)
            require(file_digest(executable_path) == executable["sha256"], "executable changed during the run")
            record = {
                "record_version": 1, "case": case._asdict(), "command": [executable["name"], *case.flags()],
                "runtime_environment": runtime_environment, "host": host, "executable": executable,
                "python": python, "wall_elapsed_ns": elapsed, "peak_rss_bytes": rss, "peak_rss_method": rss_method,
                "peak_rss_error": rss_error,
            }
            record_json = json.dumps(record, allow_nan=False, separators=(",", ":"))
            record["trial"] = json_loads(trial_json)
            validate_record(record)
            records[case] = record
            compatible(records)
            with output.open("a", encoding="utf-8", newline="\n") as raw:
                raw.write(record_json[:-1] + ',"trial":' + trial_json + "}\n")
            print(f"{stage}: {case.paths} paths, {case.steps} steps, seed {case.seed}, trial {case.trial}: {elapsed / 1e9:.3f} s",
                  file=sys.stderr, flush=True)
        if stage == "heston-sensitivity":
            print(json.dumps(require_heston_sensitivity(records)), file=sys.stderr, flush=True)
    require(file_digest(executable_path) == executable["sha256"], "executable changed during the run")


def performance(records):
    samples = defaultdict(list)
    for record in records:
        trial = record["trial"]
        key = json.dumps((record["host"], record["executable"]["sha256"], trial["os"], trial["arch"]), sort_keys=True)
        samples[key].append(record)
    groups = []
    for key, rows in sorted(samples.items()):
        host, digest, target_os, arch = json.loads(key)
        metrics = {}
        for name in PROCESS_METRICS:
            values = [row.get(name, row["trial"].get(name, row["trial"]["timings"].get(name))) for row in rows]
            observed = [value for value in values if value is not None]
            metrics[name] = (dict(median=statistics.median(observed), minimum=min(observed), maximum=max(observed),
                                  observed_trials=len(observed)) if observed else None)
        groups.append({"host": host, "executable_sha256": digest, "go_os": target_os, "go_arch": arch,
                       "process_trials": [row["case"]["trial"] for row in rows], "metrics": metrics,
                       "peak_rss_methods": sorted({row["peak_rss_method"] for row in rows if row["peak_rss_method"]}),
                       "peak_rss_errors": sorted({row["peak_rss_error"] for row in rows if row["peak_rss_error"]})})
    return groups


def hedge_summary(trial):
    columns = ("rebalances", "cost_bps", "tail_count", *HEDGE_METRICS)
    return [{column: row[column] for column in columns} for row in trial["results"]]


def matrix(records, model):
    cells = []
    for paths in PATH_COUNTS:
        rows = [records[Case(f"{model}-matrix", model, paths, 252, 42, trial)] for trial in range(1, 4)]
        first = rows[0]["trial"]
        for row in rows[1:]:
            for field, value in pricing(row["trial"]).items():
                close(value, pricing(first)[field], f"{model} same-seed pricing repeat, {field}")
            for actual, expected in zip(hedge_summary(row["trial"]), hedge_summary(first)):
                for field, value in actual.items():
                    close(value, expected[field], f"{model} same-seed hedge repeat, {field}")
        cells.append({"paths": paths, "steps": 252, "seed": 42, "process_trials": len(rows),
                      "pricing": pricing(first), "hedge_rows": hedge_summary(first), "performance": performance(rows)})
    return cells


def coverage(records, model):
    rows = []
    for seed in range(1, 31):
        trial = records[Case(f"{model}-coverage", model, 16384, 252, seed, 1)]["trial"]
        row = pricing(trial)
        half_width = 1.96 * row["standard_error"]
        rows.append({"seed": seed, **row, "interval_lower": row["estimate"] - half_width,
                     "interval_upper": row["estimate"] + half_width, "hit": abs(row["error"]) <= half_width})
    return {"paths": 16384, "steps": 252, "hits": sum(row["hit"] for row in rows),
            "trials": len(rows), "normal_multiplier": 1.96, "nominal_coverage": 0.95, "rows": rows}


def summarize(args):
    require(args.output.resolve() not in [source.resolve() for source in args.input], "summary would overwrite raw data")
    records = load_records(args.input)
    require_stages(records, STAGES)
    gate = require_heston_sensitivity(records)
    first = records[CASES[0]]
    summary = {
        "summary_version": 1, "source_revision": first["executable"]["source_revision"],
        "go_version": first["trial"]["go"], "raw_trial_count": len(records),
        "stage_counts": {stage: sum(case.stage == stage for case in records) for stage in STAGES},
        "price_references": {model: records[Case(f"{model}-matrix", model, 4096, 252, 42, 1)]["trial"]["price_reference"]
                             for model in ("gbm", "heston")},
        "heston_sensitivity": gate,
        "matrix": {model: matrix(records, model) for model in ("gbm", "heston")},
        "coverage": {model: coverage(records, model) for model in ("gbm", "heston")},
    }
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(summary, allow_nan=False, indent=2) + "\n", encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="subcommand", required=True)
    run = commands.add_parser("run", help="run or resume the fixed protocol")
    run.add_argument("--exe", type=Path, required=True)
    run.add_argument("--output", type=Path, required=True, help="append trials to this JSONL file")
    run.add_argument("--input", type=Path, action="append", default=[], help="use already recorded trials from this JSONL file")
    run.add_argument("--stage", choices=STAGES, action="append", help="select a stage (default: all stages)")
    report = commands.add_parser("summarize", help="validate and aggregate a complete protocol")
    report.add_argument("input", type=Path, nargs="+", help="one or more nonoverlapping study JSONL files")
    report.add_argument("--output", type=Path, required=True, help="write the reconciled summary as JSON")
    args = parser.parse_args()
    try:
        if args.subcommand == "run":
            run_stages(args)
        else:
            summarize(args)
    except (OSError, ValueError, KeyError, TypeError, IndexError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"hedge_study: {error}\n")


if __name__ == "__main__":
    main()
