package retainer

import (
	"testing"
	"time"
)

// hoursRetainer is the shape most of these tests use: 40 hours a month at
// ₹2,500 an hour, change orders at ₹3,500, two bounded scope items and one
// unbounded one.
func hoursRetainer() Retainer {
	r := Retainer{
		Client:                 "Meridian Foods",
		Currency:               INR,
		Basis:                  Hours,
		RatePerHour:            250000,
		ContractedMinutes:      40 * 60,
		ChangeOrderRatePerHour: 350000,
		StartsOn:               NewDate(2026, time.January, 1),
		Scope: []ScopeItem{
			{Label: "Monthly SEO report", AllowanceMinutes: 8 * 60},
			{Label: "Social calendar", AllowanceMinutes: 12 * 60},
			{Label: "Account management"},
		},
	}
	r.Normalise()
	return r
}

func registerWith(t *testing.T, r Retainer, entries ...Entry) *Register {
	t.Helper()
	reg := New()
	if _, err := reg.PutRetainer(r); err != nil {
		t.Fatalf("PutRetainer: %v", err)
	}
	for i, e := range entries {
		if _, err := reg.PutEntry(e); err != nil {
			t.Fatalf("PutEntry %d (%s): %v", i, e.Task, err)
		}
	}
	return reg
}

func log(day int, minutes int, scope, task string) Entry {
	return Entry{
		Client:   "Meridian Foods",
		On:       NewDate(2026, time.November, day),
		Minutes:  minutes,
		ScopeRef: scope,
		Task:     task,
	}
}

func november() Period { return Period{Year: 2026, Month: time.November} }

// spread logs a total across consecutive days from the given one, because no
// one person logs forty hours on a Tuesday and the register refuses to
// pretend otherwise.
func spread(client string, month Period, fromDay, total int, scope, task string) []Entry {
	out := []Entry{}
	day := fromDay
	for total > 0 {
		chunk := total
		if chunk > 8*60 {
			chunk = 8 * 60
		}
		out = append(out, Entry{
			Client: client, On: NewDate(month.Year, month.Month, day),
			Minutes: chunk, ScopeRef: scope, Task: task,
		})
		total -= chunk
		day++
	}
	return out
}

