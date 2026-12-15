package retainer

import (
	"fmt"
	"strings"
)

// maxChainMonths caps how far back the rollover chain is walked. Twenty years
// of a monthly retainer is past any agency's memory and well past any data
// file this tool will meet; the cap exists so a date typed as 1026 instead of
// 2026 cannot spin the loop.
const maxChainMonths = 240

// Allowance is what one month of a retainer is worth, after the two things
// that make a month not a whole month: the retainer starting or ending inside
// it, and the agency's own rule about whether a part month is charged in full.
type Allowance struct {
	Period     Period `json:"period"`
	Active     bool   `json:"active"`
	Partial    bool   `json:"partial"`
	ActiveFrom Date   `json:"activeFrom"`
	ActiveTo   Date   `json:"activeTo"`
	ActiveDays int    `json:"activeDays"`
	PeriodDays int    `json:"periodDays"`
	Minutes    int    `json:"minutes"`
	Value      Money  `json:"value"`
	// ProRated says the figures above were cut down for a part month. A
	// part month charged in full is Partial but not ProRated.
	ProRated bool `json:"proRated"`
}

// AllowanceFor works out one period's allowance.
//
// A period the retainer does not cover at all is inactive and worth nothing: a
// client who signed on 15 November has no October retainer, so October cannot
// be over-burned.
func AllowanceFor(r Retainer, p Period) (Allowance, error) {
	out := Allowance{Period: p, PeriodDays: p.Days(), ActiveFrom: p.Start(), ActiveTo: p.End()}
	if p.Zero() {
		return out, fmt.Errorf("%q is not a month", p)
	}
	if !r.StartsOn.Zero() && r.StartsOn.After(out.ActiveFrom) {
		out.ActiveFrom = r.StartsOn
	}
	if !r.EndsOn.Zero() && r.EndsOn.Before(out.ActiveTo) {
		out.ActiveTo = r.EndsOn
	}
	if out.ActiveTo.Before(out.ActiveFrom) {
		out.ActiveDays = 0
		return out, nil
	}
	out.Active = true
	out.ActiveDays = out.ActiveFrom.DaysUntil(out.ActiveTo) + 1
	out.Partial = out.ActiveDays < out.PeriodDays

	full, err := r.FullPeriodMinutes()
	if err != nil {
		return out, err
	}

	if !out.Partial || !r.ProRatePartialPeriods {
		out.Minutes = full
		out.Value = r.FullPeriodValue()
		return out, nil
	}

	// A part month is pro-rated by calendar days, which is the convention
	// the tool states and the one most agency contracts use when they say
	// anything at all. The money is pro-rated first for a fee retainer and
	// the minutes second, so the figure the client sees on the invoice is
	// the one that was rounded, not a figure derived from a rounded one.
	out.ProRated = true
	if r.Basis == Fee {
		out.Value = proRateMoney(r.ContractedFee, out.ActiveDays, out.PeriodDays)
		minutes, err := MinutesForValue(r.RatePerHour, out.Value)
		if err != nil {
			return out, err
		}
		out.Minutes = minutes
		return out, nil
	}
	out.Minutes = proRateMinutes(full, out.ActiveDays, out.PeriodDays)
	out.Value = ValueOfMinutes(r.RatePerHour, out.Minutes)
	return out, nil
}

// proRateMinutes and proRateMoney scale a whole-month figure to the days the
// retainer was live, rounding half-up in integers.
func proRateMinutes(full, activeDays, periodDays int) int {
	if periodDays <= 0 {
		return 0
	}
	return int((int64(full)*int64(activeDays)*2 + int64(periodDays)) / (int64(periodDays) * 2))
}

func proRateMoney(full Money, activeDays, periodDays int) Money {
	if periodDays <= 0 {
		return 0
	}
	return Money((int64(full)*int64(activeDays)*2 + int64(periodDays)) / (int64(periodDays) * 2))
}

// Pace is how a period is tracking against the calendar.
type Pace string

