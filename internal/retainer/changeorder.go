package retainer

import (
	"fmt"
	"strings"
)

// ChangeOrder is the document the tool exists to make easy to send: a short,
// specific, dated statement of what was done outside the agreement, how long
// it took, and what it comes to.
//
// It is a draft. It carries no terms, no signature block and no legal
// language, because those belong to the agency's own contract and this tool
// has not read it. What it does carry is every figure, sourced from the work
// log, so the awkward part of the conversation is already evidenced.
type ChangeOrder struct {
	Agency      string      `json:"agency"`
	Client      string      `json:"client"`
	Currency    Currency    `json:"currency"`
	Period      Period      `json:"period"`
	AsOf        Date        `json:"asOf"`
	RatePerHour Rate        `json:"ratePerHour"`
	Lines       []CreepLine `json:"lines"`

	TotalMinutes int   `json:"totalMinutes"`
	TotalValue   Money `json:"totalValue"`

	// RetainerOverMinutes and RetainerOverValue are the retainer's own
	// overage, which is a different number from the creep: work can be out
	// of scope while the retainer still has room, and a retainer can be over
	// on agreed work alone.
	RetainerOverMinutes int   `json:"retainerOverMinutes"`
	RetainerOverValue   Money `json:"retainerOverValue"`

	// Needed says the tool thinks this is worth sending: the creep has
	// passed the flag threshold, or the retainer is over.
	Needed bool   `json:"needed"`
	Reason string `json:"reason"`

	// Text is the draft, ready to paste into an email.
	Text string `json:"text"`
}

// ChangeOrderFor drafts the change order for one client-month. rateOverride,
// when above zero, prices the work at a rate given for this draft alone — the
// rate an account manager actually agreed on the call, rather than the one on
// the rate card.
func (reg *Register) ChangeOrderFor(client string, p Period, asOf Date, rateOverride Rate) (ChangeOrder, error) {
	agreement, ok := reg.Find(client)
	if !ok {
		return ChangeOrder{}, fmt.Errorf("there is no retainer for %q", client)
	}
	burn, err := reg.BurnFor(client, p, asOf)
	if err != nil {
		return ChangeOrder{}, err
	}
	if rateOverride < 0 {
		return ChangeOrder{}, fmt.Errorf("a change-order rate cannot be negative")
	}

	rate := agreement.EffectiveChangeOrderRate()
	if rateOverride > 0 {
		rate = rateOverride
	}

	out := ChangeOrder{
		Agency:              strings.TrimSpace(reg.Agency),
		Client:              agreement.Client,
		Currency:            agreement.Currency,
		Period:              p,
		AsOf:                burn.AsOf,
		RatePerHour:         rate,
		Lines:               []CreepLine{},
		RetainerOverMinutes: burn.OverMinutes,
		RetainerOverValue:   burn.OverValue,
	}

	for _, line := range burn.Creep.Lines {
		line.Value = ValueOfMinutes(rate, line.Minutes)
		out.Lines = append(out.Lines, line)
		out.TotalMinutes += line.Minutes
		out.TotalValue += line.Value
	}

	switch {
	case out.TotalMinutes == 0 && burn.OverMinutes == 0:
		out.Reason = "Nothing to raise: the month is inside the retainer and inside the agreed scope."
	case out.TotalMinutes == 0:
		out.Reason = fmt.Sprintf("The retainer is over by %s, but all of it was work the agreement covers. "+
			"That is a conversation about the size of the retainer, not a change order.",
			FormatMinutes(burn.OverMinutes))
	case burn.Creep.Level == CreepFlag:
		out.Needed = true
		out.Reason = burn.Creep.Verdict
	case burn.OverMinutes > 0:
		out.Needed = true
		out.Reason = fmt.Sprintf("The retainer is over by %s and %s of the month was outside the agreed scope.",
			FormatMinutes(burn.OverMinutes), FormatMinutes(out.TotalMinutes))
	default:
		out.Reason = fmt.Sprintf("%s was logged outside the agreed scope, which is %s of the retainer — "+
			"under the %s you set for raising a change order. The draft is here if you want it anyway.",
			FormatMinutes(out.TotalMinutes), formatBP(burn.Creep.ShareBP), formatBP(burn.Creep.FlagBP))
	}

	out.Text = out.draft(burn)
	return out, nil
}

// draft writes the letter. Every figure in it comes from the burn, and the
// wording states what was logged rather than what it was worth to anybody:
// the client can check it against their own records, which is the only reason
// a change order is ever accepted.
func (co ChangeOrder) draft(burn Burn) string {
	var sb strings.Builder
	symbol := co.Currency.Symbol()

	if co.TotalMinutes == 0 {
		fmt.Fprintf(&sb, "No change order is needed for %s in %s.\n\n%s\n", co.Client, co.Period.Label(), co.Reason)
		return sb.String()
	}

	fmt.Fprintf(&sb, "Subject: %s — additional work outside the retainer, %s\n\n", co.Client, co.Period.Label())
	fmt.Fprintf(&sb, "Hello,\n\n")

	window := co.Period.Label()
	if !burn.Closed && !burn.Allowance.ActiveFrom.Zero() {
		window = fmt.Sprintf("%s to %s", burn.Allowance.ActiveFrom, co.AsOf)
	}

	if burn.Basis == Fee {
		fmt.Fprintf(&sb, "Your retainer for %s covers %s%s of work, which at %s%s an hour is %s.\n",
			co.Period.Label(), symbol, burn.AvailableValue.String(),
			symbol, Money(burn.RatePerHour).String(), FormatMinutes(burn.AvailableMinutes))
	} else {
		fmt.Fprintf(&sb, "Your retainer for %s covers %s.\n", co.Period.Label(), FormatMinutes(burn.AvailableMinutes))
	}
	if burn.CarryInMinutes > 0 {
		fmt.Fprintf(&sb, "That includes %s carried over from the previous month.\n", FormatMinutes(burn.CarryInMinutes))
	}
	fmt.Fprintf(&sb, "Over %s we logged %s against your account.\n\n", window, FormatMinutes(burn.LoggedMinutes))

	fmt.Fprintf(&sb, "Of that, %s falls outside the scope we agreed:\n\n", FormatMinutes(co.TotalMinutes))
	for _, line := range co.Lines {
		fmt.Fprintf(&sb, "  - %s — %s (%s)\n", line.Label, FormatMinutes(line.Minutes), line.Detail)
		fmt.Fprintf(&sb, "      %s%s\n", symbol, line.Value.String())
	}
	fmt.Fprintf(&sb, "\nTotal: %s at %s%s an hour = %s%s.\n\n",
		FormatMinutes(co.TotalMinutes), symbol, Money(co.RatePerHour).String(), symbol, co.TotalValue.String())

	if burn.OverMinutes > 0 {
		fmt.Fprintf(&sb, "With this work included, the retainer for %s is over by %s.\n\n",
			co.Period.Label(), FormatMinutes(burn.OverMinutes))
	} else {
		fmt.Fprintf(&sb, "The retainer itself still has %s left in it; this is about scope, not hours.\n\n",
			FormatMinutes(max0(burn.RemainingMinutes)))
	}

	sb.WriteString("We are happy to carry on with this work. Please confirm by reply and we will raise it as\n")
	sb.WriteString("an addition to this month's invoice, or let us know if you would rather we stopped and\n")
	sb.WriteString("brought it into the retainer scope from next month instead.\n\n")

	if co.Agency != "" {
		fmt.Fprintf(&sb, "%s\n", co.Agency)
	}
	return sb.String()
}