func TestAllowanceFor(t *testing.T) {
	base := hoursRetainer()

	cases := []struct {
		name        string
		mutate      func(r *Retainer)
		period      Period
		wantActive  bool
		wantPartial bool
		wantDays    int
		wantMinutes int
		wantProRate bool
	}{
		{
			name:        "a whole month is the whole allowance",
			period:      november(),
			wantActive:  true,
			wantDays:    30,
			wantMinutes: 2400,
		},
		{
			name:        "a month before the retainer started is not covered",
			period:      Period{2025, time.December},
			wantActive:  false,
			wantDays:    0,
			wantMinutes: 0,
		},
		{
			name:        "starting mid-month pro-rates by days",
			mutate:      func(r *Retainer) { r.StartsOn = NewDate(2026, time.November, 16); r.ProRatePartialPeriods = true },
			period:      november(),
			wantActive:  true,
			wantPartial: true,
			wantDays:    15, // the 16th to the 30th inclusive
			wantMinutes: 1200,
			wantProRate: true,
		},
		{
			name:        "starting mid-month without pro-rating charges the full month",
			mutate:      func(r *Retainer) { r.StartsOn = NewDate(2026, time.November, 16) },
			period:      november(),
			wantActive:  true,
			wantPartial: true,
			wantDays:    15,
			wantMinutes: 2400,
		},
		{
			name: "ending mid-month pro-rates the last month",
			mutate: func(r *Retainer) {
				r.EndsOn = NewDate(2026, time.November, 10)
				r.ProRatePartialPeriods = true
			},
			period:      november(),
			wantActive:  true,
			wantPartial: true,
			wantDays:    10,
			wantMinutes: 800,
			wantProRate: true,
		},
		{
			name: "a month that is only one day long",
			mutate: func(r *Retainer) {
				r.StartsOn = NewDate(2026, time.November, 30)
				r.ProRatePartialPeriods = true
			},
			period:      november(),
			wantActive:  true,
			wantPartial: true,
			wantDays:    1,
			wantMinutes: 80, // 2400/30
			wantProRate: true,
		},
		{
			name: "a month entirely after the retainer ended",
			mutate: func(r *Retainer) {
				r.EndsOn = NewDate(2026, time.October, 31)
			},
			period:     november(),
			wantActive: false,
		},
		{
			name: "pro-rating rounds half up, not away",
			mutate: func(r *Retainer) {
				// 2400 minutes over 28 days, 14 days live: exactly half.
				r.StartsOn = NewDate(2026, time.February, 15)
				r.ProRatePartialPeriods = true
			},
			period:      Period{2026, time.February},
			wantActive:  true,
			wantPartial: true,
			wantDays:    14,
			wantMinutes: 1200,
			wantProRate: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			r.Scope = append([]ScopeItem{}, base.Scope...)
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			got, err := AllowanceFor(r, tc.period)
			if err != nil {
				t.Fatalf("AllowanceFor: %v", err)
			}
			if got.Active != tc.wantActive {
				t.Fatalf("Active = %v, want %v", got.Active, tc.wantActive)
			}
			if got.Partial != tc.wantPartial {
				t.Errorf("Partial = %v, want %v", got.Partial, tc.wantPartial)
			}
			if got.ActiveDays != tc.wantDays {
				t.Errorf("ActiveDays = %d, want %d", got.ActiveDays, tc.wantDays)
			}
			if got.Minutes != tc.wantMinutes {
				t.Errorf("Minutes = %d, want %d", got.Minutes, tc.wantMinutes)
			}
			if got.ProRated != tc.wantProRate {
				t.Errorf("ProRated = %v, want %v", got.ProRated, tc.wantProRate)
			}
		})
	}
}

func TestAllowanceForAFeeRetainerProRatesTheFeeFirst(t *testing.T) {
	r := Retainer{
		Client:                "Bayani Logistics",
		Currency:              PHP,
		Basis:                 Fee,
		RatePerHour:           150000,  // ₱1,500.00
		ContractedFee:         6000000, // ₱60,000.00 = 40 hours
		StartsOn:              NewDate(2026, time.November, 16),
		ProRatePartialPeriods: true,
	}
	r.Normalise()
	got, err := AllowanceFor(r, november())
	if err != nil {
		t.Fatalf("AllowanceFor: %v", err)
	}
	// Half the month: ₱30,000, which at ₱1,500 an hour is 20 hours.
	if got.Value != 3000000 {
		t.Errorf("Value = %s, want 30000.00", got.Value)
	}
	if got.Minutes != 20*60 {
		t.Errorf("Minutes = %d, want %d", got.Minutes, 20*60)
	}
}

