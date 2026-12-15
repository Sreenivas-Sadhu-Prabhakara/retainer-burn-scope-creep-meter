package retainer

import (
	"strings"
	"testing"
	"time"
)

func TestReadWorkLogCSV(t *testing.T) {
	in := `date,client,scope,task,minutes,who,billed,note
2026-11-03,Meridian Foods,Monthly SEO report,October report,480,Asha,no,
2026-11-08,Meridian Foods,,Landing page rebuild,300,Rahul,no,they asked on a call
2026-11-09,Meridian Foods,Social calendar,December calendar,1h 30m,Asha,no,
`
	entries, warnings, err := ReadWorkLogCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ReadWorkLogCSV: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	if entries[0].Minutes != 480 || entries[0].ScopeRef != "Monthly SEO report" {
		t.Errorf("first entry = %+v", entries[0])
	}
	if entries[1].ScopeRef != "" {
		t.Errorf("an empty scope column has to stay empty: %+v", entries[1])
	}
	if entries[2].Minutes != 90 {
		t.Errorf("a duration with units = %d, want 90", entries[2].Minutes)
	}
}

func TestReadWorkLogCSVColumnNamesAndOrder(t *testing.T) {
	in := `Account,Day,Hours,Description,Person,Invoiced
Meridian Foods,2026-11-03,1.5,A call,Asha,yes
`
	entries, _, err := ReadWorkLogCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ReadWorkLogCSV: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries", len(entries))
	}
	if entries[0].Minutes != 90 {
		t.Errorf("an hours column of 1.5 = %d minutes, want 90", entries[0].Minutes)
	}
	if !entries[0].Billed {
		t.Error("\"yes\" under invoiced should mean billed")
	}
	if entries[0].Who != "Asha" {
		t.Errorf("Who = %q", entries[0].Who)
	}
}

func TestReadWorkLogCSVWarnsRowByRow(t *testing.T) {
	in := `date,client,scope,task,minutes
2026-11-03,Meridian Foods,,Good line,60

not-a-date,Meridian Foods,,Bad date,60
2026-11-05,,,No client,60
2026-11-06,Meridian Foods,,No time at all,0
2026-11-07,Meridian Foods,,Good line again,120
,,,Total,180
`
	entries, warnings, err := ReadWorkLogCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ReadWorkLogCSV: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want the 2 usable ones", len(entries))
	}
	if len(warnings) != 4 {
		t.Fatalf("got %d warnings, want 4:\n%s", len(warnings), strings.Join(warnings, "\n"))
	}
	for _, want := range []string{"line 4", "line 5", "line 6", "line 8"} {
		found := false
		for _, w := range warnings {
			if strings.HasPrefix(w, want+":") {
				found = true
			}
		}
		if !found {
			t.Errorf("no warning names %s:\n%s", want, strings.Join(warnings, "\n"))
		}
	}
}

func TestReadWorkLogCSVRejectsAFileItCannotUse(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: "empty"},
		{name: "no date column", in: "client,task,minutes\nX,Y,60\n", want: `"date"`},
		{name: "no client column", in: "date,task,minutes\n2026-11-03,Y,60\n", want: `"client"`},
		{name: "no duration column", in: "date,client,task\n2026-11-03,X,Y\n", want: "minutes"},
		{name: "header only", in: "date,client,task,minutes\n", want: "no work log lines"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ReadWorkLogCSV(strings.NewReader(tc.in))
			if err == nil {
				t.Fatalf("wanted an error about %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestWorkLogCSVRoundTrips(t *testing.T) {
	reg := registerWith(t, hoursRetainer(),
		log(3, 480, "monthly seo report", "October report"),
		log(8, 300, "", "Landing page rebuild"),
	)
	reg.Entries[1].Billed = true

	var out strings.Builder
	if err := WriteWorkLogCSV(&out, reg); err != nil {
		t.Fatalf("WriteWorkLogCSV: %v", err)
	}
	// The scope goes out as the label, not the folded reference, because a
	// person reads the file next.
	if !strings.Contains(out.String(), "Monthly SEO report") {
		t.Errorf("export:\n%s", out.String())
	}

	entries, warnings, err := ReadWorkLogCSV(strings.NewReader(out.String()))
	if err != nil {
		t.Fatalf("ReadWorkLogCSV: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings on our own export: %v", warnings)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries back, want 2", len(entries))
	}

	// Put them back on a fresh register and the figures have to match.
	fresh := registerWith(t, hoursRetainer(), entries...)
	before, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	after, err := fresh.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if before.CountedMinutes != after.CountedMinutes || before.Creep.CreepMinutes != after.Creep.CreepMinutes {
		t.Errorf("the figures changed over a round trip: %d/%d then %d/%d",
			before.CountedMinutes, before.Creep.CreepMinutes, after.CountedMinutes, after.Creep.CreepMinutes)
	}
}

func TestWriteBoardCSV(t *testing.T) {
	reg := registerWith(t, hoursRetainer(), log(8, 600, "", "Extra work"))
	rows, err := reg.Board(november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	var out strings.Builder
	if err := WriteBoardCSV(&out, rows); err != nil {
		t.Fatalf("WriteBoardCSV: %v", err)
	}
	text := out.String()
	for _, want := range []string{"client,period,status", "Meridian Foods", "10h", "35000.00", "flag"} {
		if !strings.Contains(text, want) {
			t.Errorf("the board CSV does not contain %q:\n%s", want, text)
		}
	}
}

func TestBareNumbersAreReadInTheirColumnsUnit(t *testing.T) {
	// The same figure under two headings means two different things, and
	// reading it wrong would put an agency's burn out by a factor of sixty.
	minutes := "date,client,task,minutes\n2026-11-03,Meridian Foods,Work,90\n"
	hours := "date,client,task,hours\n2026-11-03,Meridian Foods,Work,90\n"

	a, _, err := ReadWorkLogCSV(strings.NewReader(minutes))
	if err != nil {
		t.Fatalf("minutes: %v", err)
	}
	if a[0].Minutes != 90 {
		t.Errorf("90 under \"minutes\" = %d, want 90", a[0].Minutes)
	}
	b, warnings, err := ReadWorkLogCSV(strings.NewReader(hours))
	if err != nil {
		t.Fatalf("hours: %v", err)
	}
	if len(b) != 0 || len(warnings) != 1 {
		t.Fatalf("90 hours in one day should be refused, got %d entries and %d warnings", len(b), len(warnings))
	}
}
