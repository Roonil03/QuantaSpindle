"""Startup benchmark contract tests; synthetic CUDA records are not GPU timings."""
import copy
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]
CHECKER = ROOT / "scripts" / "check-startup-records.py"
SUMMARIZER = ROOT / "scripts" / "summarize-startup.py"
CPU = "cpu-splitmix64-v1-boxmuller"


def record(mode, backend, paths=256, workers=16, batch=64, startup=True):
    config = dict(Paths=paths, Steps=252, DT=1 / 252, Seed=1,
                  Workers=workers, BatchSize=batch,
                  Assets=[dict(Name="asset", InitialPrice=100, Mu=.05, Sigma=.2)],
                  Regimes=None, Transition=None, InitialRegime=0,
                  Correlation=None, StorePaths=False)
    summary = dict(Backend=backend, Scenarios=paths,
                   MeanReturns=[.01 if backend == CPU else .02],
                   MeanRealizedVolatility=[.2], MeanMaxDrawdown=[.1])
    result = dict(mode=mode, backend=backend, config=config, summary=summary,
                  trial=1, elapsed_ns=40, scenarios_per_second=paths * 1e9 / 40)
    if startup:
        operations = 2 if mode.endswith("reuse") else 1
        runs = [10] * operations
        result.update(operations=operations, run_elapsed_ns=runs,
                      first_run_ns=runs[0], amortized_ns=40 // operations,
                      prepare_ns=3, close_ns=4)
        if operations > 1:
            result["ready_run_ns"] = runs[1:]
        decision = dict(Backend=backend, Reason="fixture", Policy="measured-gbm-v1",
                        MinCUDAPaths=262144, MinSteps=252, Warm=mode == "auto-reuse")
        if mode == "auto-cold":
            result["decision"] = decision
        if mode == "auto-reuse":
            result["decisions"] = [copy.deepcopy(decision) for _ in range(operations)]
    return result


def complete_sweep(paths=256, automatic_backend=CPU):
    baseline = [record("cuda-v0.1.1", "cuda", paths, 1, 16384, startup=False)]
    current = [record("cpu-default", CPU, paths)]
    current.extend(record("cpu", CPU, paths, workers, batch)
                   for workers in (1, 4, 8, 16) for batch in (64, 128, 1024))
    current.extend(record(mode, "cuda", paths, 1, 16384)
                   for mode in ("cuda-cold", "cuda-reuse"))
    current.extend(record(mode, automatic_backend, paths)
                   for mode in ("auto-cold", "auto-reuse"))
    alternative = [record("cuda-cold", "cuda", paths, 1, 16384)]
    for sample in baseline:
        sample.update(phase="cold-pair", block_order=1)
    for sample in current:
        sample.update(phase="cold-pair" if sample["mode"] == "cuda-cold" else "main",
                      block_order=2 if sample["mode"] == "cuda-cold" else 4)
    for sample in alternative:
        sample.update(phase="tagged-native-alternative", block_order=3)
    return baseline, current, alternative


