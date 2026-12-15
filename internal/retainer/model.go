package retainer

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Basis is how a retainer is contracted. Both kinds exist in small agencies
// and they are argued about differently: an hours retainer runs out of hours,
// a fee retainer runs out of money. The tool tracks minutes either way and
// converts with the charge-out rate, but it reports the burn in the unit the
// contract is written in, because that is the number the client will quote
// back.
type Basis string

const (
	// Hours is a retainer of so many hours a month.
	Hours Basis = "hours"
	// Fee is a retainer of so much money a month, drawn down at a rate.
	Fee Basis = "fee"
)

// ParseBasis reads a basis, defaulting to hours.
func ParseBasis(raw string) (Basis, error) {
	switch Basis(strings.ToLower(strings.TrimSpace(raw))) {
	case "", Hours:
		return Hours, nil
	case Fee:
		return Fee, nil
	}
	return "", fmt.Errorf("%q is not a basis: a retainer is contracted in hours or in fee", raw)
}

// ScopeItem is one thing the retainer includes — "monthly SEO report", "two
// rounds of revisions per asset", "social calendar". It is the agreement in
// the tool's own words, and it is what logged work is measured against.
//
// AllowanceMinutes is optional. An item with no allowance is a named
// inclusion: work on it is in scope however long it takes. An item with an
// allowance is a bounded inclusion, and time beyond that allowance is where
// the creep is.
type ScopeItem struct {
	Ref              string `json:"ref"`
	Label            string `json:"label"`
	AllowanceMinutes int    `json:"allowanceMinutes"`
	Note             string `json:"note"`
}

// Retainer is one client's monthly agreement.
type Retainer struct {
	Client   string   `json:"client"`
	Currency Currency `json:"currency"`
	Basis    Basis    `json:"basis"`

	// RatePerHour is the charge-out rate, in minor units per hour. It is
	// what converts logged minutes into money, so a fee retainer cannot do
	// without it and an hours retainer needs it to price an overage.
	RatePerHour Rate `json:"ratePerHour"`

	// ContractedMinutes is the monthly allowance of an hours retainer.
	ContractedMinutes int `json:"contractedMinutes"`
	// ContractedFee is the monthly fee of a fee retainer.
	ContractedFee Money `json:"contractedFee"`

	// StartsOn is the first day the retainer runs. EndsOn is the last, or
	// blank for an open-ended agreement.
	StartsOn Date `json:"startsOn"`
	EndsOn   Date `json:"endsOn"`

	// ProRatePartialPeriods decides what a month the retainer only partly
	// covers is worth. Agencies split both ways on this and the contract
	// says which, so the tool asks instead of assuming.
	ProRatePartialPeriods bool `json:"proRatePartialPeriods"`

	// Rollover carries an unused allowance into the next month, up to
	// RolloverCapMinutes. A cap of zero with rollover on means no cap.
	Rollover           bool `json:"rollover"`
	RolloverCapMinutes int  `json:"rolloverCapMinutes"`

	// ChangeOrderRatePerHour prices out-of-scope work on a change order. It
	// is often above the retainer rate, which is the whole point of having
	// a retainer. Zero means use the retainer rate.
	ChangeOrderRatePerHour Rate `json:"changeOrderRatePerHour"`

	// WatchSharePct and FlagSharePct are when out-of-scope work stops being
	// noise. This tool's own convention, not anybody's standard.
	WatchSharePct int `json:"watchSharePct"`
	FlagSharePct  int `json:"flagSharePct"`

	Scope []ScopeItem `json:"scope"`
	Note  string      `json:"note"`
}

// DefaultWatchSharePct and DefaultFlagSharePct are where the creep meter
// starts. They are a convention of this tool: a twentieth of a retainer spent
// outside the agreement is worth a word at the next call, a tenth is worth a
// change order. Both are editable per client.
const (
	DefaultWatchSharePct = 5
	DefaultFlagSharePct  = 10
)

// Key is how a retainer is addressed. One retainer per client: a client with
// two separate agreements is entered as two clients, because that is how the
// invoices go out.
func (r Retainer) Key() string { return strings.ToLower(strings.TrimSpace(r.Client)) }

// EffectiveChangeOrderRate is the rate an overage is priced at.
func (r Retainer) EffectiveChangeOrderRate() Rate {
	if r.ChangeOrderRatePerHour > 0 {
		return r.ChangeOrderRatePerHour
	}
	return r.RatePerHour
}

// FullPeriodMinutes is the allowance of a whole month, before any pro-rating
// and before any rollover. For a fee retainer it is what the fee buys at the
// charge-out rate.
func (r Retainer) FullPeriodMinutes() (int, error) {
	if r.Basis == Fee {
		return MinutesForValue(r.RatePerHour, r.ContractedFee)
	}
	return r.ContractedMinutes, nil
}