const (
	// PaceOnTrack means the month will finish inside the retainer at the
	// rate work is being logged.
	PaceOnTrack Pace = "on-track"
	// PaceAhead means the retainer is not over yet but will be before the
	// month ends if the work keeps coming at this rate. This is the warning
	// the tool exists to give, because it arrives while something can still
	// be done about it.
	PaceAhead Pace = "ahead"
	// PaceOver means the retainer is already burned through.
	PaceOver Pace = "over"
)

// Status is the headline colour of a period.
type Status string

const (
	// StatusClear is inside the retainer and tracking that way.
	StatusClear Status = "clear"
	// StatusWatch is inside the retainer but on pace to go over, or carrying
	// enough out-of-scope work to be worth a word.
	StatusWatch Status = "watch"
	// StatusOver is burned through.
	StatusOver Status = "over"
	// StatusInactive is a month the retainer did not cover.
	StatusInactive Status = "inactive"
)

// Burn is one client's month: what was contracted, what has been logged
// against it, what is left, where it is heading, and what of it was never in
// the agreement in the first place.
//
// Every percentage is in basis points — hundredths of a percent, as an
// integer — so that nothing in this struct is a binary float. 10000 is a
// retainer burned exactly to the last minute.
type Burn struct {
	Client   string   `json:"client"`
	Currency Currency `json:"currency"`
	Basis    Basis    `json:"basis"`
	Period   Period   `json:"period"`
	AsOf     Date     `json:"asOf"`

	Allowance Allowance `json:"allowance"`

	RatePerHour            Rate `json:"ratePerHour"`
	ChangeOrderRatePerHour Rate `json:"changeOrderRatePerHour"`

	ContractedMinutes int   `json:"contractedMinutes"`
	ContractedValue   Money `json:"contractedValue"`

	CarryInMinutes int   `json:"carryInMinutes"`
	CarryInValue   Money `json:"carryInValue"`
	// CarryInCapped says the rollover cap forfeited time on the way in: the
	// client had more unused allowance than the agreement lets them keep.
	CarryInCapped bool `json:"carryInCapped"`

	AvailableMinutes int   `json:"availableMinutes"`
	AvailableValue   Money `json:"availableValue"`

	LoggedMinutes  int `json:"loggedMinutes"`
	BilledMinutes  int `json:"billedMinutes"`
	CountedMinutes int `json:"countedMinutes"`

	LoggedValue  Money `json:"loggedValue"`
	BilledValue  Money `json:"billedValue"`
	CountedValue Money `json:"countedValue"`

	RemainingMinutes int   `json:"remainingMinutes"`
	RemainingValue   Money `json:"remainingValue"`
	OverMinutes      int   `json:"overMinutes"`
	OverValue        Money `json:"overValue"`

	BurnBP int `json:"burnBP"`

	PeriodDays    int  `json:"periodDays"`
	ElapsedDays   int  `json:"elapsedDays"`
	RemainingDays int  `json:"remainingDays"`
	Closed        bool `json:"closed"`
	NotStarted    bool `json:"notStarted"`

	ProjectedMinutes int `json:"projectedMinutes"`
	ProjectedBP      int `json:"projectedBP"`

	CarryOutMinutes int  `json:"carryOutMinutes"`
	CarryOutCapped  bool `json:"carryOutCapped"`

	Pace   Pace   `json:"pace"`
	Status Status `json:"status"`

	Creep CreepSignal `json:"creep"`

	Entries []Entry `json:"entries"`

	// Headline is the sentence an account manager would say out loud. It is
	// built from the figures above and holds nothing they do not.
	Headline string `json:"headline"`
}