func TestBurnForTheOrdinaryCases(t *testing.T) {
	cases := []struct {
		name          string
		mutate        func(r *Retainer)
		entries       []Entry
		asOf          Date
		wantAvailable int
		wantCounted   int
		wantRemaining int
		wantOver      int
		wantBurnBP    int
		wantPace      Pace
		wantStatus    Status
	}{
		{
			name:          "nothing logged is nothing burned",
			asOf:          NewDate(2026, time.November, 15),
			wantAvailable: 2400,
			wantBurnBP:    0,
			wantRemaining: 2400,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name: "half the retainer half way through the month is on track",
			entries: []Entry{
				log(3, 480, "monthly seo report", "October report"),
				log(10, 480, "social calendar", "November calendar"),
				log(11, 240, "account management", "Calls"),
			},
			asOf:          NewDate(2026, time.November, 15),
			wantAvailable: 2400,
			wantCounted:   1200,
			wantRemaining: 1200,
			wantBurnBP:    5000,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name:          "burned to the last minute is not yet over",
			entries:       spread("Meridian Foods", november(), 3, 2400, "account management", "Everything"),
			asOf:          NewDate(2026, time.November, 30),
			wantAvailable: 2400,
			wantCounted:   2400,
			wantRemaining: 0,
			wantBurnBP:    10000,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name:          "one minute past is over",
			entries:       spread("Meridian Foods", november(), 3, 2401, "account management", "Everything and a minute"),
			asOf:          NewDate(2026, time.November, 30),
			wantAvailable: 2400,
			wantCounted:   2401,
			wantRemaining: -1,
			wantOver:      1,
			wantBurnBP:    10004,
			wantPace:      PaceOver,
			wantStatus:    StatusOver,
		},
		{
			name:          "well over",
			entries:       spread("Meridian Foods", november(), 3, 3600, "account management", "A very long month"),
			asOf:          NewDate(2026, time.November, 30),
			wantAvailable: 2400,
			wantCounted:   3600,
			wantRemaining: -1200,
			wantOver:      1200,
			wantBurnBP:    15000,
			wantPace:      PaceOver,
			wantStatus:    StatusOver,
		},
		{
			name: "time already invoiced on a change order does not burn the retainer",
			entries: append(
				spread("Meridian Foods", november(), 3, 2400, "account management", "Retained work"),
				func() Entry { e := log(20, 480, "", "Extra campaign, signed off"); e.Billed = true; return e }(),
				func() Entry { e := log(21, 120, "", "Extra campaign, signed off"); e.Billed = true; return e }(),
			),
			asOf:          NewDate(2026, time.November, 30),
			wantAvailable: 2400,
			wantCounted:   2400,
			wantRemaining: 0,
			wantBurnBP:    10000,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name: "a month the retainer did not cover is inactive",
			mutate: func(r *Retainer) {
				r.StartsOn = NewDate(2026, time.December, 1)
			},
			asOf:       NewDate(2026, time.November, 15),
			wantPace:   PaceOnTrack,
			wantStatus: StatusInactive,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := hoursRetainer()
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			reg := registerWith(t, r, tc.entries...)
			got, err := reg.BurnFor("Meridian Foods", november(), tc.asOf)
			if err != nil {
				t.Fatalf("BurnFor: %v", err)
			}
			if got.AvailableMinutes != tc.wantAvailable {
				t.Errorf("AvailableMinutes = %d, want %d", got.AvailableMinutes, tc.wantAvailable)
			}
			if got.CountedMinutes != tc.wantCounted {
				t.Errorf("CountedMinutes = %d, want %d", got.CountedMinutes, tc.wantCounted)
			}
			if got.RemainingMinutes != tc.wantRemaining {
				t.Errorf("RemainingMinutes = %d, want %d", got.RemainingMinutes, tc.wantRemaining)
			}
			if got.OverMinutes != tc.wantOver {
				t.Errorf("OverMinutes = %d, want %d", got.OverMinutes, tc.wantOver)
			}
			if got.BurnBP != tc.wantBurnBP {
				t.Errorf("BurnBP = %d, want %d", got.BurnBP, tc.wantBurnBP)
			}
			if got.Pace != tc.wantPace {
				t.Errorf("Pace = %q, want %q", got.Pace, tc.wantPace)
			}
			if got.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if got.Headline == "" {
				t.Error("a burn with no headline tells nobody anything")
			}
		})
	}
}