// FullPeriodValue is the money value of a whole month's allowance.
func (r Retainer) FullPeriodValue() Money {
	if r.Basis == Fee {
		return r.ContractedFee
	}
	return ValueOfMinutes(r.RatePerHour, r.ContractedMinutes)
}

// Validate checks a retainer before it goes on the register. It is strict
// about the things that would quietly produce a wrong burn figure — a missing
// rate on a fee retainer, an allowance of nothing, a scope allowance larger
// than the retainer — and silent about the things that are simply a matter of
// taste.
func (r Retainer) Validate() error {
	if strings.TrimSpace(r.Client) == "" {
		return errors.New("a retainer needs a client name")
	}
	if !r.Currency.Valid() {
		return fmt.Errorf("%q is not a currency this tool handles", r.Currency)
	}
	if r.Basis != Hours && r.Basis != Fee {
		return fmt.Errorf("%q is not a basis: a retainer is contracted in hours or in fee", r.Basis)
	}
	if r.RatePerHour < 0 || r.ChangeOrderRatePerHour < 0 {
		return errors.New("a charge-out rate cannot be negative")
	}
	switch r.Basis {
	case Hours:
		if r.ContractedMinutes <= 0 {
			return errors.New("an hours retainer needs a monthly allowance above zero")
		}
	case Fee:
		if r.ContractedFee <= 0 {
			return errors.New("a fee retainer needs a monthly fee above zero")
		}
		if r.RatePerHour <= 0 {
			return errors.New("a fee retainer needs a charge-out rate, so the tool can say how many hours the fee buys")
		}
	}
	if r.RolloverCapMinutes < 0 {
		return errors.New("a rollover cap cannot be negative")
	}
	if r.WatchSharePct < 0 || r.FlagSharePct < 0 || r.WatchSharePct > 100 || r.FlagSharePct > 100 {
		return errors.New("the creep thresholds are percentages between 0 and 100")
	}
	if r.FlagSharePct > 0 && r.WatchSharePct > r.FlagSharePct {
		return errors.New("the watch threshold has to be at or below the flag threshold")
	}
	if !r.StartsOn.Zero() && !r.EndsOn.Zero() && r.EndsOn.Before(r.StartsOn) {
		return fmt.Errorf("the retainer ends on %s, before it starts on %s", r.EndsOn, r.StartsOn)
	}

	full, err := r.FullPeriodMinutes()
	if err != nil {
		return err
	}
	if full <= 0 {
		return errors.New("at this rate the fee buys no time at all; check the fee and the rate")
	}

	seen := map[string]bool{}
	for i, item := range r.Scope {
		if strings.TrimSpace(item.Label) == "" {
			return fmt.Errorf("scope item %d has no label", i+1)
		}
		ref := scopeRef(item)
		if seen[ref] {
			return fmt.Errorf("two scope items are both called %q; give them different names", item.Label)
		}
		seen[ref] = true
		if item.AllowanceMinutes < 0 {
			return fmt.Errorf("the allowance on %q is negative", item.Label)
		}
		if item.AllowanceMinutes > full {
			return fmt.Errorf("the allowance on %q is %s, more than the whole monthly retainer of %s",
				item.Label, FormatMinutes(item.AllowanceMinutes), FormatMinutes(full))
		}
	}
	return nil
}

// Normalise fills in the defaults a hand-written data file or a half-filled
// form leaves out, and gives every scope item a stable reference.
func (r *Retainer) Normalise() {
	r.Client = strings.TrimSpace(r.Client)
	if r.Currency == "" {
		r.Currency = INR
	}
	if r.Basis == "" {
		r.Basis = Hours
	}
	if r.WatchSharePct == 0 && r.FlagSharePct == 0 {
		r.WatchSharePct = DefaultWatchSharePct
		r.FlagSharePct = DefaultFlagSharePct
	}
	for i := range r.Scope {
		r.Scope[i].Label = strings.TrimSpace(r.Scope[i].Label)
		r.Scope[i].Ref = scopeRef(r.Scope[i])
	}
	if r.Scope == nil {
		r.Scope = []ScopeItem{}
	}
}

// ScopeItemFor finds a scope item by its reference or by its label, both
// matched case-insensitively, so a work log typed by hand still lands on the
// right item.
func (r Retainer) ScopeItemFor(ref string) (ScopeItem, bool) {
	key := normaliseRef(ref)
	if key == "" {
		return ScopeItem{}, false
	}
	for _, item := range r.Scope {
		if item.Ref == key || normaliseRef(item.Label) == key {
			return item, true
		}
	}
	return ScopeItem{}, false
}

