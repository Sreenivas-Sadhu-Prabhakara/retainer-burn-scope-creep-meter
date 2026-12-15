package retainer

import (
	"testing"
	"time"
)

func TestPeriodBounds(t *testing.T) {
	cases := []struct {
		name  string
		in    Period
		start string
		end   string
		days  int
	}{
		{name: "january", in: Period{2026, time.January}, start: "2026-01-01", end: "2026-01-31", days: 31},
		{name: "february in a common year", in: Period{2026, time.February}, start: "2026-02-01", end: "2026-02-28", days: 28},
		{name: "february in a leap year", in: Period{2028, time.February}, start: "2028-02-01", end: "2028-02-29", days: 29},
		{name: "april", in: Period{2026, time.April}, start: "2026-04-01", end: "2026-04-30", days: 30},
		{name: "december", in: Period{2026, time.December}, start: "2026-12-01", end: "2026-12-31", days: 31},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.Start().String(); got != tc.start {
				t.Errorf("Start() = %s, want %s", got, tc.start)
			}
			if got := tc.in.End().String(); got != tc.end {
				t.Errorf("End() = %s, want %s", got, tc.end)
			}
			if got := tc.in.Days(); got != tc.days {
				t.Errorf("Days() = %d, want %d", got, tc.days)
			}
		})
	}
}

func TestPeriodStepsAcrossTheYearBoundary(t *testing.T) {
	december := Period{2026, time.December}
	if got := december.Next(); got != (Period{2027, time.January}) {
		t.Fatalf("Next() = %s, want 2027-01", got)
	}
	january := Period{2027, time.January}
	if got := january.Prev(); got != december {
		t.Fatalf("Prev() = %s, want 2026-12", got)
	}
	if got := december.MonthsUntil(Period{Year: 2027, Month: time.March}); got != 3 {
		t.Fatalf("MonthsUntil = %d, want 3", got)
	}
	march := Period{Year: 2027, Month: time.March}
	if got := march.MonthsUntil(december); got != -3 {
		t.Fatalf("MonthsUntil backwards = %d, want -3", got)
	}
}

func TestParsePeriod(t *testing.T) {
	cases := []struct {
		in   string
		want Period
		bad  bool
	}{
		{in: "2026-11", want: Period{2026, time.November}},
		{in: " 2026-01 ", want: Period{2026, time.January}},
		{in: "2026-11-23", want: Period{2026, time.November}},
		{in: "", want: Period{}},
		{in: "2026-13", bad: true},
		{in: "2026", bad: true},
		{in: "November", bad: true},
		{in: "1026-11", bad: true},
	}
	for _, tc := range cases {
		got, err := ParsePeriod(tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("ParsePeriod(%q) = %s, wanted an error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePeriod(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParsePeriod(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestDateArithmetic(t *testing.T) {
	start := NewDate(2026, time.November, 1)
	if got := start.DaysUntil(NewDate(2026, time.November, 30)); got != 29 {
		t.Errorf("DaysUntil = %d, want 29", got)
	}
	if got := start.AddDays(45).String(); got != "2026-12-16" {
		t.Errorf("AddDays(45) = %s, want 2026-12-16", got)
	}
	if got := NewDate(2028, time.February, 28).AddDays(1).String(); got != "2028-02-29" {
		t.Errorf("leap day = %s, want 2028-02-29", got)
	}
	if !start.OnOrAfter(start) || !start.OnOrBefore(start) {
		t.Error("a date is on or after and on or before itself")
	}
}

func TestParseDate(t *testing.T) {
	for _, bad := range []string{"23-11-2026", "2026/11/23", "2026-11-31", "yesterday"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) should have failed", bad)
		}
	}
	got, err := ParseDate("2026-11-23")
	if err != nil {
		t.Fatalf("ParseDate: %v", err)
	}
	if got != NewDate(2026, time.November, 23) {
		t.Fatalf("ParseDate = %s", got)
	}
	blank, err := ParseDate("  ")
	if err != nil || !blank.Zero() {
		t.Fatalf("a blank date should parse to the zero date, got %s %v", blank, err)
	}
}