class StartupRecordTest(unittest.TestCase):
    def check_sweep(self, sweep, paths=256):
        with tempfile.TemporaryDirectory() as directory:
            files = [pathlib.Path(directory) / name for name in
                     ("baseline.jsonl", "current.jsonl", "alternative.jsonl")]
            for path, records in zip(files, sweep):
                path.write_text("".join(json.dumps(r, allow_nan=False) + "\n" for r in records), encoding="utf-8")
            result = subprocess.run([sys.executable, str(CHECKER), *map(str, files), "1", str(paths)],
                                    capture_output=True, text=True)
            return result

    def test_complete_sweep_accepts_either_automatic_route(self):
        for backend, paths in ((CPU, 256), ("cuda", 524288)):
            with self.subTest(backend=backend):
                result = self.check_sweep(complete_sweep(paths, backend), paths)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("PASS: 19 unique records", result.stdout)

    def test_forced_cuda_modes_cannot_report_cpu(self):
        for file_index, mode in ((0, "cuda-v0.1.1"), (1, "cuda-cold"),
                                 (1, "cuda-reuse"), (2, "cuda-cold")):
            with self.subTest(file=file_index, mode=mode):
                sweep = complete_sweep()
                sample = next(r for r in sweep[file_index] if r["mode"] == mode)
                sample["backend"] = CPU
                sample["summary"] = copy.deepcopy(sweep[1][0]["summary"])
                result = self.check_sweep(sweep)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("forced backend mismatch", result.stderr)
                self.assertIn(f"{mode} trial 1", result.stderr)

    def test_forced_cpu_modes_cannot_report_cuda(self):
        for mode in ("cpu-default", "cpu"):
            with self.subTest(mode=mode):
                sweep = complete_sweep()
                sample = next(r for r in sweep[1] if r["mode"] == mode)
                sample["backend"] = "cuda"
                sample["summary"] = copy.deepcopy(sweep[0][0]["summary"])
                result = self.check_sweep(sweep)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("forced backend mismatch", result.stderr)
                self.assertIn(f"{mode} trial 1", result.stderr)

    def test_backend_labels_must_agree_even_for_tagged_records(self):
        sweep = complete_sweep()
        sweep[0][0]["backend"] = CPU
        result = self.check_sweep(sweep)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("incorrect backend label for cuda-v0.1.1 trial 1", result.stderr)

    def test_automatic_mode_cannot_claim_unknown_backend(self):
        sweep = complete_sweep()
        sample = next(r for r in sweep[1] if r["mode"] == "auto-cold")
        sample["backend"] = sample["summary"]["Backend"] = "cpu"
        result = self.check_sweep(sweep)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("unknown backend 'cpu'", result.stderr)

    def test_zero_clocks_and_unavailable_rate_remain_compatible(self):
        sweep = complete_sweep()
        for records in sweep:
            for sample in records:
                sample.pop("scenarios_per_second", None)
                for field in ("elapsed_ns", "amortized_ns", "prepare_ns", "close_ns", "first_run_ns"):
                    if field in sample:
                        sample[field] = 0
                for field in ("run_elapsed_ns", "ready_run_ns"):
                    if field in sample:
                        sample[field] = [0] * len(sample[field])
        result = self.check_sweep(sweep)
        self.assertEqual(result.returncode, 0, result.stderr)
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "zero.jsonl"
            path.write_text("".join(json.dumps(r) + "\n" for r in sweep[1]), encoding="utf-8")
            summary = subprocess.run([sys.executable, str(SUMMARIZER), str(path)],
                                     capture_output=True, text=True, check=True)
            rows = [json.loads(line) for line in summary.stdout.splitlines()]
            self.assertEqual(len(rows), 17)
            self.assertTrue(all(r["elapsed_ms"]["median"] == 0 for r in rows))

    def test_zero_run_clock_does_not_require_zero_whole_lifecycle(self):
        sweep = complete_sweep()
        sample = next(r for r in sweep[1] if r["mode"] == "cuda-reuse")
        sample["run_elapsed_ns"][0] = sample["first_run_ns"] = 0
        result = self.check_sweep(sweep)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_negative_clocks_still_fail(self):
        for field in ("run_elapsed_ns", "elapsed_ns", "prepare_ns", "close_ns"):
            with self.subTest(field=field):
                sweep = complete_sweep()
                sample = sweep[1][0]
                if field == "run_elapsed_ns":
                    sample[field][0] = sample["first_run_ns"] = -1
                else:
                    sample[field] = -1
                result = self.check_sweep(sweep)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("clock", result.stderr)


class StartupCommandIntegrationTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        go = shutil.which("go")
        if go is None:
            raise unittest.SkipTest("Go is required for the startup command integration test")
        cls.directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(cls.directory.cleanup)
        cls.binary = pathlib.Path(cls.directory.name) / ("qsstartup.exe" if os.name == "nt" else "qsstartup")
        subprocess.run([go, "build", "-o", str(cls.binary), "./cmd/qsstartup"], cwd=ROOT,
                       capture_output=True, text=True, check=True)

    def test_repeated_inputs_produce_unique_summarizable_trials(self):
        result = subprocess.run([str(self.binary), "-modes", "cpu-default,cpu,cpu-default,cpu",
                                 "-paths", "256,0256,+256", "-workers", "1,1,2,1",
                                 "-cpu-batches", "64,64,128", "-trials", "2"],
                                capture_output=True, text=True, check=True)
        records = [json.loads(line) for line in result.stdout.splitlines()]
        self.assertEqual(len(records), 10)
        identity = lambda r: (r["mode"], json.dumps(r["config"], sort_keys=True))
        first = [identity(r) for r in records if r["trial"] == 1]
        second = [identity(r) for r in records if r["trial"] == 2]
        self.assertEqual(len(set(first)), 5)
        self.assertEqual(second, first[::-1])
        self.assertTrue(all(r["backend"] == CPU for r in records))
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "records.jsonl"
            path.write_text(result.stdout, encoding="utf-8")
            result = subprocess.run([sys.executable, str(SUMMARIZER), str(path)],
                                    capture_output=True, text=True, check=True)
            rows = [json.loads(line) for line in result.stdout.splitlines()]
            self.assertEqual(len(rows), 5)
            self.assertTrue(all(r["n"] == 2 for r in rows))

    def test_small_cpu_benchmark_emits_every_requested_trial(self):
        result = subprocess.run([str(self.binary), "-modes", "cpu-default", "-paths", "1", "-trials", "5"],
                                capture_output=True, text=True, check=True)
        records = [json.loads(line) for line in result.stdout.splitlines()]
        self.assertEqual([r["trial"] for r in records], list(range(1, 6)))
        for sample in records:
            self.assertGreaterEqual(sample["elapsed_ns"], 0)
            if sample["elapsed_ns"] == 0:
                self.assertNotIn("scenarios_per_second", sample)
            else:
                self.assertGreater(sample["scenarios_per_second"], 0)


if __name__ == "__main__":
    unittest.main()
