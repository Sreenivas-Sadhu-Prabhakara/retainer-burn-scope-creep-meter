package retainer

import (
	"strings"
	"testing"
	"time"
)

func TestRetainerValidate(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *Retainer)
		want   string // a fragment of the error, or empty for valid
	}{
		{name: "the ordinary case"},
		{name: "no client", mutate: func(r *Retainer) { r.Client = "  " }, want: "client name"},
		{name: "a currency the tool does not handle",
			mutate: func(r *Retainer) { r.Currency = "USD" }, want: "not a currency"},
		{name: "no allowance on an hours retainer",
			mutate: func(r *Retainer) { r.ContractedMinutes = 0 }, want: "monthly allowance above zero"},
		{name: "a fee retainer with no rate",
			mutate: func(r *Retainer) { r.Basis = Fee; r.ContractedFee = 5000000; r.RatePerHour = 0 },
			want:   "charge-out rate"},
		{name: "a fee retainer with no fee",
			mutate: func(r *Retainer) { r.Basis = Fee; r.ContractedFee = 0 }, want: "monthly fee above zero"},
		{name: "a negative rate",
			mutate: func(r *Retainer) { r.RatePerHour = -1 }, want: "cannot be negative"},
		{name: "ending before it starts",
			mutate: func(r *Retainer) { r.EndsOn = NewDate(2025, time.December, 1) }, want: "before it starts"},
		{name: "a scope allowance larger than the retainer",
			mutate: func(r *Retainer) {
				r.Scope = []ScopeItem{{Label: "Everything", AllowanceMinutes: 50 * 60}}
			}, want: "more than the whole monthly retainer"},
		{name: "two scope items with the same name",
			mutate: func(r *Retainer) {
				r.Scope = []ScopeItem{{Label: "Reports"}, {Label: "reports"}}
			}, want: "different names"},
		{name: "a scope item with no label",
			mutate: func(r *Retainer) { r.Scope = []ScopeItem{{Label: " "}} }, want: "no label"},
		{name: "a watch threshold above the flag threshold",
			mutate: func(r *Retainer) { r.WatchSharePct = 30; r.FlagSharePct = 10 },
			want:   "at or below"},
		{name: "a threshold over a hundred per cent",
			mutate: func(r *Retainer) { r.FlagSharePct = 150 }, want: "between 0 and 100"},
		{name: "a negative rollover cap",
			mutate: func(r *Retainer) { r.RolloverCapMinutes = -60 }, want: "cannot be negative"},
		{name: "a fee that buys no time at all",
			mutate: func(r *Retainer) {
				r.Basis = Fee
				r.ContractedFee = 100     // ₹1
				r.RatePerHour = 100000000 // ₹1,000,000 an hour
			}, want: "buys no time at all"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := hoursRetainer()
			r.Scope = append([]ScopeItem{}, r.Scope...)
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			r.Normalise()
			err := r.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("wanted an error about %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestEntryValidate(t *testing.T) {
	good := Entry{Client: "Meridian Foods", On: NewDate(2026, time.November, 3), Minutes: 90, Task: "Report"}
	if err := good.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(e *Entry)
		want   string
	}{
		{name: "no client", mutate: func(e *Entry) { e.Client = "" }, want: "needs a client"},
		{name: "no date", mutate: func(e *Entry) { e.On = Date{} }, want: "the day the work was done"},
		{name: "no time", mutate: func(e *Entry) { e.Minutes = 0 }, want: "duration above zero"},
		{name: "negative time", mutate: func(e *Entry) { e.Minutes = -30 }, want: "duration above zero"},
		{name: "more than a day", mutate: func(e *Entry) { e.Minutes = 25 * 60 }, want: "more than a day"},
		{name: "no task", mutate: func(e *Entry) { e.Task = "   " }, want: "a few words on what was done"},
		{name: "a year nobody means", mutate: func(e *Entry) { e.On = NewDate(226, time.November, 3) },
			want: "not a date this tool will work on"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := good
			tc.mutate(&e)
			err := e.Validate()
			if err == nil {
				t.Fatalf("wanted an error about %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestPutEntryRefusesAClientWithNoAgreement(t *testing.T) {
	reg := New()
	_, err := reg.PutEntry(Entry{
		Client: "Someone Else", On: NewDate(2026, time.November, 3), Minutes: 60, Task: "Work",
	})
	if err == nil {
		t.Fatal("hours against a client with no agreement would be counted by nothing")
	}
	if !strings.Contains(err.Error(), "add the agreement first") {
		t.Fatalf("error = %q", err)
	}
}

func TestPutEntryRefusesAScopeItemThatIsNotInTheAgreement(t *testing.T) {
	reg := registerWith(t, hoursRetainer())
	_, err := reg.PutEntry(Entry{
		Client: "Meridian Foods", On: NewDate(2026, time.November, 3), Minutes: 60,
		ScopeRef: "Something we never agreed", Task: "Work",
	})
	if err == nil {
		t.Fatal("a scope item that is not on the retainer has to be refused, or creep hides inside a typo")
	}
	if !strings.Contains(err.Error(), "leave the scope blank") {
		t.Fatalf("error = %q", err)
	}
}

func TestPutEntryMatchesAScopeItemByLabel(t *testing.T) {
	reg := registerWith(t, hoursRetainer())
	saved, err := reg.PutEntry(Entry{
		Client: "meridian foods", On: NewDate(2026, time.November, 3), Minutes: 60,
		ScopeRef: "Monthly SEO Report", Task: "Report",
	})
	if err != nil {
		t.Fatalf("PutEntry: %v", err)
	}
	if saved.ScopeRef != "monthly seo report" {
		t.Errorf("ScopeRef = %q, want the folded reference", saved.ScopeRef)
	}
	if saved.Client != "Meridian Foods" {
		t.Errorf("Client = %q, want the retainer's own spelling", saved.Client)
	}
	if saved.ID == "" {
		t.Error("a saved entry needs an id so it can be edited or deleted")
	}
}

func TestPutEntryReplacesByID(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(3, 60, "account management", "A call"))
	first := reg.Entries[0]

	first.Minutes = 90
	saved, err := reg.PutEntry(first)
	if err != nil {
		t.Fatalf("PutEntry: %v", err)
	}
	if saved.ID != first.ID {
		t.Errorf("the id changed on an edit")
	}
	if len(reg.Entries) != 1 {
		t.Fatalf("an edit added a line: %d entries", len(reg.Entries))
	}
	if reg.Entries[0].Minutes != 90 {
		t.Errorf("Minutes = %d, want 90", reg.Entries[0].Minutes)
	}

	first.ID = "e999"
	if _, err := reg.PutEntry(first); err == nil {
		t.Error("editing a line that does not exist should fail rather than create one")
	}
}

func TestRemoveRetainerTakesItsWorkLogWithIt(t *testing.T) {
	reg := registerWith(t, hoursRetainer(),
		log(3, 60, "account management", "A call"),
		log(4, 60, "account management", "Another call"),
	)
	other := hoursRetainer()
	other.Client = "Other Client"
	if _, err := reg.PutRetainer(other); err != nil {
		t.Fatalf("PutRetainer: %v", err)
	}
	if _, err := reg.PutEntry(Entry{
		Client: "Other Client", On: NewDate(2026, time.November, 5), Minutes: 60,
		ScopeRef: "account management", Task: "Work",
	}); err != nil {
		t.Fatalf("PutEntry: %v", err)
	}

	removed, ok := reg.RemoveRetainer("Meridian Foods")
	if !ok || removed != 2 {
		t.Fatalf("RemoveRetainer = %d, %v; want 2 entries removed", removed, ok)
	}
	if len(reg.Retainers) != 1 || len(reg.Entries) != 1 {
		t.Fatalf("register = %d retainers, %d entries", len(reg.Retainers), len(reg.Entries))
	}
	if reg.Entries[0].Client != "Other Client" {
		t.Errorf("the wrong work log survived: %+v", reg.Entries[0])
	}
	if _, ok := reg.RemoveRetainer("Nobody"); ok {
		t.Error("removing a client who is not there should say so")
	}
}

func TestRemoveEntry(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(3, 60, "account management", "A call"))
	id := reg.Entries[0].ID
	if !reg.RemoveEntry(id) {
		t.Fatal("RemoveEntry should have found the line")
	}
	if len(reg.Entries) != 0 {
		t.Fatal("the line is still there")
	}
	if reg.RemoveEntry(id) {
		t.Fatal("removing the same line twice should say no")
	}
}

func TestNormaliseSortsAndFillsIn(t *testing.T) {
	reg := New()
	reg.Retainers = []Retainer{{Client: "Zeta", ContractedMinutes: 600}, {Client: "Alpha", ContractedMinutes: 600}}
	reg.Entries = []Entry{
		{Client: "Zeta", On: NewDate(2026, time.November, 20), Minutes: 60, Task: "Later"},
		{Client: "Zeta", On: NewDate(2026, time.November, 2), Minutes: 60, Task: "Earlier"},
	}
	reg.Normalise()

	if reg.Retainers[0].Client != "Alpha" {
		t.Errorf("retainers are not in order: %v", reg.Clients())
	}
	if reg.Retainers[0].Currency != INR || reg.Retainers[0].Basis != Hours {
		t.Errorf("defaults were not filled in: %+v", reg.Retainers[0])
	}
	if reg.Retainers[0].WatchSharePct != DefaultWatchSharePct {
		t.Errorf("the creep thresholds were not defaulted: %+v", reg.Retainers[0])
	}
	if reg.Entries[0].Task != "Earlier" {
		t.Errorf("the work log is not in date order: %+v", reg.Entries)
	}
	if reg.Entries[0].ID == "" || reg.Entries[0].ID == reg.Entries[1].ID {
		t.Errorf("entries did not get distinct ids: %+v", reg.Entries)
	}
}

func TestFullPeriodMinutesAndValue(t *testing.T) {
	hours := hoursRetainer()
	minutes, err := hours.FullPeriodMinutes()
	if err != nil || minutes != 2400 {
		t.Fatalf("FullPeriodMinutes = %d, %v", minutes, err)
	}
	if got := hours.FullPeriodValue(); got != 10000000 {
		t.Errorf("FullPeriodValue = %s, want 100000.00", got)
	}

	fee := Retainer{Basis: Fee, RatePerHour: 150000, ContractedFee: 6000000, Currency: PHP, Client: "X"}
	minutes, err = fee.FullPeriodMinutes()
	if err != nil || minutes != 2400 {
		t.Fatalf("FullPeriodMinutes = %d, %v", minutes, err)
	}
	if got := fee.FullPeriodValue(); got != 6000000 {
		t.Errorf("FullPeriodValue = %s, want 60000.00", got)
	}
}

func TestEffectiveChangeOrderRateFallsBackToTheRetainerRate(t *testing.T) {
	r := hoursRetainer()
	if got := r.EffectiveChangeOrderRate(); got != 350000 {
		t.Errorf("EffectiveChangeOrderRate = %s, want 3500.00", got)
	}
	r.ChangeOrderRatePerHour = 0
	if got := r.EffectiveChangeOrderRate(); got != r.RatePerHour {
		t.Errorf("EffectiveChangeOrderRate = %s, want the retainer rate", got)
	}
}
