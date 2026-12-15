package retainer

import (
	"sort"
	"strings"
)

// CreepLevel is how loud the scope-creep signal is.
type CreepLevel string

const (
	// CreepClear is a month where everything logged sits inside the
	// agreement, or close enough that nobody would raise it.
	CreepClear CreepLevel = "clear"
	// CreepWatch is enough out-of-scope work to mention on the next call.
	CreepWatch CreepLevel = "watch"
	// CreepFlag is enough to put a change order in front of the client.
	CreepFlag CreepLevel = "flag"
)

// ScopeLine is one named inclusion of the agreement with the work logged
// against it this month.
type ScopeLine struct {
	Ref              string `json:"ref"`
	Label            string `json:"label"`
	Note             string `json:"note"`
	AllowanceMinutes int    `json:"allowanceMinutes"`
	// Bounded says the item carries an allowance. An unbounded item is a
	// named inclusion with no ceiling: work on it is in scope however long
	// it takes, and it cannot creep.
	Bounded       bool `json:"bounded"`
	LoggedMinutes int  `json:"loggedMinutes"`
	BilledMinutes int  `json:"billedMinutes"`
	OverMinutes   int  `json:"overMinutes"`
	UsedBP        int  `json:"usedBP"`
	Entries       int  `json:"entries"`
}

// CreepLine is one lump of work that is outside the agreement: either work
// logged against no scope item at all, grouped by the task it was logged
// under, or the part of a bounded scope item that went past its allowance.
type CreepLine struct {
	Label   string `json:"label"`
	Kind    string `json:"kind"` // "unscoped" or "over-allowance"
	Minutes int    `json:"minutes"`
	Value   Money  `json:"value"`
	Detail  string `json:"detail"`
}

// CreepSignal is the scope-creep reading for one client-month.
//
// It is derived from the work log against the scope items and from nothing
// else. Two different things make it up, and they are kept apart because the
// conversation with the client is different for each:
//
//   - Unscoped work: somebody logged time that points at no line of the
//     agreement. This is the classic "could you just…" — a favour that became
//     a workstream.
//   - Over-allowance work: a scope item that is in the agreement with a
//     ceiling, and the ceiling has been passed. Two rounds of revisions were
//     agreed and this is the fifth.
//
// Neither is the same as a retainer being over-burned. A client can burn a
// retainer to the last minute entirely on work that was agreed, and a client
// can be well inside their hours while a third of the month went on things
// nobody sold them. Both facts matter; the first costs this month's margin and
// the second costs every month after it.
type CreepSignal struct {
	UnscopedMinutes      int `json:"unscopedMinutes"`
	OverAllowanceMinutes int `json:"overAllowanceMinutes"`
	CreepMinutes         int `json:"creepMinutes"`
	InScopeMinutes       int `json:"inScopeMinutes"`

	// CreepValue prices the creep at the retainer's own rate — what it cost
	// the agency. ChangeOrderValue prices it at the change-order rate —
	// what it would be billed at.
	CreepValue       Money `json:"creepValue"`
	ChangeOrderValue Money `json:"changeOrderValue"`

	// ShareBP is the creep as a share of the month's available retainer, in
	// basis points.
	ShareBP int `json:"shareBP"`

	WatchBP int        `json:"watchBP"`
	FlagBP  int        `json:"flagBP"`
	Level   CreepLevel `json:"level"`

	// OverBurnDriver says the retainer went over and there is out-of-scope
	// work in the month at least as large as the overage: that is, the
	// agreement would have held if the extra work had not been done.
	OverBurnDriver bool `json:"overBurnDriver"`

	Scope []ScopeLine `json:"scope"`
	Lines []CreepLine `json:"lines"`

	// Verdict is the sentence to read out.
	Verdict string `json:"verdict"`
}