// scopeRef derives a stable reference from a scope item: whatever was given,
// or the label folded down.
func scopeRef(item ScopeItem) string {
	if ref := normaliseRef(item.Ref); ref != "" {
		return ref
	}
	return normaliseRef(item.Label)
}

func normaliseRef(raw string) string {
	return strings.ToLower(strings.Join(strings.Fields(raw), " "))
}

// Entry is one line of the work log: somebody did something for a client on a
// day, for so long, against a scope item or against nothing.
//
// A blank ScopeRef is not a missing field to be chased up. It is the signal
// this whole tool is built around: work nobody can point at a line of the
// agreement for.
type Entry struct {
	ID       string `json:"id"`
	Client   string `json:"client"`
	On       Date   `json:"on"`
	Minutes  int    `json:"minutes"`
	ScopeRef string `json:"scopeRef"`
	Task     string `json:"task"`
	Who      string `json:"who"`
	Note     string `json:"note"`

	// Billed marks time already invoiced outside the retainer — a change
	// order that was signed and paid. It stays in the log so the history is
	// whole, and it is left out of the creep that needs a new change order.
	Billed bool `json:"billed"`
}

// Validate checks one work log line.
func (e Entry) Validate() error {
	if strings.TrimSpace(e.Client) == "" {
		return errors.New("a work log line needs a client")
	}
	if e.On.Zero() {
		return errors.New("a work log line needs the day the work was done")
	}
	if e.On.Year < 1900 || e.On.Year > 2200 {
		return fmt.Errorf("%s is not a date this tool will work on", e.On)
	}
	if e.Minutes <= 0 {
		return errors.New("a work log line needs a duration above zero")
	}
	if e.Minutes > 24*60 {
		return fmt.Errorf("%s in one day by one person is more than a day; split it across the days it was done",
			FormatMinutes(e.Minutes))
	}
	if strings.TrimSpace(e.Task) == "" {
		return errors.New("a work log line needs a few words on what was done; it is what goes on the change order")
	}
	return nil
}

// ClientKey is how an entry is matched to a retainer.
func (e Entry) ClientKey() string { return strings.ToLower(strings.TrimSpace(e.Client)) }

// Register is everything the tool knows: the agreements and the work log.
type Register struct {
	Agency    string     `json:"agency"`
	Retainers []Retainer `json:"retainers"`
	Entries   []Entry    `json:"entries"`
	NextID    int        `json:"nextId"`
}

// New starts an empty register.
func New() *Register {
	return &Register{Retainers: []Retainer{}, Entries: []Entry{}, NextID: 1}
}

// Normalise tidies a register after it is loaded or edited: defaults filled
// in, entries in date order, ids assigned to anything that arrived without
// one.
func (reg *Register) Normalise() {
	if reg.Retainers == nil {
		reg.Retainers = []Retainer{}
	}
	if reg.Entries == nil {
		reg.Entries = []Entry{}
	}
	if reg.NextID < 1 {
		reg.NextID = 1
	}
	for i := range reg.Retainers {
		reg.Retainers[i].Normalise()
	}
	sort.SliceStable(reg.Retainers, func(a, b int) bool {
		return reg.Retainers[a].Key() < reg.Retainers[b].Key()
	})
	for i := range reg.Entries {
		reg.Entries[i].Client = strings.TrimSpace(reg.Entries[i].Client)
		reg.Entries[i].ScopeRef = normaliseRef(reg.Entries[i].ScopeRef)
		reg.Entries[i].Task = strings.TrimSpace(reg.Entries[i].Task)
		if strings.TrimSpace(reg.Entries[i].ID) == "" {
			reg.Entries[i].ID = reg.mintID()
		}
	}
	sort.SliceStable(reg.Entries, func(a, b int) bool {
		if reg.Entries[a].On != reg.Entries[b].On {
			return reg.Entries[a].On.Before(reg.Entries[b].On)
		}
		return reg.Entries[a].ID < reg.Entries[b].ID
	})
}

func (reg *Register) mintID() string {
	id := fmt.Sprintf("e%d", reg.NextID)
	reg.NextID++
	return id
}

// Find returns a client's retainer.
func (reg *Register) Find(client string) (Retainer, bool) {
	key := strings.ToLower(strings.TrimSpace(client))
	for _, r := range reg.Retainers {
		if r.Key() == key {
			return r, true
		}
	}
	return Retainer{}, false
}

// Clients lists the clients on the register, in the order they are shown.
func (reg *Register) Clients() []string {
	out := make([]string, 0, len(reg.Retainers))
	for _, r := range reg.Retainers {
		out = append(out, r.Client)
	}
	return out
}