// BurnFor is the whole computation for one client and one month, as at a day.
//
// asOf matters: half way through a month, a retainer that is 60 per cent
// burned is either fine or a problem depending on the date, and the projection
// is what turns the burn figure into a decision.
func (reg *Register) BurnFor(client string, p Period, asOf Date) (Burn, error) {
	agreement, ok := reg.Find(client)
	if !ok {
		return Burn{}, fmt.Errorf("there is no retainer for %q", client)
	}
	if p.Zero() {
		return Burn{}, fmt.Errorf("%q is not a month", p)
	}
	if asOf.Zero() {
		asOf = Today()
	}

	allowance, err := AllowanceFor(agreement, p)
	if err != nil {
		return Burn{}, err
	}
	carryIn, capped, err := reg.carryInto(agreement, p)
	if err != nil {
		return Burn{}, err
	}

	out := Burn{
		Client:     agreement.Client,
		Currency:   agreement.Currency,
		Basis:      agreement.Basis,
		Period:     p,
		AsOf:       asOf,
		Allowance:  allowance,
		PeriodDays: allowance.PeriodDays,
		Entries:    reg.EntriesIn(agreement.Client, p),

		RatePerHour:            agreement.RatePerHour,
		ChangeOrderRatePerHour: agreement.EffectiveChangeOrderRate(),
	}
	out.CarryInCapped = capped
	out.ContractedMinutes, err = agreement.FullPeriodMinutes()
	if err != nil {
		return Burn{}, err
	}
	out.ContractedValue = agreement.FullPeriodValue()

	out.CarryInMinutes = carryIn
	out.CarryInValue = ValueOfMinutes(agreement.RatePerHour, carryIn)
	out.AvailableMinutes = allowance.Minutes + carryIn
	out.AvailableValue = allowance.Value + out.CarryInValue

	for _, e := range out.Entries {
		out.LoggedMinutes += e.Minutes
		if e.Billed {
			out.BilledMinutes += e.Minutes
		}
	}
	// Time already invoiced on a signed change order does not come out of
	// the retainer: the client paid for it separately, and charging it
	// against the retainer as well would bill the same hour twice.
	out.CountedMinutes = out.LoggedMinutes - out.BilledMinutes
	out.LoggedValue = ValueOfMinutes(agreement.RatePerHour, out.LoggedMinutes)
	out.BilledValue = ValueOfMinutes(agreement.RatePerHour, out.BilledMinutes)
	out.CountedValue = ValueOfMinutes(agreement.RatePerHour, out.CountedMinutes)

	out.RemainingMinutes = out.AvailableMinutes - out.CountedMinutes
	out.RemainingValue = out.AvailableValue - out.CountedValue
	if out.RemainingMinutes < 0 {
		out.OverMinutes = -out.RemainingMinutes
	}
	if out.RemainingValue < 0 {
		out.OverValue = -out.RemainingValue
	}

	// The burn percentage is read off whichever unit the contract is written
	// in. A client with a fee retainer will quote the money back; a client
	// with an hours retainer will quote the hours.
	if agreement.Basis == Fee {
		out.BurnBP = shareBP(int64(out.CountedValue), int64(out.AvailableValue))
	} else {
		out.BurnBP = shareBP(int64(out.CountedMinutes), int64(out.AvailableMinutes))
	}

	out.elapse(allowance, asOf)
	out.project(agreement, allowance)
	out.CarryOutMinutes, out.CarryOutCapped = carryOut(agreement, out.RemainingMinutes)
	out.Creep = creepFor(agreement, out.Entries, out.AvailableMinutes, out.AvailableValue, out.OverMinutes)
	out.settle()
	return out, nil
}

// elapse fills in where the month is against the calendar, measured inside
// the retainer's own active window rather than the whole month: a retainer
// that started on the 20th is two days old on the 21st, not twenty-one.
func (b *Burn) elapse(a Allowance, asOf Date) {
	if !a.Active {
		b.Closed = true
		return
	}
	switch {
	case asOf.Before(a.ActiveFrom):
		b.NotStarted = true
		b.ElapsedDays = 0
		b.RemainingDays = a.ActiveDays
	case asOf.After(a.ActiveTo):
		b.Closed = true
		b.ElapsedDays = a.ActiveDays
		b.RemainingDays = 0
	default:
		b.ElapsedDays = a.ActiveFrom.DaysUntil(asOf) + 1
		b.RemainingDays = a.ActiveDays - b.ElapsedDays
	}
}

