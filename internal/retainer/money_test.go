package retainer

import "testing"

func TestParseMoney(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Money
		bad  bool
	}{
		{name: "whole rupees", in: "45000", want: 4500000},
		{name: "with paise", in: "45000.50", want: 4500050},
		{name: "one decimal place is tenths", in: "12.5", want: 1250},
		{name: "indian grouping", in: "1,20,000", want: 12000000},
		{name: "western grouping", in: "120,000.00", want: 12000000},
		{name: "rupee symbol", in: "₹45000", want: 4500000},
		{name: "peso symbol", in: "₱12,500.25", want: 1250025},
		{name: "spaces", in: " 1 500.00 ", want: 150000},
		{name: "blank is nothing", in: "", want: 0},
		{name: "bare point", in: "45.", want: 4500},
		{name: "leading point", in: ".75", want: 75},
		{name: "negative", in: "-250.25", want: -25025},
		{name: "three decimals refused", in: "45000.123", bad: true},
		{name: "not a number", in: "about twelve", bad: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMoney(tc.in)
			if tc.bad {
				if err == nil {
					t.Fatalf("ParseMoney(%q) = %d, wanted an error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMoney(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ParseMoney(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestMoneyString(t *testing.T) {
	cases := []struct {
		in   Money
		want string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{50, "0.50"},
		{4500000, "45000.00"},
		{4500050, "45000.50"},
		{-25025, "-250.25"},
	}
	for _, tc := range cases {
		if got := tc.in.String(); got != tc.want {
			t.Errorf("Money(%d).String() = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValueOfMinutes(t *testing.T) {
	cases := []struct {
		name    string
		rate    Rate
		minutes int
		want    Money
	}{
		{name: "a whole hour is the rate", rate: 250000, minutes: 60, want: 250000},
		{name: "half an hour", rate: 250000, minutes: 30, want: 125000},
		{name: "a quarter of an awkward rate", rate: 100001, minutes: 15, want: 25000},
		{name: "one minute of 2500 an hour", rate: 250000, minutes: 1, want: 4167},
		{name: "halves go up", rate: 100, minutes: 90, want: 150},
		{name: "a half minor unit rounds away from zero", rate: 10, minutes: 3, want: 1},
		{name: "nothing logged is nothing", rate: 250000, minutes: 0, want: 0},
		{name: "no rate is no value", rate: 0, minutes: 600, want: 0},
		{name: "a month of hours", rate: 150000, minutes: 40 * 60, want: 6000000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValueOfMinutes(tc.rate, tc.minutes); got != tc.want {
				t.Fatalf("ValueOfMinutes(%d, %d) = %d, want %d", tc.rate, tc.minutes, got, tc.want)
			}
		})
	}
}

func TestValueOfMinutesNeverLosesALargeMonth(t *testing.T) {
	// A big agency rate over a big month still has to be exact: this is the
	// case a float64 would quietly round.
	const rate Rate = 999999 // 9,999.99 an hour
	got := ValueOfMinutes(rate, 1000*60)
	if want := Money(999999000); got != want {
		t.Fatalf("1000 hours at 9999.99 = %d, want %d", got, want)
	}
}

func TestMinutesForValue(t *testing.T) {
	cases := []struct {
		name  string
		rate  Rate
		value Money
		want  int
		bad   bool
	}{
		{name: "a fee that divides", rate: 250000, value: 5000000, want: 20 * 60},
		{name: "a fee that does not divide truncates", rate: 250000, value: 5000001, want: 20 * 60},
		{name: "small fee", rate: 250000, value: 125000, want: 30},
		{name: "no rate is refused", rate: 0, value: 5000000, bad: true},
		{name: "negative fee is refused", rate: 250000, value: -1, bad: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MinutesForValue(tc.rate, tc.value)
			if tc.bad {
				if err == nil {
					t.Fatalf("MinutesForValue(%d, %d) = %d, wanted an error", tc.rate, tc.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("MinutesForValue: %v", err)
			}
			if got != tc.want {
				t.Fatalf("MinutesForValue(%d, %d) = %d, want %d", tc.rate, tc.value, got, tc.want)
			}
		})
	}
}

func TestParseMinutes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
		bad  bool
	}{
		{name: "bare number is hours", in: "2", want: 120},
		{name: "decimal hours", in: "1.5", want: 90},
		{name: "quarter hour", in: "0.25", want: 15},
		{name: "hours and minutes", in: "1h 30m", want: 90},
		{name: "no space", in: "1h30m", want: 90},
		{name: "hours only", in: "3h", want: 180},
		{name: "minutes only", in: "90m", want: 90},
		{name: "clock form", in: "1:30", want: 90},
		{name: "clock form zero hours", in: "0:45", want: 45},
		{name: "hours with bare minutes", in: "2h15", want: 135},
		{name: "blank is nothing", in: "", want: 0},
		{name: "finer than a minute refused", in: "1.01", bad: true},
		{name: "sixty minutes on the clock refused", in: "1:60", bad: true},
		{name: "negative refused", in: "-1", bad: true},
		{name: "words refused", in: "a while", bad: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMinutes(tc.in)
			if tc.bad {
				if err == nil {
					t.Fatalf("ParseMinutes(%q) = %d, wanted an error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMinutes(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ParseMinutes(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestFormatMinutes(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0m"},
		{45, "45m"},
		{60, "1h"},
		{90, "1h 30m"},
		{2400, "40h"},
		{2401, "40h 1m"},
		{-90, "-1h 30m"},
	}
	for _, tc := range cases {
		if got := FormatMinutes(tc.in); got != tc.want {
			t.Errorf("FormatMinutes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMoneyRoundTripsThroughJSON(t *testing.T) {
	for _, raw := range []string{`4500050`, `"45000.50"`, `"₹45,000.50"`} {
		var m Money
		if err := m.UnmarshalJSON([]byte(raw)); err != nil {
			t.Fatalf("UnmarshalJSON(%s): %v", raw, err)
		}
		if m != 4500050 {
			t.Fatalf("UnmarshalJSON(%s) = %d, want 4500050", raw, m)
		}
		out, err := m.MarshalJSON()
		if err != nil {
			t.Fatalf("MarshalJSON: %v", err)
		}
		if string(out) != "4500050" {
			t.Fatalf("MarshalJSON = %s, want 4500050", out)
		}
	}
}

func TestFormatBP(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0.0%"},
		{10000, "100.0%"},
		{5000, "50.0%"},
		{1234, "12.3%"},
		{1235, "12.4%"},
		{12750, "127.5%"},
	}
	for _, tc := range cases {
		if got := formatBP(tc.in); got != tc.want {
			t.Errorf("formatBP(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
