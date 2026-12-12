package licences

import (
	"math"
	"sort"
	"time"

	"github.com/workflowproj/workflow/internal/db/dbq"
)

// How a licence is licensed, its states, what its cost is the price of, and how often it is paid.
const (
	ModelNamed    = "named"    // to named people
	ModelFloating = "floating" // to a number of people at the same time
	ModelSite     = "site"     // to everyone: no seats

	StatusActive    = "active"
	StatusTrial     = "trial"
	StatusCancelled = "cancelled"
	StatusExpired   = "expired"

	BasisPerSeat = "per_seat"
	BasisTotal   = "total"

	PeriodMonthly   = "monthly"
	PeriodQuarterly = "quarterly"
	PeriodAnnual    = "annual"
	PeriodOneTime   = "one_time"
)

var (
	models   = []string{ModelNamed, ModelFloating, ModelSite}
	statuses = []string{StatusActive, StatusTrial, StatusCancelled, StatusExpired}
	bases    = []string{BasisPerSeat, BasisTotal}
	periods  = []string{PeriodMonthly, PeriodQuarterly, PeriodAnnual, PeriodOneTime}
)

// perYear is how many times a billing period is paid in a year (a one-time cost never recurs).
var perYear = map[string]float64{PeriodMonthly: 12, PeriodQuarterly: 4, PeriodAnnual: 1, PeriodOneTime: 0}

// Costs are what a licence comes to, worked out from what is stored.
type Costs struct {
	// Yearly and Monthly are the recurring cost; OneTime is a single purchase and is in neither.
	Yearly, Monthly, OneTime float64
	// SeatsUsed is nil when it is not known: a site licence, or a floating one without a figure.
	SeatsUsed *int
	// UnusedSeats and UnusedYearly are the seats paid for and not used, and their share of the
	// yearly cost.
	UnusedSeats  *int
	UnusedYearly float64
	// NoticeBy is the last day to tell the vendor not to renew (licences that renew by themselves).
	NoticeBy *time.Time
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Live reports whether a licence is being paid for: cancelled and expired ones count for nothing.
func Live(l dbq.Licence) bool { return l.Status == StatusActive || l.Status == StatusTrial }

// CostsOf works out a licence's costs; holders is how many people hold a seat of it.
func CostsOf(l dbq.Licence, holders int) Costs {
	var c Costs
	period := l.CostAmount
	if l.CostBasis == BasisPerSeat {
		seats := 0
		if l.SeatsPurchased != nil {
			seats = int(*l.SeatsPurchased)
		}
		period *= float64(seats)
	}
	if l.BillingPeriod == PeriodOneTime {
		c.OneTime = round2(period)
	} else {
		c.Yearly = round2(period * perYear[l.BillingPeriod])
		c.Monthly = round2(c.Yearly / 12)
	}
	switch l.Model {
	case ModelNamed:
		c.SeatsUsed = &holders
	case ModelFloating:
		if l.SeatsInUse != nil {
			used := int(*l.SeatsInUse)
			c.SeatsUsed = &used
		}
	}
	if c.SeatsUsed != nil && l.SeatsPurchased != nil && *l.SeatsPurchased > 0 {
		unused := max(int(*l.SeatsPurchased)-*c.SeatsUsed, 0)
		c.UnusedSeats = &unused
		c.UnusedYearly = round2(c.Yearly * float64(unused) / float64(*l.SeatsPurchased))
	}
	if l.RenewalDate != nil && l.AutoRenew {
		by := l.RenewalDate.AddDate(0, 0, -int(l.NoticeDays))
		c.NoticeBy = &by
	}
	return c
}

// Total is what the live licences in one currency come to. Currencies are never converted.
type Total struct {
	Currency                               string
	Licences                               int
	Yearly, Monthly, OneTime, UnusedYearly float64
}

// Summary describes a list of licences.
type Summary struct {
	Licences, Live            int
	SeatsPurchased, SeatsUsed int
	UnusedSeats               int
	Totals                    []Total // by currency, the largest yearly cost first
	RenewingSoon              int     // live licences whose renewal date is within RenewalWindow
}

// RenewalWindow is how far ahead a renewal counts as "soon".
const RenewalWindow = 60

// Summarise totals a list. Only live licences count towards seats and costs.
func Summarise(items []Licence, today time.Time) Summary {
	s := Summary{Licences: len(items), Totals: []Total{}}
	by := map[string]*Total{}
	until := today.AddDate(0, 0, RenewalWindow)
	for _, it := range items {
		if !Live(it.Row) {
			continue
		}
		s.Live++
		t := by[it.Row.Currency]
		if t == nil {
			t = &Total{Currency: it.Row.Currency}
			by[it.Row.Currency] = t
		}
		t.Licences++
		t.Yearly += it.Costs.Yearly
		t.OneTime += it.Costs.OneTime
		t.UnusedYearly += it.Costs.UnusedYearly
		if it.Row.SeatsPurchased != nil {
			s.SeatsPurchased += int(*it.Row.SeatsPurchased)
			if it.Costs.SeatsUsed != nil {
				s.SeatsUsed += min(*it.Costs.SeatsUsed, int(*it.Row.SeatsPurchased))
			}
		}
		if it.Costs.UnusedSeats != nil {
			s.UnusedSeats += *it.Costs.UnusedSeats
		}
		if d := it.Row.RenewalDate; d != nil && !d.Before(today) && !d.After(until) {
			s.RenewingSoon++
		}
	}
	for _, t := range by {
		t.Yearly, t.OneTime, t.UnusedYearly = round2(t.Yearly), round2(t.OneTime), round2(t.UnusedYearly)
		t.Monthly = round2(t.Yearly / 12)
		s.Totals = append(s.Totals, *t)
	}
	sort.Slice(s.Totals, func(i, j int) bool {
		if s.Totals[i].Yearly != s.Totals[j].Yearly {
			return s.Totals[i].Yearly > s.Totals[j].Yearly
		}
		return s.Totals[i].Currency < s.Totals[j].Currency
	})
	return s
}
