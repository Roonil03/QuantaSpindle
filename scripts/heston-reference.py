#!/usr/bin/env python3
"""Price the fixed Heston European call with the QuantLib 1.40 oracle."""

import cmath
import json
import math

import QuantLib as ql


PARAMETERS = {
    "spot": 100.0,
    "strike": 100.0,
    "rate": 0.03,
    "dividend_yield": 0.0,
    "years": 1.0,
    "kappa": 2.0,
    "theta": 0.04,
    "initial_variance": 0.04,
    "vol_of_variance": 0.3,
    "rho": -0.7,
}


def fourier_call(p, limit, panels):
    """Evaluate Lewis's half-shifted integral by composite Simpson quadrature."""
    spot, strike, years = p["spot"], p["strike"], p["years"]
    rate, yield_ = p["rate"], p["dividend_yield"]
    kappa, theta = p["kappa"], p["theta"]
    variance, vol, rho = p["initial_variance"], p["vol_of_variance"], p["rho"]
    log_forward_moneyness = math.log(spot / strike) + (rate - yield_) * years
    vol_squared = vol * vol

    def integrand(u):
        z = complex(u, -0.5)
        # The Little Heston Trap's stable characteristic function of log(S_T / F).
        beta = kappa - rho * vol * 1j * z
        d = cmath.sqrt(beta * beta + vol_squared * z * (z + 1j))
        g = (beta - d) / (beta + d)
        decay = cmath.exp(-d * years)
        ratio = (1 - g * decay) / (1 - g)
        c = kappa * theta / vol_squared * ((beta - d) * years - 2 * cmath.log(ratio))
        variance_loading = (beta - d) / vol_squared * (1 - decay) / (1 - g * decay)
        return cmath.exp(c + variance_loading * variance + 1j * u * log_forward_moneyness).real / (
            u * u + 0.25
        )

    spacing = limit / panels
    odd = math.fsum(integrand(i * spacing) for i in range(1, panels, 2))
    even = math.fsum(integrand(i * spacing) for i in range(2, panels, 2))
    integral = spacing / 3 * (integrand(0) + 4 * odd + 2 * even + integrand(limit))
    prepaid_forward = spot * math.exp(-yield_ * years)
    discounted_strike = strike * math.exp(-rate * years)
    return prepaid_forward - math.sqrt(prepaid_forward * discounted_strike) * integral / math.pi


def quantlib_pricing(p):
    evaluation_date = ql.Date(1, ql.January, 2025)
    expiration = evaluation_date + 365
    day_count = ql.Actual365Fixed()
    ql.Settings.instance().evaluationDate = evaluation_date
    if day_count.yearFraction(evaluation_date, expiration) != p["years"]:
        raise RuntimeError("Expected a one-year term")

    def flat_curve(rate):
        curve = ql.FlatForward(evaluation_date, rate, day_count, ql.Continuous)
        return ql.YieldTermStructureHandle(curve)

    risk_free = flat_curve(p["rate"])
    dividend = flat_curve(p["dividend_yield"])
    spot = ql.QuoteHandle(ql.SimpleQuote(p["spot"]))
    process = ql.HestonProcess(
        risk_free,
        dividend,
        spot,
        p["initial_variance"],
        p["kappa"],
        p["theta"],
        p["vol_of_variance"],
        p["rho"],
    )
    model = ql.HestonModel(process)
    exercise = ql.EuropeanExercise(expiration)

    def price(option_type, engine):
        payoff = ql.PlainVanillaPayoff(option_type, p["strike"])
        option = ql.VanillaOption(payoff, exercise)
        option.setPricingEngine(engine)
        return option.NPV()

    laguerre = ql.AnalyticHestonEngine(model, 144)
    call = price(ql.Option.Call, laguerre)
    estimates = {
        "gauss_laguerre_96": price(ql.Option.Call, ql.AnalyticHestonEngine(model, 96)),
        "gauss_laguerre_144": call,
        "gauss_lobatto_1e-11": price(
            ql.Option.Call, ql.AnalyticHestonEngine(model, 1e-11, 10_000)
        ),
    }
    put = price(ql.Option.Put, laguerre)
    parity_call = (
        put + p["spot"] * dividend.discount(expiration) - p["strike"] * risk_free.discount(expiration)
    )
    return call, put, parity_call, estimates


def main():
    if ql.__version__ != "1.40":
        raise RuntimeError(f"Expected QuantLib 1.40, got {ql.__version__}")

    call, put, parity_call, estimates = quantlib_pricing(PARAMETERS)
    independent_estimates = {
        "simpson_cutoff_256_panels_16384": fourier_call(PARAMETERS, 256, 16_384),
        "simpson_cutoff_512_panels_65536": fourier_call(PARAMETERS, 512, 65_536),
    }
    checks = [*estimates.values(), parity_call, *independent_estimates.values()]
    max_discrepancy = max(abs(check - call) for check in checks)
    if not all(math.isclose(check, call, rel_tol=0.0, abs_tol=1e-9) for check in checks):
        raise RuntimeError(f"Reference checks differ by up to {max_discrepancy:g}")

    # Alan Lewis's at-the-money reference case in QuantLib's Heston test suite.
    lewis_parameters = dict(
        PARAMETERS, rate=0.01, dividend_yield=0.02, kappa=4.0, theta=0.25, vol_of_variance=1.0, rho=-0.5
    )
    lewis_reference = 16.070154917028834
    lewis_quantlib = quantlib_pricing(lewis_parameters)[0]
    lewis_independent = fourier_call(lewis_parameters, 512, 65_536)
    if any(abs(value - lewis_reference) > 1e-9 for value in (lewis_quantlib, lewis_independent)):
        raise RuntimeError("Alan Lewis's published reference case did not reproduce")

    print(json.dumps({
        "quantlib_version": ql.__version__,
        "parameters": PARAMETERS,
        "call_price": call,
        "put_price": put,
        "call_from_put_call_parity": parity_call,
        "call_quadrature_checks": estimates,
        "independent_fourier_checks": independent_estimates,
        "max_absolute_discrepancy": max_discrepancy,
        "lewis_published_case": {
            "parameters": lewis_parameters,
            "published_call": lewis_reference,
            "quantlib_call": lewis_quantlib,
            "independent_call": lewis_independent,
        },
    }, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