func TestBurnProjection(t *testing.T) {
	// The whole point of the tool: a retainer that is fine today and will not
	// be on the 30th.
	cases := []struct {
		name          string
		minutes       int
		asOf          Date
		wantElapsed   int
		wantProjected int
		wantPace      Pace
		wantStatus    Status
	}{
		{
			name:          "a quarter burned on the tenth finishes inside",
			minutes:       600,
			asOf:          NewDate(2026, time.November, 10),
			wantElapsed:   10,
			wantProjected: 1800,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name:          "half burned on the tenth is on pace to blow through",
			minutes:       1200,
			asOf:          NewDate(2026, time.November, 10),
			wantElapsed:   10,
			wantProjected: 3600,
			wantPace:      PaceAhead,
			wantStatus:    StatusWatch,
		},
		{
			name:          "on the first day a day's work projects to a month of it",
			minutes:       120,
			asOf:          NewDate(2026, time.November, 1),
			wantElapsed:   1,
			wantProjected: 3600,
			wantPace:      PaceAhead,
			wantStatus:    StatusWatch,
		},
		{
			name:          "a closed month projects to what happened",
			minutes:       1200,
			asOf:          NewDate(2026, time.December, 5),
			wantElapsed:   30,
			wantProjected: 1200,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
		{
			name:          "a month that has not started yet projects to nothing",
			minutes:       0,
			asOf:          NewDate(2026, time.October, 20),
			wantElapsed:   0,
			wantProjected: 0,
			wantPace:      PaceOnTrack,
			wantStatus:    StatusClear,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var entries []Entry
			if tc.minutes > 0 {
				entries = append(entries, log(1, tc.minutes, "account management", "Work"))
			}
			reg := registerWith(t, hoursRetainer(), entries...)
			got, err := reg.BurnFor("Meridian Foods", november(), tc.asOf)
			if err != nil {
				t.Fatalf("BurnFor: %v", err)
			}
			if got.ElapsedDays != tc.wantElapsed {
				t.Errorf("ElapsedDays = %d, want %d", got.ElapsedDays, tc.wantElapsed)
			}
			if got.ProjectedMinutes != tc.wantProjected {
				t.Errorf("ProjectedMinutes = %d, want %d", got.ProjectedMinutes, tc.wantProjected)
			}
			if got.Pace != tc.wantPace {
				t.Errorf("Pace = %q, want %q", got.Pace, tc.wantPace)
			}
			if got.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tc.wantStatus)
			}
		})
	}
}

func TestProjectionCountsOnlyTheDaysTheRetainerWasLive(t *testing.T) {
	// A retainer that starts on the 16th is two days old on the 17th. A
	// projection that divided by seventeen would say everything is fine.
	r := hoursRetainer()
	r.StartsOn = NewDate(2026, time.November, 16)
	r.ProRatePartialPeriods = true
	reg := registerWith(t, r, log(16, 300, "account management", "Kick-off"))

	got, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 17))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if got.ElapsedDays != 2 {
		t.Fatalf("ElapsedDays = %d, want 2", got.ElapsedDays)
	}
	if got.AvailableMinutes != 1200 {
		t.Fatalf("AvailableMinutes = %d, want 1200", got.AvailableMinutes)
	}
	// 300 minutes in 2 of 15 days projects to 2250.
	if got.ProjectedMinutes != 2250 {
		t.Fatalf("ProjectedMinutes = %d, want 2250", got.ProjectedMinutes)
	}
	if got.Pace != PaceAhead {
		t.Fatalf("Pace = %q, want ahead", got.Pace)
	}
}

func TestRollover(t *testing.T) {
	// A retainer running from September, 40 hours a month, with 10 hours used
	// in September and 20 in October.
	entries := []Entry{
		{Client: "Meridian Foods", On: NewDate(2026, time.September, 10), Minutes: 600,
			ScopeRef: "account management", Task: "September work"},
		{Client: "Meridian Foods", On: NewDate(2026, time.October, 10), Minutes: 480,
			ScopeRef: "account management", Task: "October work"},
		{Client: "Meridian Foods", On: NewDate(2026, time.October, 11), Minutes: 720,
			ScopeRef: "account management", Task: "October work"},
	}

	cases := []struct {
		name        string
		rollover    bool
		cap         int
		wantCarryIn int
		wantAvail   int
		wantCapped  bool
	}{
		{
			name:        "no rollover means every month starts fresh",
			rollover:    false,
			wantCarryIn: 0,
			wantAvail:   2400,
		},
		{
			name:        "uncapped rollover accumulates both months",
			rollover:    true,
			wantCarryIn: 1800 + 1200, // 30h unused in September, 20h in October
			wantAvail:   2400 + 3000,
		},
		{
			name:        "a cap forfeits the excess on the way through",
			rollover:    true,
			cap:         600, // 10 hours
			wantCarryIn: 600,
			wantAvail:   3000,
			wantCapped:  true,
		},
		{
			name:        "a cap of one month's allowance is the use-it-or-lose-it shape",
			rollover:    true,
			cap:         2400,
			wantCarryIn: 2400,
			wantAvail:   4800,
			wantCapped:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := hoursRetainer()
			r.StartsOn = NewDate(2026, time.September, 1)
			r.Rollover = tc.rollover
			r.RolloverCapMinutes = tc.cap
			reg := registerWith(t, r, entries...)

			got, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 15))
			if err != nil {
				t.Fatalf("BurnFor: %v", err)
			}
			if got.CarryInMinutes != tc.wantCarryIn {
				t.Errorf("CarryInMinutes = %d, want %d", got.CarryInMinutes, tc.wantCarryIn)
			}
			if got.AvailableMinutes != tc.wantAvail {
				t.Errorf("AvailableMinutes = %d, want %d", got.AvailableMinutes, tc.wantAvail)
			}
			if got.CarryInCapped != tc.wantCapped {
				t.Errorf("CarryInCapped = %v, want %v", got.CarryInCapped, tc.wantCapped)
			}
		})
	}
}