// project extends the rate work has been logged at over the rest of the
// month. A closed month projects to what actually happened; a month that has
// not started yet projects to nothing, because no rate can be read off no
// days.
func (b *Burn) project(r Retainer, a Allowance) {
	switch {
	case b.Closed, b.NotStarted, b.ElapsedDays <= 0:
		b.ProjectedMinutes = b.CountedMinutes
	default:
		b.ProjectedMinutes = int((int64(b.CountedMinutes)*int64(a.ActiveDays)*2 + int64(b.ElapsedDays)) /
			(int64(b.ElapsedDays) * 2))
	}
	if r.Basis == Fee {
		b.ProjectedBP = shareBP(int64(ValueOfMinutes(r.RatePerHour, b.ProjectedMinutes)), int64(b.AvailableValue))
	} else {
		b.ProjectedBP = shareBP(int64(b.ProjectedMinutes), int64(b.AvailableMinutes))
	}
}

// carryOut is what an unused allowance is worth next month.
//
// shortcut: unused time accumulates month on month up to the cap and is not
// bucketed by the month it came from, so a contract that says "unused hours
// expire after one month" is modelled by setting the cap to one month's
// allowance. Upgrade to dated buckets if a real contract needs hours to
// expire while a larger cap stays available.
func carryOut(r Retainer, remainingMinutes int) (minutes int, capped bool) {
	if !r.Rollover || remainingMinutes <= 0 {
		return 0, false
	}
	// An over-burn is settled with a change order, not by eating into next
	// month: a negative balance never carries forward.
	if r.RolloverCapMinutes > 0 && remainingMinutes > r.RolloverCapMinutes {
		return r.RolloverCapMinutes, true
	}
	return remainingMinutes, false
}

// carryInto walks the months from the start of the engagement to the month
// being asked about and returns what has rolled forward into it. Without
// rollover it is nought and no walking is done.
func (reg *Register) carryInto(r Retainer, p Period) (minutes int, capped bool, err error) {
	if !r.Rollover {
		return 0, false, nil
	}
	first, ok := reg.FirstPeriod(r.Client)
	if !ok || !first.Before(p) {
		return 0, false, nil
	}
	months := first.MonthsUntil(p)
	if months > maxChainMonths {
		first = p
		for i := 0; i < maxChainMonths; i++ {
			first = first.Prev()
		}
	}

	carry := 0
	for month := first; month.Before(p); month = month.Next() {
		allowance, err := AllowanceFor(r, month)
		if err != nil {
			return 0, false, err
		}
		counted := 0
		for _, e := range reg.EntriesIn(r.Client, month) {
			if e.Billed {
				continue
			}
			counted += e.Minutes
		}
		remaining := allowance.Minutes + carry - counted
		carry, capped = carryOut(r, remaining)
	}
	return carry, capped, nil
}

// settle turns the figures into the pace, the status and the sentence.
func (b *Burn) settle() {
	switch {
	case !b.Allowance.Active:
		b.Status = StatusInactive
		b.Pace = PaceOnTrack
		b.Headline = fmt.Sprintf("%s was not on a retainer in %s.", b.Client, b.Period.Label())
		return
	case b.OverMinutes > 0 || (b.AvailableMinutes == 0 && b.CountedMinutes > 0):
		b.Pace = PaceOver
		b.Status = StatusOver
	case b.ProjectedMinutes > b.AvailableMinutes:
		b.Pace = PaceAhead
		b.Status = StatusWatch
	default:
		b.Pace = PaceOnTrack
		b.Status = StatusClear
	}
	if b.Status == StatusClear && b.Creep.Level != CreepClear {
		b.Status = StatusWatch
	}
	b.Headline = b.sentence()
}

