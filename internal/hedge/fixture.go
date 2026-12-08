package hedge

import (
	"fmt"
	"math"
)

// LedgerEntry is one trade and settlement row. Interest and signed cash
// flows bridge CashBefore and CashAfter, with TransactionCost a positive debit.
type LedgerEntry struct {
	Event           string  `json:"event"`
	Step            int     `json:"step"`
	Time            float64 `json:"time"`
	Spot            float64 `json:"spot"`
	SharesBefore    float64 `json:"shares_before"`
	TradeShares     float64 `json:"trade_shares"`
	SharesAfter     float64 `json:"shares_after"`
	CashBefore      float64 `json:"cash_before"`
	Interest        float64 `json:"interest"`
	PremiumCashFlow float64 `json:"premium_cash_flow"`
	TradeCashFlow   float64 `json:"trade_cash_flow"`
	TransactionCost float64 `json:"transaction_cost"`
	PayoffCashFlow  float64 `json:"payoff_cash_flow"`
	CashAfter       float64 `json:"cash_after"`
}

// FixtureReport records a single deterministic round trip for cash reconciliation.
type FixtureReport struct {
	Contract                Contract      `json:"contract"`
	Premium                 float64       `json:"premium"`
	CostBPS                 float64       `json:"cost_bps"`
	SpotPath                []float64     `json:"spot_path"`
	RebalanceSteps          []int         `json:"rebalance_steps"`
	Ledger                  []LedgerEntry `json:"ledger"`
	Payoff                  float64       `json:"payoff"`
	HedgeError              float64       `json:"hedge_error"`
	GrossHedgeError         float64       `json:"gross_hedge_error"`
	Turnover                float64       `json:"turnover"`
	TransactionCost         float64       `json:"transaction_cost"`
	TerminalTransactionCost float64       `json:"terminal_transaction_cost"`
}

// Fixture runs an opening hedge, one intermediate hedge and liquidation at
// 10 bps, keeping every interest and cash flow visible for hand reconciliation.
func Fixture() (FixtureReport, error) {
	path := []float64{initialSpot, 110, 120}
	const costBPS = 10
	fraction := costBPS * basisPoint
	premium, initialDelta := BlackScholes(initialSpot, maturity)
	half := maturity / 2
	_, middleDelta := BlackScholes(path[1], half)
	payoff := callPayoff(path[2])
	growth := math.Exp(rate * half)
	out := FixtureReport{
		Contract: FixedContract(), Premium: premium, CostBPS: costBPS,
		SpotPath: path, RebalanceSteps: []int{1}, Ledger: make([]LedgerEntry, len(path)), Payoff: payoff,
	}
	steps := [...]struct {
		event   string
		shares  float64
		premium float64
		payoff  float64
	}{
		{event: "open", shares: initialDelta, premium: premium},
		{event: "rebalance", shares: middleDelta},
		{event: "liquidate_and_settle", payoff: -payoff},
	}
	var cash, shares float64
	for i, step := range steps {
		at := float64(i) * half
		trade := tradeAt(path[i], shares, step.shares)
		fee := fraction * trade.notional
		interest := 0.0
		if i > 0 {
			interest = cash * math.Expm1(rate*half)
		}
		after := cash + interest + step.premium + trade.cashFlow - fee + step.payoff
		out.Ledger[i] = LedgerEntry{
			Event: step.event, Step: i, Time: at, Spot: path[i],
			SharesBefore: shares, TradeShares: trade.shares, SharesAfter: step.shares,
			CashBefore: cash, Interest: interest, CashAfter: after,
			PremiumCashFlow: step.premium, TradeCashFlow: trade.cashFlow,
			TransactionCost: fee, PayoffCashFlow: step.payoff,
		}
		cash, shares = after, step.shares
		out.Turnover += trade.notional
		out.TransactionCost += fee
		out.TerminalTransactionCost += fee * math.Exp(rate*(maturity-at))
	}
	initial := position{cash: premium}
	initial.trade(path[0], initialDelta, 1, math.Exp(rate*maturity))
	plan := hedgePlan{
		schedule:   Schedule{Steps: out.RebalanceSteps},
		trades:     []scheduledTrade{{cashGrowth: growth, terminalGrowth: growth}},
		lastGrowth: growth,
	}
	ledger := applyPlan(path, []float64{middleDelta}, plan, initial, payoff)
	out.GrossHedgeError = ledger.grossHedgeError
	out.HedgeError = cash
	const tolerance = 1e-12
	if math.Abs(ledger.netHedgeError(fraction)-cash) > tolerance ||
		math.Abs(ledger.turnover-out.Turnover) > tolerance ||
		math.Abs(ledger.terminalTurnover*fraction-out.TerminalTransactionCost) > tolerance {
		return FixtureReport{}, fmt.Errorf("fixture cash ledger does not match the study hedge")
	}
	return out, nil
}
