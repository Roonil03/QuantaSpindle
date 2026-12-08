// Package hedge runs the fixed European call replication study.
package hedge

import "math"

const (
	initialSpot   = 100.0
	strike        = 100.0
	rate          = 0.03
	volatility    = 0.20
	maturity      = 1.0
	basisPoint    = 0.0001
	tailLevel     = 0.99
	scheduleCount = 3
)

var rebalances = [scheduleCount]int{5, 21, 63}

// Contract records the common call and the Black-Scholes hedge policy.
type Contract struct {
	Spot          float64 `json:"spot"`
	Strike        float64 `json:"strike"`
	Rate          float64 `json:"rate"`
	Volatility    float64 `json:"volatility"`
	Maturity      float64 `json:"maturity"`
	DividendYield float64 `json:"dividend_yield"`
	Multiplier    float64 `json:"multiplier"`
}

func FixedContract() Contract {
	return Contract{
		Spot: initialSpot, Strike: strike, Rate: rate, Volatility: volatility,
		Maturity: maturity, DividendYield: 0, Multiplier: 1,
	}
}

// BlackScholes gives the frictionless call price and delta for the fixed
// contract at a positive spot and time to expiry. Only the hedge delta is used
// on a custom path source.
func BlackScholes(spot, timeToExpiry float64) (price, delta float64) {
	volatilityTime := volatility * math.Sqrt(timeToExpiry)
	d1 := standardizedLogMoneyness(spot, (rate+0.5*volatility*volatility)*timeToExpiry, volatilityTime)
	d2 := d1 - volatilityTime
	delta = normalCDF(d1)
	return spot*delta - strike*math.Exp(-rate*timeToExpiry)*normalCDF(d2), delta
}

func standardizedLogMoneyness(spot, driftTime, volatilityTime float64) float64 {
	return (math.Log(spot/strike) + driftTime) / volatilityTime
}

func normalCDF(x float64) float64 {
	return 0.5 * math.Erfc(-x/math.Sqrt2)
}

func callPayoff(terminalSpot float64) float64 {
	return max(0, terminalSpot-strike)
}

type hedgeDate struct {
	step           int
	volatilityTime float64
	driftTime      float64
}

func (d hedgeDate) delta(spot float64) float64 {
	return normalCDF(standardizedLogMoneyness(spot, d.driftTime, d.volatilityTime))
}

func makeHedgeDate(step int, at float64) hedgeDate {
	remaining := maturity - at
	return hedgeDate{
		step: step, volatilityTime: volatility * math.Sqrt(remaining),
		driftTime: (rate + 0.5*volatility*volatility) * remaining,
	}
}

// Schedule describes actual intermediate trades, in addition to the initial
// hedge and mandatory final liquidation. Times are in years.
type Schedule struct {
	Rebalances int       `json:"rebalances"`
	Steps      []int     `json:"steps"`
	Times      []float64 `json:"times"`
}

type scheduledTrade struct {
	deltaIndex     int
	cashGrowth     float64
	terminalGrowth float64
}

type hedgePlan struct {
	schedule   Schedule
	trades     []scheduledTrade
	lastGrowth float64
}

func makePlans(steps int) ([scheduleCount]hedgePlan, []hedgeDate) {
	var plans [scheduleCount]hedgePlan
	var dates []hedgeDate
	deltaByStep := make(map[int]int)
	for i, count := range rebalances {
		plan := &plans[i]
		plan.schedule.Rebalances = count
		plan.schedule.Steps = make([]int, count)
		plan.schedule.Times = make([]float64, count)
		plan.trades = make([]scheduledTrade, count)
		denominator := count + 1
		previous := 0.0
		for j := 1; j <= count; j++ {
			// Round to the nearest grid point, choosing the later point at a tie.
			step := (j*steps + denominator/2) / denominator
			at := maturity * float64(step) / float64(steps)
			deltaIndex, exists := deltaByStep[step]
			if !exists {
				deltaIndex = len(dates)
				dates = append(dates, makeHedgeDate(step, at))
				deltaByStep[step] = deltaIndex
			}
			plan.schedule.Steps[j-1] = step
			plan.schedule.Times[j-1] = at
			plan.trades[j-1] = scheduledTrade{
				deltaIndex:     deltaIndex,
				cashGrowth:     math.Exp(rate * (at - previous)),
				terminalGrowth: math.Exp(rate * (maturity - at)),
			}
			previous = at
		}
		plan.lastGrowth = math.Exp(rate * (maturity - previous))
	}
	return plans, dates
}

type position struct {
	shares           float64
	cash             float64
	turnover         float64
	terminalTurnover float64
}

type stockTrade struct {
	shares   float64
	cashFlow float64
	notional float64
}

func tradeAt(spot, oldShares, targetShares float64) stockTrade {
	shares := targetShares - oldShares
	cashFlow := -shares * spot
	return stockTrade{shares: shares, cashFlow: cashFlow, notional: math.Abs(cashFlow)}
}

func (p *position) trade(spot, targetShares, cashGrowth, terminalGrowth float64) {
	trade := tradeAt(spot, p.shares, targetShares)
	p.cash = p.cash*cashGrowth + trade.cashFlow
	p.turnover += trade.notional
	p.terminalTurnover += trade.notional * terminalGrowth
	p.shares = targetShares
}

type pathLedger struct {
	// All fees are proportional to trade notional. Keep the frictionless cash
	// balance and future value of that notional separately so every cost
	// scenario can be calculated from one pass through the hedge.
	grossHedgeError  float64
	turnover         float64
	terminalTurnover float64
}

func (p pathLedger) netHedgeError(fraction float64) float64 {
	return p.grossHedgeError - fraction*p.terminalTurnover
}

func applyPlan(path []float64, deltas []float64, plan hedgePlan, initial position, payoff float64) pathLedger {
	holding := initial
	for i, trade := range plan.trades {
		holding.trade(path[plan.schedule.Steps[i]], deltas[trade.deltaIndex], trade.cashGrowth, trade.terminalGrowth)
	}
	holding.trade(path[len(path)-1], 0, plan.lastGrowth, 1)
	return pathLedger{
		grossHedgeError:  holding.cash - payoff,
		turnover:         holding.turnover,
		terminalTurnover: holding.terminalTurnover,
	}
}