func (b *Burn) sentence() string {
	var sb strings.Builder
	symbol := b.Currency.Symbol()
	burned := formatBP(b.BurnBP)

	if b.Basis == Fee {
		fmt.Fprintf(&sb, "%s has used %s of a %s%s retainer in %s (%s burned)",
			b.Client, symbol+b.CountedValue.String(), symbol, b.AvailableValue.String(),
			b.Period.Label(), burned)
	} else {
		fmt.Fprintf(&sb, "%s has used %s of %s in %s (%s burned)",
			b.Client, FormatMinutes(b.CountedMinutes), FormatMinutes(b.AvailableMinutes),
			b.Period.Label(), burned)
	}
	if b.CarryInMinutes > 0 {
		fmt.Fprintf(&sb, ", including %s rolled over", FormatMinutes(b.CarryInMinutes))
	}
	sb.WriteString(". ")

	switch b.Pace {
	case PaceOver:
		fmt.Fprintf(&sb, "It is over by %s; the out-of-scope work in it prices at %s.",
			FormatMinutes(b.OverMinutes), symbol+b.Creep.ChangeOrderValue.String())
	case PaceAhead:
		fmt.Fprintf(&sb, "With %d of %d days gone it is on pace to finish at %s — over by about %s.",
			b.ElapsedDays, b.Allowance.ActiveDays, formatBP(b.ProjectedBP),
			FormatMinutes(b.ProjectedMinutes-b.AvailableMinutes))
	default:
		if b.Closed {
			fmt.Fprintf(&sb, "The month is closed with %s unused.", FormatMinutes(max0(b.RemainingMinutes)))
		} else {
			fmt.Fprintf(&sb, "With %d of %d days gone it is on pace to finish at %s.",
				b.ElapsedDays, b.Allowance.ActiveDays, formatBP(b.ProjectedBP))
		}
	}

	if b.Creep.CreepMinutes > 0 {
		fmt.Fprintf(&sb, " %s of it is outside the agreed scope (%s of the retainer).",
			FormatMinutes(b.Creep.CreepMinutes), formatBP(b.Creep.ShareBP))
	}
	return sb.String()
}

// shareBP is a part of a whole in basis points, floored, and nought when
// there is no whole to be a part of.
func shareBP(part, whole int64) int {
	if whole <= 0 {
		return 0
	}
	return int(part * 10000 / whole)
}

// formatBP prints basis points as a percentage with one decimal place, by
// integer arithmetic: 10000 -> "100.0%".
func formatBP(bp int) string {
	negative := bp < 0
	if negative {
		bp = -bp
	}
	tenths := (bp + 5) / 10
	out := fmt.Sprintf("%d.%d%%", tenths/10, tenths%10)
	if negative {
		return "-" + out
	}
	return out
}

