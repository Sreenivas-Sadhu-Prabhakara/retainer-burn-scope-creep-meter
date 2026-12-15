package retainer

import (
	"strings"
	"testing"
	"time"
)

func TestCreepSignal(t *testing.T) {
	cases := []struct {
		name            string
		mutate          func(r *Retainer)
		entries         []Entry
		wantUnscoped    int
		wantOverAllow   int
		wantCreep       int
		wantShareBP     int
		wantLevel       CreepLevel
		wantOverDriver  bool
		wantChangeValue Money
	}{
		{
			name: "everything against a scope item is clear",
			entries: []Entry{
				log(3, 480, "monthly seo report", "Report"),
				log(5, 600, "social calendar", "Calendar"),
			},
			wantLevel: CreepClear,
		},
		{
			name: "work against no scope item is unscoped creep",
			entries: []Entry{
				log(3, 480, "monthly seo report", "Report"),
				log(8, 300, "", "Rebuild the landing page"),
			},
			wantUnscoped: 300,
			wantCreep:    300,
			wantShareBP:  1250, // 300 of 2400
			wantLevel:    CreepFlag,
			// 5 hours at the ₹3,500 change-order rate
			wantChangeValue: 1750000,
		},
		{
			name: "a bounded scope item past its allowance creeps by the excess",
			entries: []Entry{
				log(3, 480, "monthly seo report", "Report"),
				log(9, 240, "monthly seo report", "A second report they asked for"),
			},
			wantOverAllow:   240,
			wantCreep:       240,
			wantShareBP:     1000,
			wantLevel:       CreepFlag,
			wantChangeValue: 1400000,
		},
		{
			name:      "an unbounded scope item cannot creep however long it takes",
			entries:   spread("Meridian Foods", november(), 3, 1800, "account management", "A great many calls"),
			wantLevel: CreepClear,
		},
		{
			name: "under the watch threshold is clear but counted",
			entries: []Entry{
				log(8, 60, "", "A favour"),
			},
			wantUnscoped:    60,
			wantCreep:       60,
			wantShareBP:     250, // 1h of 40h
			wantLevel:       CreepClear,
			wantChangeValue: 350000,
		},
		{
			name: "at the watch threshold exactly",
			entries: []Entry{
				log(8, 120, "", "A larger favour"),
			},
			wantUnscoped:    120,
			wantCreep:       120,
			wantShareBP:     500,
			wantLevel:       CreepWatch,
			wantChangeValue: 700000,
		},
		{
			name: "both kinds add up",
			entries: []Entry{
				log(3, 600, "monthly seo report", "Report, twice over"),
				log(8, 180, "", "Something nobody sold them"),
			},
			wantUnscoped:    180,
			wantOverAllow:   120,
			wantCreep:       300,
			wantShareBP:     1250,
			wantLevel:       CreepFlag,
			wantChangeValue: 1750000,
		},
		{
			name: "out-of-scope work already invoiced is not creep any more",
			entries: []Entry{
				func() Entry { e := log(8, 600, "", "Signed change order"); e.Billed = true; return e }(),
			},
			wantLevel: CreepClear,
		},
		{
			name: "a loose agreement can set the bar higher",
			mutate: func(r *Retainer) {
				r.WatchSharePct = 20
				r.FlagSharePct = 40
			},
			entries: []Entry{
				log(8, 480, "", "Plenty out of scope"),
			},
			wantUnscoped:    480,
			wantCreep:       480,
			wantShareBP:     2000,
			wantLevel:       CreepWatch,
			wantChangeValue: 2800000,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := hoursRetainer()
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			reg := registerWith(t, r, tc.entries...)
			burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
			if err != nil {
				t.Fatalf("BurnFor: %v", err)
			}
			got := burn.Creep
			if got.UnscopedMinutes != tc.wantUnscoped {
				t.Errorf("UnscopedMinutes = %d, want %d", got.UnscopedMinutes, tc.wantUnscoped)
			}
			if got.OverAllowanceMinutes != tc.wantOverAllow {
				t.Errorf("OverAllowanceMinutes = %d, want %d", got.OverAllowanceMinutes, tc.wantOverAllow)
			}
			if got.CreepMinutes != tc.wantCreep {
				t.Errorf("CreepMinutes = %d, want %d", got.CreepMinutes, tc.wantCreep)
			}
			if got.ShareBP != tc.wantShareBP {
				t.Errorf("ShareBP = %d, want %d", got.ShareBP, tc.wantShareBP)
			}
			if got.Level != tc.wantLevel {
				t.Errorf("Level = %q, want %q", got.Level, tc.wantLevel)
			}
			if got.OverBurnDriver != tc.wantOverDriver {
				t.Errorf("OverBurnDriver = %v, want %v", got.OverBurnDriver, tc.wantOverDriver)
			}
			if got.ChangeOrderValue != tc.wantChangeValue {
				t.Errorf("ChangeOrderValue = %s, want %s", got.ChangeOrderValue, tc.wantChangeValue)
			}
			if got.Verdict == "" {
				t.Error("a creep signal with no verdict says nothing")
			}
		})
	}
}