// creepFor reads the signal off one month's entries.
//
// availableMinutes and availableValue come from the burn, because the creep's
// share has to be measured against the same denominator the burn uses —
// including any rollover — or the two figures on the screen would disagree.
func creepFor(r Retainer, entries []Entry, availableMinutes int, availableValue Money, overMinutes int) CreepSignal {
	out := CreepSignal{
		WatchBP: r.WatchSharePct * 100,
		FlagBP:  r.FlagSharePct * 100,
		Scope:   []ScopeLine{},
		Lines:   []CreepLine{},
	}

	// One line per scope item, in the order the agreement lists them.
	byRef := map[string]*ScopeLine{}
	for _, item := range r.Scope {
		out.Scope = append(out.Scope, ScopeLine{
			Ref:              item.Ref,
			Label:            item.Label,
			Note:             item.Note,
			AllowanceMinutes: item.AllowanceMinutes,
			Bounded:          item.AllowanceMinutes > 0,
		})
	}
	for i := range out.Scope {
		byRef[out.Scope[i].Ref] = &out.Scope[i]
	}

	unscoped := map[string]*CreepLine{}
	unscopedOrder := []string{}

	for _, e := range entries {
		// Work already invoiced on a signed change order is not creep any
		// more. It was creep, it was caught, and it was billed; leaving it
		// in would ask the client to sign for it twice.
		if e.Billed {
			if line, ok := byRef[e.ScopeRef]; ok {
				line.BilledMinutes += e.Minutes
				line.Entries++
			}
			continue
		}
		if line, ok := byRef[e.ScopeRef]; ok {
			line.LoggedMinutes += e.Minutes
			line.Entries++
			continue
		}
		// No scope item: the task description is what the client will be
		// shown, so work logged under the same description is one line.
		key := strings.ToLower(strings.TrimSpace(e.Task))
		if key == "" {
			key = "unspecified"
		}
		if _, ok := unscoped[key]; !ok {
			unscoped[key] = &CreepLine{Label: strings.TrimSpace(e.Task), Kind: "unscoped"}
			unscopedOrder = append(unscopedOrder, key)
		}
		unscoped[key].Minutes += e.Minutes
		out.UnscopedMinutes += e.Minutes
	}

	for i := range out.Scope {
		line := &out.Scope[i]
		if line.Bounded {
			line.UsedBP = shareBP(int64(line.LoggedMinutes), int64(line.AllowanceMinutes))
			if line.LoggedMinutes > line.AllowanceMinutes {
				line.OverMinutes = line.LoggedMinutes - line.AllowanceMinutes
				out.OverAllowanceMinutes += line.OverMinutes
			}
		}
		out.InScopeMinutes += line.LoggedMinutes
	}

	for _, key := range unscopedOrder {
		line := unscoped[key]
		line.Value = ValueOfMinutes(r.EffectiveChangeOrderRate(), line.Minutes)
		line.Detail = "logged against no line of the agreement"
		out.Lines = append(out.Lines, *line)
	}
	// Biggest first: the change order reads better and the conversation
	// starts with the thing worth having it about.
	sort.SliceStable(out.Lines, func(a, b int) bool { return out.Lines[a].Minutes > out.Lines[b].Minutes })

	for _, line := range out.Scope {
		if line.OverMinutes <= 0 {
			continue
		}
		out.Lines = append(out.Lines, CreepLine{
			Label:   line.Label,
			Kind:    "over-allowance",
			Minutes: line.OverMinutes,
			Value:   ValueOfMinutes(r.EffectiveChangeOrderRate(), line.OverMinutes),
			Detail: "the agreement allows " + FormatMinutes(line.AllowanceMinutes) +
				"; " + FormatMinutes(line.LoggedMinutes) + " was logged",
		})
	}

	out.CreepMinutes = out.UnscopedMinutes + out.OverAllowanceMinutes
	out.CreepValue = ValueOfMinutes(r.RatePerHour, out.CreepMinutes)
	out.ChangeOrderValue = ValueOfMinutes(r.EffectiveChangeOrderRate(), out.CreepMinutes)

	if r.Basis == Fee {
		out.ShareBP = shareBP(int64(ValueOfMinutes(r.RatePerHour, out.CreepMinutes)), int64(availableValue))
	} else {
		out.ShareBP = shareBP(int64(out.CreepMinutes), int64(availableMinutes))
	}

	switch {
	case out.CreepMinutes == 0:
		out.Level = CreepClear
	case out.FlagBP > 0 && out.ShareBP >= out.FlagBP:
		out.Level = CreepFlag
	case out.WatchBP > 0 && out.ShareBP >= out.WatchBP:
		out.Level = CreepWatch
	default:
		out.Level = CreepClear
	}

	// An over-burn that the out-of-scope work would account for on its own
	// is the case worth naming: the retainer did not run out because the
	// agreed work grew, it ran out because work nobody agreed to was done.
	if overMinutes > 0 && out.CreepMinutes >= overMinutes {
		out.OverBurnDriver = true
		if out.Level != CreepFlag {
			out.Level = CreepFlag
		}
	}

	out.Verdict = creepVerdict(r, out, overMinutes)
	return out
}

func creepVerdict(r Retainer, s CreepSignal, overMinutes int) string {
	symbol := r.Currency.Symbol()
	switch {
	case s.CreepMinutes == 0:
		if len(r.Scope) == 0 {
			return "No scope items are written down for this client, so nothing can be measured against them. " +
				"Everything logged is counted as in scope until the agreement is entered."
		}
		return "Everything logged this month sits inside the agreed scope."
	case s.OverBurnDriver:
		return "The retainer is over by " + FormatMinutes(overMinutes) + " and " + FormatMinutes(s.CreepMinutes) +
			" of out-of-scope work was logged: the agreement would have held without it. " +
			"At the change-order rate that work is worth " + symbol + s.ChangeOrderValue.String() + "."
	case s.Level == CreepFlag:
		return FormatMinutes(s.CreepMinutes) + " outside the agreed scope — " + formatBP(s.ShareBP) +
			" of the retainer, past the " + formatBP(s.FlagBP) + " you set for raising a change order. " +
			"It prices at " + symbol + s.ChangeOrderValue.String() + "."
	case s.Level == CreepWatch:
		return FormatMinutes(s.CreepMinutes) + " outside the agreed scope — " + formatBP(s.ShareBP) +
			" of the retainer. Worth a word at the next call, not a change order yet."
	default:
		return FormatMinutes(s.CreepMinutes) + " outside the agreed scope, which is " + formatBP(s.ShareBP) +
			" of the retainer and under your watch threshold of " + formatBP(s.WatchBP) + "."
	}
}
