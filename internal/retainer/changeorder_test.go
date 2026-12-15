package retainer

import (
	"strings"
	"testing"
	"time"
)

func TestChangeOrderIsNotNeededWhenNothingCrept(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(3, 480, "monthly seo report", "Report"))
	co, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if co.Needed {
		t.Error("nothing crept and the retainer held; no change order is needed")
	}
	if co.TotalMinutes != 0 || co.TotalValue != 0 {
		t.Errorf("totals = %d, %s", co.TotalMinutes, co.TotalValue)
	}
	if !strings.Contains(co.Text, "No change order is needed") {
		t.Errorf("draft = %q", co.Text)
	}
}

func TestChangeOrderForAnOverBurnOnAgreedWorkIsAboutTheRetainerSize(t *testing.T) {
	entries := spread("Meridian Foods", november(), 1, 2760, "account management", "Agreed work")
	reg := registerWith(t, hoursRetainer(), entries...)

	co, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if co.Needed {
		t.Error("work the agreement covers is not a change order, however much of it there was")
	}
	if co.RetainerOverMinutes != 360 {
		t.Errorf("RetainerOverMinutes = %d, want 360", co.RetainerOverMinutes)
	}
	if !strings.Contains(co.Reason, "size of the retainer") {
		t.Errorf("reason = %q", co.Reason)
	}
}

func TestChangeOrderPricesTheCreep(t *testing.T) {
	reg := registerWith(t, hoursRetainer(),
		log(3, 480, "monthly seo report", "Report"),
		log(8, 300, "", "Landing page rebuild"),
		log(9, 120, "monthly seo report", "A second report"),
	)
	co, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if !co.Needed {
		t.Fatalf("7h out of scope on a 40h retainer should be raised: %s", co.Reason)
	}
	if co.TotalMinutes != 420 {
		t.Fatalf("TotalMinutes = %d, want 420", co.TotalMinutes)
	}
	// 7 hours at ₹3,500 an hour.
	if co.TotalValue != 2450000 {
		t.Fatalf("TotalValue = %s, want 24500.00", co.TotalValue)
	}
	if len(co.Lines) != 2 {
		t.Fatalf("got %d lines, want the unscoped rebuild and the over-allowance report", len(co.Lines))
	}
	if co.Lines[0].Kind != "unscoped" || co.Lines[1].Kind != "over-allowance" {
		t.Errorf("lines = %+v", co.Lines)
	}
	// The lines have to add up to the total, or the client will add them up
	// and find out.
	var sum Money
	for _, line := range co.Lines {
		sum += line.Value
	}
	if sum != co.TotalValue {
		t.Errorf("lines sum to %s but the total says %s", sum, co.TotalValue)
	}

	for _, want := range []string{
		"Meridian Foods", "November 2026", "Landing page rebuild",
		"5h", "2h", "24500.00", "3500.00",
	} {
		if !strings.Contains(co.Text, want) {
			t.Errorf("the draft does not mention %q:\n%s", want, co.Text)
		}
	}
}

func TestChangeOrderRateOverride(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(8, 600, "", "Extra work"))

	atCard, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if atCard.TotalValue != 3500000 { // 10h at ₹3,500
		t.Fatalf("TotalValue = %s, want 35000.00", atCard.TotalValue)
	}

	agreed, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 200000)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if agreed.TotalValue != 2000000 { // 10h at the ₹2,000 agreed on the call
		t.Fatalf("TotalValue = %s, want 20000.00", agreed.TotalValue)
	}
	if agreed.RatePerHour != 200000 {
		t.Errorf("RatePerHour = %s", agreed.RatePerHour)
	}
	if !strings.Contains(agreed.Text, "2000.00") {
		t.Errorf("the draft does not quote the rate it was priced at:\n%s", agreed.Text)
	}

	if _, err := reg.ChangeOrderFor("Meridian Foods", november(), Today(), -1); err == nil {
		t.Error("a negative rate should be refused")
	}
}

func TestChangeOrderNamesTheRolloverItWasMeasuredAgainst(t *testing.T) {
	r := hoursRetainer()
	r.StartsOn = NewDate(2026, time.October, 1)
	r.Rollover = true
	reg := registerWith(t, r, log(8, 600, "", "Extra work"))

	co, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if !strings.Contains(co.Text, "carried over from the previous month") {
		t.Errorf("a client shown a burn figure that includes a rollover has to be told:\n%s", co.Text)
	}
}

func TestChangeOrderForAFeeRetainerQuotesTheFee(t *testing.T) {
	r := Retainer{
		Client: "Bayani Logistics", Currency: PHP, Basis: Fee,
		RatePerHour: 150000, ContractedFee: 6000000,
		StartsOn: NewDate(2026, time.January, 1),
		Scope:    []ScopeItem{{Label: "Monthly report"}},
	}
	reg := New()
	reg.Agency = "Tanglaw Studio"
	if _, err := reg.PutRetainer(r); err != nil {
		t.Fatalf("PutRetainer: %v", err)
	}
	if _, err := reg.PutEntry(Entry{
		Client: "Bayani Logistics", On: NewDate(2026, time.November, 8), Minutes: 480,
		Task: "Trade show stand", ScopeRef: "",
	}); err != nil {
		t.Fatalf("PutEntry: %v", err)
	}

	co, err := reg.ChangeOrderFor("Bayani Logistics", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if !strings.Contains(co.Text, "\u20b160000.00") {
		t.Errorf("the draft does not quote the retainer fee:\n%s", co.Text)
	}
	if !strings.Contains(co.Text, "Tanglaw Studio") {
		t.Errorf("the draft is unsigned:\n%s", co.Text)
	}
	// 8 hours at ₱1,500 (no separate change-order rate was set).
	if co.TotalValue != 1200000 {
		t.Errorf("TotalValue = %s, want 12000.00", co.TotalValue)
	}
}

func TestChangeOrderSaysWhenTheRetainerStillHasRoom(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(8, 480, "", "A second brand's social"))
	co, err := reg.ChangeOrderFor("Meridian Foods", november(), NewDate(2026, time.November, 30), 0)
	if err != nil {
		t.Fatalf("ChangeOrderFor: %v", err)
	}
	if !strings.Contains(co.Text, "this is about scope, not hours") {
		t.Errorf("draft:\n%s", co.Text)
	}
}

func TestChangeOrderForAnUnknownClient(t *testing.T) {
	reg := New()
	if _, err := reg.ChangeOrderFor("Nobody", november(), Today(), 0); err == nil {
		t.Fatal("a client with no agreement cannot have a change order")
	}
}