func max0(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

// BoardRow is one client's line on the portfolio view.
type BoardRow struct {
	Burn
}

// Board is every client's burn for a month, worst first: over-burned at the
// top, then on pace to go over, then the rest by how much of the retainer is
// gone. The order is the point — an agency owner opens this to find out which
// client to deal with before lunch.
func (reg *Register) Board(p Period, asOf Date) ([]BoardRow, error) {
	rows := make([]BoardRow, 0, len(reg.Retainers))
	for _, r := range reg.Retainers {
		burn, err := reg.BurnFor(r.Client, p, asOf)
		if err != nil {
			return nil, err
		}
		rows = append(rows, BoardRow{Burn: burn})
	}
	sortBoard(rows)
	return rows, nil
}

func sortBoard(rows []BoardRow) {
	rank := map[Status]int{StatusOver: 0, StatusWatch: 1, StatusClear: 2, StatusInactive: 3}
	// A plain insertion sort: a board is one row per client, and an agency
	// with enough clients for this to matter has a different problem.
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			a, b := rows[j-1], rows[j]
			if rank[a.Status] < rank[b.Status] {
				break
			}
			if rank[a.Status] == rank[b.Status] && a.BurnBP >= b.BurnBP {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

// Totals is the whole portfolio for a month.
type Totals struct {
	Period           Period `json:"period"`
	Clients          int    `json:"clients"`
	Over             int    `json:"over"`
	Watch            int    `json:"watch"`
	Clear            int    `json:"clear"`
	Inactive         int    `json:"inactive"`
	AvailableMinutes int    `json:"availableMinutes"`
	CountedMinutes   int    `json:"countedMinutes"`
	OverMinutes      int    `json:"overMinutes"`
	CreepMinutes     int    `json:"creepMinutes"`
	BurnBP           int    `json:"burnBP"`
	CreepBP          int    `json:"creepBP"`
}

// Summarise counts a board. Money is deliberately left out: an agency
// invoicing in rupees and pesos has no single total, and adding them would be
// the one lie this tool could tell with a straight face.
func Summarise(p Period, rows []BoardRow) Totals {
	out := Totals{Period: p, Clients: len(rows)}
	for _, row := range rows {
		switch row.Status {
		case StatusOver:
			out.Over++
		case StatusWatch:
			out.Watch++
		case StatusClear:
			out.Clear++
		case StatusInactive:
			out.Inactive++
		}
		out.AvailableMinutes += row.AvailableMinutes
		out.CountedMinutes += row.CountedMinutes
		out.OverMinutes += row.OverMinutes
		out.CreepMinutes += row.Creep.CreepMinutes
	}
	out.BurnBP = shareBP(int64(out.CountedMinutes), int64(out.AvailableMinutes))
	out.CreepBP = shareBP(int64(out.CreepMinutes), int64(out.AvailableMinutes))
	return out
}

// LedgerRow is one month of a client's history.
type LedgerRow struct {
	Period           Period `json:"period"`
	Active           bool   `json:"active"`
	Partial          bool   `json:"partial"`
	AllowanceMinutes int    `json:"allowanceMinutes"`
	CarryInMinutes   int    `json:"carryInMinutes"`
	AvailableMinutes int    `json:"availableMinutes"`
	CountedMinutes   int    `json:"countedMinutes"`
	BilledMinutes    int    `json:"billedMinutes"`
	RemainingMinutes int    `json:"remainingMinutes"`
	OverMinutes      int    `json:"overMinutes"`
	CarryOutMinutes  int    `json:"carryOutMinutes"`
	CarryOutCapped   bool   `json:"carryOutCapped"`
	CreepMinutes     int    `json:"creepMinutes"`
	BurnBP           int    `json:"burnBP"`
	Status           Status `json:"status"`
}

// Ledger is the month-by-month history of one retainer, up to and including
// the month asked about. It is where a rollover becomes visible: a carry-in
// figure means nothing on its own, and means everything beside the month it
// came from.
func (reg *Register) Ledger(client string, through Period, asOf Date) ([]LedgerRow, error) {
	if _, ok := reg.Find(client); !ok {
		return nil, fmt.Errorf("there is no retainer for %q", client)
	}
	first, ok := reg.FirstPeriod(client)
	if !ok {
		return []LedgerRow{}, nil
	}
	if through.Zero() {
		through = PeriodOf(Today())
	}
	if through.Before(first) {
		return []LedgerRow{}, nil
	}
	if first.MonthsUntil(through) > maxChainMonths {
		first = through
		for i := 0; i < maxChainMonths; i++ {
			first = first.Prev()
		}
	}

	out := []LedgerRow{}
	for month := first; !month.After(through); month = month.Next() {
		burn, err := reg.BurnFor(client, month, asOf)
		if err != nil {
			return nil, err
		}
		out = append(out, LedgerRow{
			Period:           month,
			Active:           burn.Allowance.Active,
			Partial:          burn.Allowance.Partial,
			AllowanceMinutes: burn.Allowance.Minutes,
			CarryInMinutes:   burn.CarryInMinutes,
			AvailableMinutes: burn.AvailableMinutes,
			CountedMinutes:   burn.CountedMinutes,
			BilledMinutes:    burn.BilledMinutes,
			RemainingMinutes: burn.RemainingMinutes,
			OverMinutes:      burn.OverMinutes,
			CarryOutMinutes:  burn.CarryOutMinutes,
			CarryOutCapped:   burn.CarryOutCapped,
			CreepMinutes:     burn.Creep.CreepMinutes,
			BurnBP:           burn.BurnBP,
			Status:           burn.Status,
		})
	}
	return out, nil
}