func TestAnOverBurnDoesNotCarryForwardAsADebt(t *testing.T) {
	// October went 10 hours over. November starts at its own 40, not at 30:
	// an overage is settled with a change order, not out of next month.
	r := hoursRetainer()
	r.StartsOn = NewDate(2026, time.October, 1)
	r.Rollover = true
	reg := registerWith(t, r,
		spread("Meridian Foods", Period{Year: 2026, Month: time.October}, 5, 3000,
			"account management", "A bad October")...)

	got, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 15))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if got.CarryInMinutes != 0 {
		t.Fatalf("CarryInMinutes = %d, want 0", got.CarryInMinutes)
	}
	if got.AvailableMinutes != 2400 {
		t.Fatalf("AvailableMinutes = %d, want 2400", got.AvailableMinutes)
	}
}

func TestRolloverCarriesAProRatedFirstMonth(t *testing.T) {
	r := hoursRetainer()
	r.StartsOn = NewDate(2026, time.October, 17) // 15 of 31 days
	r.ProRatePartialPeriods = true
	r.Rollover = true
	reg := registerWith(t, r)

	got, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 1))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	// 2400 * 15 / 31 = 1161.29 -> 1161 rounded half-up, all of it unused.
	if got.CarryInMinutes != 1161 {
		t.Fatalf("CarryInMinutes = %d, want 1161", got.CarryInMinutes)
	}
}