// PutRetainer adds or replaces a retainer, matched on the client name.
// Replacing one never touches the work log: the hours stay logged, and a
// change to the agreement is re-applied to the history the next time any
// figure is asked for.
func (reg *Register) PutRetainer(in Retainer) (Retainer, error) {
	in.Normalise()
	if err := in.Validate(); err != nil {
		return Retainer{}, err
	}
	for i, existing := range reg.Retainers {
		if existing.Key() == in.Key() {
			reg.Retainers[i] = in
			return in, nil
		}
	}
	reg.Retainers = append(reg.Retainers, in)
	reg.Normalise()
	return in, nil
}

// RemoveRetainer takes a client off the register. Their work log goes with
// them: keeping orphan hours against an agreement that no longer exists would
// put minutes in the totals that no burn figure can account for.
func (reg *Register) RemoveRetainer(client string) (removedEntries int, ok bool) {
	key := strings.ToLower(strings.TrimSpace(client))
	index := -1
	for i, r := range reg.Retainers {
		if r.Key() == key {
			index = i
			break
		}
	}
	if index < 0 {
		return 0, false
	}
	reg.Retainers = append(reg.Retainers[:index], reg.Retainers[index+1:]...)

	kept := reg.Entries[:0]
	for _, e := range reg.Entries {
		if e.ClientKey() == key {
			removedEntries++
			continue
		}
		kept = append(kept, e)
	}
	reg.Entries = kept
	return removedEntries, true
}

// PutEntry adds or replaces a work log line. An entry whose client is not on
// the register is refused: a retainer has to exist before anything can be
// burned against it, and a typo in a client name would otherwise become a
// client with no agreement and hours nobody counts.
func (reg *Register) PutEntry(in Entry) (Entry, error) {
	in.Client = strings.TrimSpace(in.Client)
	in.Task = strings.TrimSpace(in.Task)
	in.ScopeRef = normaliseRef(in.ScopeRef)
	if err := in.Validate(); err != nil {
		return Entry{}, err
	}
	agreement, ok := reg.Find(in.Client)
	if !ok {
		return Entry{}, fmt.Errorf("there is no retainer for %q; add the agreement first", in.Client)
	}
	in.Client = agreement.Client
	if in.ScopeRef != "" {
		if item, found := agreement.ScopeItemFor(in.ScopeRef); found {
			in.ScopeRef = item.Ref
		} else {
			return Entry{}, fmt.Errorf("%q is not a scope item on %s's retainer; leave the scope blank to log it as out of scope",
				in.ScopeRef, agreement.Client)
		}
	}

	if strings.TrimSpace(in.ID) != "" {
		for i, existing := range reg.Entries {
			if existing.ID == in.ID {
				reg.Entries[i] = in
				reg.Normalise()
				return in, nil
			}
		}
		return Entry{}, fmt.Errorf("there is no work log line with the id %q", in.ID)
	}
	in.ID = reg.mintID()
	reg.Entries = append(reg.Entries, in)
	reg.Normalise()
	return in, nil
}

// RemoveEntry deletes one work log line by id.
func (reg *Register) RemoveEntry(id string) bool {
	for i, e := range reg.Entries {
		if e.ID == id {
			reg.Entries = append(reg.Entries[:i], reg.Entries[i+1:]...)
			return true
		}
	}
	return false
}

// EntriesIn returns a client's work log for one period, in date order.
func (reg *Register) EntriesIn(client string, period Period) []Entry {
	key := strings.ToLower(strings.TrimSpace(client))
	out := []Entry{}
	for _, e := range reg.Entries {
		if e.ClientKey() == key && period.Contains(e.On) {
			out = append(out, e)
		}
	}
	return out
}

// FirstPeriod is the earliest month the register has anything in for a
// client: the retainer's start, or the first logged day if that is earlier.
func (reg *Register) FirstPeriod(client string) (Period, bool) {
	agreement, ok := reg.Find(client)
	if !ok {
		return Period{}, false
	}
	var first Period
	if !agreement.StartsOn.Zero() {
		first = PeriodOf(agreement.StartsOn)
	}
	for _, e := range reg.EntriesFor(client) {
		p := PeriodOf(e.On)
		if first.Zero() || p.Before(first) {
			first = p
		}
	}
	if first.Zero() {
		return Period{}, false
	}
	return first, true
}

// EntriesFor returns a client's whole work log.
func (reg *Register) EntriesFor(client string) []Entry {
	key := strings.ToLower(strings.TrimSpace(client))
	out := []Entry{}
	for _, e := range reg.Entries {
		if e.ClientKey() == key {
			out = append(out, e)
		}
	}
	return out
}
