"""Regression checks for the study protocol without running path simulations."""

from argparse import Namespace
from collections import Counter
import math
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from scripts import hedge_study as study


def price_record(reference, error, standard_error):
    return {"trial": {"premium": reference, "monte_carlo_price": {"mean": reference + error},
                      "price_error": error, "price_std_error": standard_error}}


def representative_gbm_trial(case):
    # A two-point payoff sample and flat hedge rows exercise the report schema.
    count = case.paths
    sample_sd = 0.5 * math.sqrt(count / (count - 1))
    premium = 9.413403383853016
    price = dict(count=count, mean=9.5, std_dev=sample_sd, min=9, p01=9, p05=9,
                 median=9, p95=10, p99=10, max=10)
    flat = dict(count=count, mean=0, std_dev=0, min=0, p01=0, p05=0, median=0, p95=0, p99=0, max=0)
    schedules, rows = [], []
    for rebalances in (5, 21, 63):
        denominator = rebalances + 1
        steps = [(2 * trade * case.steps + denominator) // (2 * denominator)
                 for trade in range(1, denominator)]
        schedules.append(dict(rebalances=rebalances, steps=steps, times=[step / case.steps for step in steps]))
        for cost in (0, 1, 5):
            rows.append(dict(rebalances=rebalances, cost_bps=cost, tail_count=41,
                             mean_hedge_error=0, rmse=0, mean_turnover=0, mean_transaction_cost=0,
                             mean_terminal_transaction_cost=0, loss_var_99=0, loss_es_99=0,
                             hedge_error=flat.copy(), loss=flat.copy()))
    return dict(schema_version=1, operation="trial", model="gbm", backend="cpu-splitmix64-v1-boxmuller",
                config=dict(scenarios=count, steps=case.steps, seed=case.seed, workers=4, batch_size=128,
                            costs_bps=[0, 1, 5]),
                gomaxprocs=4, contract=study.CONTRACT.copy(), price_reference=dict(method="black-scholes"),
                premium=premium, monte_carlo_price=price, price_error=price["mean"] - premium,
                price_std_error=sample_sd / math.sqrt(count), schedules=schedules, results=rows,
                timings=dict(path_generation_ns=4, payoff_aggregation_ns=6, pricing_ns=10,
                             hedge_aggregation_ns=5, total_ns=16), go_allocated_bytes=128, go_allocations=4)


class HedgeStudyTest(unittest.TestCase):
    def test_protocol_case_counts_and_seeds(self):
        expected_counts = {"gbm-matrix": 12, "gbm-coverage": 30, "heston-sensitivity": 3,
                           "heston-matrix": 12, "heston-coverage": 30}
        self.assertEqual(Counter(case.stage for case in study.CASES), expected_counts)
        self.assertEqual(len(study.CASE_SET), 87)
        for model in ("gbm", "heston"):
            with self.subTest(model=model):
                matrix = [case for case in study.CASES if case.stage == f"{model}-matrix"]
                self.assertEqual([(case.paths, case.steps, case.seed, case.trial) for case in matrix],
                                 [(paths, 252, 42, trial) for paths in (4096, 16384, 65536, 262144)
                                  for trial in (1, 2, 3)])
                coverage = [case for case in study.CASES if case.stage == f"{model}-coverage"]
                self.assertEqual([(case.paths, case.steps, case.seed, case.trial) for case in coverage],
                                 [(16384, 252, seed, 1) for seed in range(1, 31)])

    def test_sensitivity_gate_includes_exact_limits(self):
        grid = [(126, 8101, 0.08), (252, 8102, 0.03), (504, 8103, 0.01)]
        cases = [study.Case("heston-sensitivity", "heston", 262144, steps, seed, 1)
                 for steps, seed, _ in grid]
        records = {case: price_record(9, (-1)**i * (4 * 0.04 + allowance), 0.04)
                   for i, (case, (_, _, allowance)) in enumerate(zip(cases, grid))}
        result = study.require_heston_sensitivity(records)
        self.assertTrue(result["passed"])
        self.assertAlmostEqual(result["fine_minus_coarse"], -0.07)
        self.assertAlmostEqual(result["combined_standard_error"], math.sqrt(2) * 0.04)

        records[cases[1]] = price_record(9, 0, math.nextafter(0.04, math.inf))
        records[cases[2]] = price_record(9, -math.nextafter(4 * 0.04 + 0.01, math.inf), 0.04)
        with self.assertRaisesRegex(ValueError, "Heston sensitivity gate failed at 252, 504 steps"):
            study.require_heston_sensitivity(records)

    def test_coverage_includes_both_interval_endpoints_and_requires_every_seed(self):
        for model in ("gbm", "heston"):
            with self.subTest(model=model):
                half_width = 1.96 * 0.125
                errors = [half_width, -half_width, math.nextafter(half_width, math.inf)]
                cases = [study.Case(f"{model}-coverage", model, 16384, 252, seed, 1) for seed in range(1, 31)]
                records = {case: price_record(9, error, 0.125) for case, error in zip(cases, errors + [0] * 27)}
                result = study.coverage(records, model)
                self.assertEqual((result["hits"], result["trials"]), (29, 30))
                self.assertEqual([row["hit"] for row in result["rows"][:3]], [True, True, False])
                del records[cases[-1]]
                with self.assertRaisesRegex(ValueError, f"{model}-coverage missing 1"):
                    study.require_stages(records, (f"{model}-coverage",))

    def test_summary_rejects_missing_cases_and_truncated_jsonl(self):
        with TemporaryDirectory() as directory:
            folder = Path(directory)
            raw = folder / "trials.jsonl"
            output = folder / "summary.json"
            args = Namespace(input=[raw], output=output)
            raw.write_text("", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "incomplete protocol: gbm-matrix missing 12"):
                study.summarize(args)
            raw.write_text('{"trial":', encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "partial JSONL line at end of file"):
                study.summarize(args)
            self.assertFalse(output.exists())

    def test_validation_rejects_wrong_tail_and_path_counts(self):
        case = study.Case("gbm-matrix", "gbm", 4096, 252, 42, 1)
        trial = representative_gbm_trial(case)
        study.validate_trial(case, trial)
        trial["results"][-1]["tail_count"] = 40
        with self.assertRaisesRegex(ValueError, "tail_count must equal 41"):
            study.validate_trial(case, trial)
        trial["results"][-1]["tail_count"] = 41
        trial["results"][-1]["loss"]["count"] -= 1
        with self.assertRaisesRegex(ValueError, "loss must contain 4096 paths"):
            study.validate_trial(case, trial)