func TestOutOfScopeWorkIsNamedAsTheCauseOfAnOverBurn(t *testing.T) {
	// 40 hours of agreed work plus 6 hours nobody sold them: the retainer is
	// 6 hours over and the extra work accounts for all of it.
	entries := spread("Meridian Foods", november(), 1, 2400, "account management", "Agreed work")
	entries = append(entries, spread("Meridian Foods", november(), 20, 360, "", "A new microsite")...)

	reg := registerWith(t, hoursRetainer(), entries...)
	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if burn.OverMinutes != 360 {
		t.Fatalf("OverMinutes = %d, want 360", burn.OverMinutes)
	}
	if !burn.Creep.OverBurnDriver {
		t.Fatal("the out-of-scope work covers the whole overage and should be named as its cause")
	}
	if burn.Creep.Level != CreepFlag {
		t.Fatalf("Level = %q, want flag", burn.Creep.Level)
	}
	if !strings.Contains(burn.Creep.Verdict, "would have held") {
		t.Errorf("verdict does not make the point: %q", burn.Creep.Verdict)
	}
}

func TestAnOverBurnOnAgreedWorkAloneIsNotCreep(t *testing.T) {
	// 46 hours, every minute of it against the agreement. The retainer is
	// too small; nobody crept anywhere.
	entries := spread("Meridian Foods", november(), 1, 2760, "account management", "Agreed work")
	reg := registerWith(t, hoursRetainer(), entries...)

	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if burn.OverMinutes != 360 {
		t.Fatalf("OverMinutes = %d, want 360", burn.OverMinutes)
	}
	if burn.Creep.CreepMinutes != 0 {
		t.Fatalf("CreepMinutes = %d, want 0", burn.Creep.CreepMinutes)
	}
	if burn.Creep.OverBurnDriver {
		t.Fatal("nothing crept; the retainer is simply too small")
	}
}

func TestCreepCanFlagWhileTheRetainerStillHasRoom(t *testing.T) {
	// Half the retainer unused and a fifth of it spent on work nobody
	// agreed to. This is the case a burn percentage alone hides.
	reg := registerWith(t, hoursRetainer(),
		log(3, 480, "monthly seo report", "Report"),
		log(8, 480, "", "A second brand's social"),
	)
	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	if burn.OverMinutes != 0 || burn.RemainingMinutes != 1440 {
		t.Fatalf("the retainer should still have room: %+v", burn.RemainingMinutes)
	}
	if burn.Creep.Level != CreepFlag {
		t.Fatalf("Level = %q, want flag", burn.Creep.Level)
	}
	if burn.Status != StatusWatch {
		t.Fatalf("Status = %q, want watch", burn.Status)
	}
}

func TestScopeLinesReportEachInclusion(t *testing.T) {
	reg := registerWith(t, hoursRetainer(),
		log(3, 240, "monthly seo report", "Half the report"),
		log(5, 960, "social calendar", "The calendar, twice"),
	)
	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	lines := burn.Creep.Scope
	if len(lines) != 3 {
		t.Fatalf("got %d scope lines, want 3", len(lines))
	}
	if lines[0].Label != "Monthly SEO report" || lines[0].LoggedMinutes != 240 || lines[0].UsedBP != 5000 {
		t.Errorf("SEO line = %+v", lines[0])
	}
	if lines[1].OverMinutes != 240 || lines[1].UsedBP != 13333 {
		t.Errorf("calendar line = %+v", lines[1])
	}
	if lines[2].Bounded {
		t.Errorf("account management has no allowance and should be unbounded: %+v", lines[2])
	}
}

func TestUnscopedWorkIsGroupedByWhatItWasCalled(t *testing.T) {
	reg := registerWith(t, hoursRetainer(),
		log(3, 120, "", "Landing page rebuild"),
		log(4, 180, "", "landing page rebuild"),
		log(5, 60, "", "Press release"),
	)
	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	lines := burn.Creep.Lines
	if len(lines) != 2 {
		t.Fatalf("got %d creep lines, want 2 (grouped by task)", len(lines))
	}
	if lines[0].Minutes != 300 || lines[0].Label != "Landing page rebuild" {
		t.Errorf("biggest line = %+v, want 5h of landing page rebuild first", lines[0])
	}
	if lines[1].Minutes != 60 {
		t.Errorf("second line = %+v", lines[1])
	}
}

func TestAClientWithNoScopeWrittenDownIsToldSo(t *testing.T) {
	r := hoursRetainer()
	r.Scope = nil
	reg := registerWith(t, r, log(3, 600, "", "Work of some kind"))

	burn, err := reg.BurnFor("Meridian Foods", november(), NewDate(2026, time.November, 30))
	if err != nil {
		t.Fatalf("BurnFor: %v", err)
	}
	// With nothing written down, work cannot be measured against the
	// agreement — but it is still work logged against no scope item, so it
	// is reported as unscoped rather than quietly counted as agreed.
	if burn.Creep.UnscopedMinutes != 600 {
		t.Fatalf("UnscopedMinutes = %d, want 600", burn.Creep.UnscopedMinutes)
	}
}