func TestBurnForAFeeRetainerReadsInMoney(t *testing.T) {
	r := Retainer{
		Client:        "Bayani Logistics",
		Currency:      PHP,
		Basis:         Fee,
		RatePerHour:   150000,
		ContractedFee: 6000000,
		StartsOn:      NewDate(2026, time.January, 1),
		Scope:         []ScopeItem{{Label: "Monthly report"}},
	}
	reg := New()
	if _, err := reg.PutRetainer(r); err != nil {
		t.Fatalf("PutRetainer: %v", err)
	}
	if _, err := reg.PutEntry(Entry{
		Client: "Bayani Logistics", On: NewDate(2026, time.November, 5), Minutes: 1200,
		ScopeRef: "monthly report", Task: "Report",
	}); err != nil {
		t.Fatalf("PutEntry: %v", err)
	}

	got, err := reg.BurnFor("Bayani Logistics", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if got.AvailableValue != 6000000 {
		t.Errorf("AvailableValue = %s, want 60000.00", got.AvailableValue)
	}
	if got.CountedValue != 3000000 {
		t.Errorf("CountedValue = %s, want 30000.00", got.CountedValue)
	}
	if got.RemainingValue != 3000000 {
		t.Errorf("RemainingValue = %s, want 30000.00", got.RemainingValue)
	}
	if got.BurnBP != 5000 {
		t.Errorf("BurnBP = %d, want 5000", got.BurnBP)
	}
	if got.AvailableMinutes != 2400 {
		t.Errorf("AvailableMinutes = %d, want 2400", got.AvailableMinutes)
	}
}

func TestBoardPutsTheWorstFirst(t *testing.T) {
	reg := New()
	add := func(client string, minutes int) {
		t.Helper()
		r := hoursRetainer()
		r.Client = client
		if _, err := reg.PutRetainer(r); err != nil {
			t.Fatalf("PutRetainer %s: %v", client, err)
		}
		for _, e := range spread(client, november(), 5, minutes, "account management", "Work") {
			if _, err := reg.PutEntry(e); err != nil {
				t.Fatalf("PutEntry %s: %v", client, err)
			}
		}
	}
	add("Aaa Quiet", 240)    // 10%
	add("Bbb Over", 3000)    // 125%
	add("Ccc Busy", 2000)    // 83%
	add("Ddd Exactly", 2400) // 100%, closed month so on track

	rows, err := reg.Board(november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want 4", len(rows))
	}
	want := []string{"Bbb Over", "Ddd Exactly", "Ccc Busy", "Aaa Quiet"}
	for i, client := range want {
		if rows[i].Client != client {
			t.Errorf("row %d = %s, want %s", i, rows[i].Client, client)
		}
	}

	totals := Summarise(november(), rows)
	if totals.Clients != 4 || totals.Over != 1 {
		t.Errorf("totals = %+v", totals)
	}
	if totals.CountedMinutes != 240+3000+2000+2400 {
		t.Errorf("CountedMinutes = %d", totals.CountedMinutes)
	}
	if totals.AvailableMinutes != 4*2400 {
		t.Errorf("AvailableMinutes = %d", totals.AvailableMinutes)
	}
}

func TestLedgerShowsTheChain(t *testing.T) {
	r := hoursRetainer()
	r.StartsOn = NewDate(2026, time.September, 1)
	r.Rollover = true
	r.RolloverCapMinutes = 1200
	entries := []Entry{{Client: "Meridian Foods", On: NewDate(2026, time.September, 5), Minutes: 600,
		ScopeRef: "account management", Task: "September"}}
	entries = append(entries, spread("Meridian Foods", Period{Year: 2026, Month: time.October}, 5, 3000,
		"account management", "October")...)
	reg := registerWith(t, r, entries...)

	rows, err := reg.Ledger("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want September, October, November", len(rows))
	}
	if rows[0].CarryInMinutes != 0 || rows[0].CarryOutMinutes != 1200 || !rows[0].CarryOutCapped {
		t.Errorf("September = %+v; want nothing in, the 20h cap out", rows[0])
	}
	if rows[1].CarryInMinutes != 1200 || rows[1].OverMinutes != 0 {
		t.Errorf("October = %+v; want 20h in and 60h used against 60h available", rows[1])
	}
	if rows[1].CarryOutMinutes != 600 {
		t.Errorf("October carried out %d, want 600", rows[1].CarryOutMinutes)
	}
	if rows[2].CarryInMinutes != 600 || rows[2].AvailableMinutes != 3000 {
		t.Errorf("November = %+v; want 10h in on top of 40h", rows[2])
	}
}

func TestBurnForRefusesAClientWithNoRetainer(t *testing.T) {
	reg := New()
	if _, err := reg.BurnFor("Nobody", november(), Today()); err == nil {
		t.Fatal("a client with no agreement cannot have a burn figure")
	}
}

func TestCarryChainIsCappedAtAReasonableHistory(t *testing.T) {
	// A start date typed as 1026 used to be able to spin the chain. It is
	// clamped instead, and the figures still come out.
	r := hoursRetainer()
	r.StartsOn = NewDate(1926, time.January, 1)
	r.Rollover = true
	reg := registerWith(t, r)

	got, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 15))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if got.CarryInMinutes != maxChainMonths*2400 {
		t.Fatalf("CarryInMinutes = %d, want %d months of allowance", got.CarryInMinutes, maxChainMonths)
	}
}
