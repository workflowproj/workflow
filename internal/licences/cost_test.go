package licences

import (
	"testing"
	"time"

	"github.com/workflowproj/workflow/internal/db/dbq"
)

func i32(v int32) *int32 { return &v }

func day(s string) *time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestCostsOf(t *testing.T) {
	cases := []struct {
		name                     string
		l                        dbq.Licence
		holders                  int
		yearly, monthly, oneTime float64
		used, unused             int // -1 for not known
		unusedYearly             float64
	}{
		{"per seat monthly, named", dbq.Licence{Model: ModelNamed, CostBasis: BasisPerSeat, BillingPeriod: PeriodMonthly, CostAmount: 10, SeatsPurchased: i32(10)}, 7, 1200, 100, 0, 7, 3, 360},
		{"total annual, floating", dbq.Licence{Model: ModelFloating, CostBasis: BasisTotal, BillingPeriod: PeriodAnnual, CostAmount: 5000, SeatsPurchased: i32(20), SeatsInUse: i32(15)}, 0, 5000, 416.67, 0, 15, 5, 1250},
		{"floating without a figure", dbq.Licence{Model: ModelFloating, CostBasis: BasisTotal, BillingPeriod: PeriodQuarterly, CostAmount: 250, SeatsPurchased: i32(20)}, 0, 1000, 83.33, 0, -1, -1, 0},
		{"site", dbq.Licence{Model: ModelSite, CostBasis: BasisTotal, BillingPeriod: PeriodAnnual, CostAmount: 999.99}, 0, 999.99, 83.33, 0, -1, -1, 0},
		{"one-time per seat", dbq.Licence{Model: ModelNamed, CostBasis: BasisPerSeat, BillingPeriod: PeriodOneTime, CostAmount: 300, SeatsPurchased: i32(4)}, 4, 0, 0, 1200, 4, 0, 0},
		{"named without a seat count", dbq.Licence{Model: ModelNamed, CostBasis: BasisTotal, BillingPeriod: PeriodMonthly, CostAmount: 20}, 2, 240, 20, 0, 2, -1, 0},
		{"more holders than seats", dbq.Licence{Model: ModelNamed, CostBasis: BasisPerSeat, BillingPeriod: PeriodAnnual, CostAmount: 100, SeatsPurchased: i32(2)}, 3, 200, 16.67, 0, 3, 0, 0},
	}
	for _, c := range cases {
		got := CostsOf(c.l, c.holders)
		if got.Yearly != c.yearly || got.Monthly != c.monthly || got.OneTime != c.oneTime || got.UnusedYearly != c.unusedYearly {
			t.Errorf("%s: yearly %v monthly %v one-time %v unused %v", c.name, got.Yearly, got.Monthly, got.OneTime, got.UnusedYearly)
		}
		val := func(p *int) int {
			if p == nil {
				return -1
			}
			return *p
		}
		if val(got.SeatsUsed) != c.used || val(got.UnusedSeats) != c.unused {
			t.Errorf("%s: used %d unused %d", c.name, val(got.SeatsUsed), val(got.UnusedSeats))
		}
	}
}

func TestNoticeBy(t *testing.T) {
	l := dbq.Licence{RenewalDate: day("2027-03-31"), NoticeDays: 30, AutoRenew: true}
	if got := CostsOf(l, 0).NoticeBy; got == nil || got.Format("2006-01-02") != "2027-03-01" {
		t.Fatalf("notice by %v", got)
	}
	l.AutoRenew = false
	if got := CostsOf(l, 0).NoticeBy; got != nil {
		t.Fatalf("no notice deadline without auto-renew, got %v", got)
	}
}

func TestSummarise(t *testing.T) {
	today := *day("2027-01-01")
	mk := func(l dbq.Licence, holders int) Licence {
		return Licence{Row: l, Holders: holders, Costs: CostsOf(l, holders)}
	}
	items := []Licence{
		mk(dbq.Licence{Status: StatusActive, Currency: "USD", Model: ModelNamed, CostBasis: BasisPerSeat, BillingPeriod: PeriodMonthly, CostAmount: 10, SeatsPurchased: i32(10), RenewalDate: day("2027-02-01")}, 7),
		mk(dbq.Licence{Status: StatusTrial, Currency: "USD", Model: ModelSite, CostBasis: BasisTotal, BillingPeriod: PeriodOneTime, CostAmount: 500}, 0),
		mk(dbq.Licence{Status: StatusActive, Currency: "EUR", Model: ModelFloating, CostBasis: BasisTotal, BillingPeriod: PeriodAnnual, CostAmount: 5000, SeatsPurchased: i32(20), SeatsInUse: i32(15), RenewalDate: day("2027-06-01")}, 0),
		mk(dbq.Licence{Status: StatusCancelled, Currency: "USD", Model: ModelSite, CostBasis: BasisTotal, BillingPeriod: PeriodAnnual, CostAmount: 99999, RenewalDate: day("2027-01-10")}, 0),
	}
	s := Summarise(items, today)
	if s.Licences != 4 || s.Live != 3 || s.SeatsPurchased != 30 || s.SeatsUsed != 22 || s.UnusedSeats != 8 || s.RenewingSoon != 1 {
		t.Fatalf("summary %+v", s)
	}
	if len(s.Totals) != 2 || s.Totals[0] != (Total{Currency: "EUR", Licences: 1, Yearly: 5000, Monthly: 416.67, UnusedYearly: 1250}) ||
		s.Totals[1] != (Total{Currency: "USD", Licences: 2, Yearly: 1200, Monthly: 100, OneTime: 500, UnusedYearly: 360}) {
		t.Fatalf("totals %+v", s.Totals)
	}
}

func TestReminderStep(t *testing.T) {
	for days, want := range map[int]int{60: 60, 45: 60, 31: 60, 30: 30, 8: 30, 7: 7, 0: 7} {
		if got := reminderStep(days); got != want {
			t.Errorf("%d days left: step %d, want %d", days, got, want)
		}
	}
}

func TestKeyHint(t *testing.T) {
	if got := keyHint("ABCD-EFGH-IJKL-MNOP"); got != "…MNOP" {
		t.Errorf("long key: %q", got)
	}
	if got := keyHint("short"); got != "stored" {
		t.Errorf("short key: %q", got)
	}
}
