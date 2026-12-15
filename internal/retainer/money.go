package retainer

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in the minor unit of its currency: paise for the rupee,
// centavos for the peso. Every amount in this tool is an int64 of minor units
// from the moment it is parsed to the moment it is printed. No binary float
// ever touches a figure that somebody is going to invoice.
type Money int64

// Currency is the currency a retainer is written in. An agency bills one
// client in one currency; the tool does not convert between them and has no
// exchange rate in it.
type Currency string

const (
	// INR is the Indian rupee, 100 paise.
	INR Currency = "INR"
	// PHP is the Philippine peso, 100 centavos.
	PHP Currency = "PHP"
)

// AllCurrencies lists what the tool knows, for the interface's dropdown.
func AllCurrencies() []Currency { return []Currency{INR, PHP} }

// Symbol is what goes in front of an amount.
func (c Currency) Symbol() string {
	switch c {
	case INR:
		return "₹"
	case PHP:
		return "₱"
	default:
		return ""
	}
}

// MinorName is what the hundredth of the unit is called, used in the
// interface so nobody wonders whether a figure is rupees or paise.
func (c Currency) MinorName() string {
	switch c {
	case INR:
		return "paise"
	case PHP:
		return "centavos"
	default:
		return "minor units"
	}
}

// Valid reports whether this is a currency the tool handles.
func (c Currency) Valid() bool {
	return c == INR || c == PHP
}

// ParseCurrency reads a currency code, defaulting to the rupee when the field
// was left out by an older data file.
func ParseCurrency(raw string) (Currency, error) {
	switch Currency(strings.ToUpper(strings.TrimSpace(raw))) {
	case "":
		return INR, nil
	case INR:
		return INR, nil
	case PHP:
		return PHP, nil
	}
	return "", fmt.Errorf("%q is not a currency this tool handles: use INR or PHP", raw)
}

// ParseMoney reads a major-unit amount typed by a person — "45000",
// "45,000.50", "₱12 500" — and returns it in minor units. It accepts at most
// two decimal places, because a third would have to be rounded away and an
// amount somebody typed is not the tool's to round.
func ParseMoney(raw string) (Money, error) {
	text := strings.TrimSpace(raw)
	for _, strip := range []string{",", " ", " ", "₹", "₱", "Rs.", "Rs", "INR", "PHP", "P"} {
		text = strings.ReplaceAll(text, strip, "")
	}
	if text == "" {
		return 0, nil
	}
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")

	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	var minor int64
	if hasFrac {
		switch len(frac) {
		case 0:
			// "45." is a typing accident, not a third decimal place.
		case 1:
			frac += "0"
			fallthrough
		case 2:
			minor, err = strconv.ParseInt(frac, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("%q is not an amount", raw)
			}
		default:
			return 0, fmt.Errorf("%q has more than two decimal places; amounts here go to the paisa or centavo and no further", raw)
		}
	}
	if units > (1<<62)/100 {
		return 0, fmt.Errorf("%q is larger than this tool will hold", raw)
	}
	total := units*100 + minor
	if negative {
		total = -total
	}
	return Money(total), nil
}

// String prints an amount in major units with two decimal places and no
// currency symbol: "45000.00". The interface adds the symbol, because the
// symbol belongs to the retainer and not to the number.
func (m Money) String() string {
	negative := m < 0
	value := int64(m)
	if negative {
		value = -value
	}
	out := fmt.Sprintf("%d.%02d", value/100, value%100)
	if negative {
		return "-" + out
	}
	return out
}

// MarshalJSON sends an amount as a JSON number of minor units, and the
// interface formats it. Sending "45000.00" as a string would invite the page
// to parse it back into a float, which is the mistake this type exists to
// prevent.
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(int64(m)) }

// UnmarshalJSON accepts minor units as a number, or a major-unit amount as a
// string, so a hand-edited data file and the interface both work.
func (m *Money) UnmarshalJSON(raw []byte) error {
	var minor int64
	if err := json.Unmarshal(raw, &minor); err == nil {
		*m = Money(minor)
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return errors.New("an amount must be a number of minor units or a quoted amount")
	}
	parsed, err := ParseMoney(text)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// Rate is a charge-out rate per hour, held in minor units like any other
// amount. An agency's rate card is per hour; the work log is per minute.
type Rate = Money

// ValueOfMinutes converts logged time to money at an hourly rate, rounding to
// the nearest minor unit with halves going away from zero. A fifteen-minute
// slice of a rate that is not divisible by four has to land somewhere, and
// half-up is what an invoice clerk does by hand.
func ValueOfMinutes(rate Rate, minutes int) Money {
	if minutes == 0 || rate == 0 {
		return 0
	}
	product := int64(rate) * int64(minutes)
	negative := product < 0
	if negative {
		product = -product
	}
	// (product/60) rounded half-up, in integers.
	rounded := (product*2 + 60) / 120
	if negative {
		return Money(-rounded)
	}
	return Money(rounded)
}

// MinutesForValue converts a contracted fee into the hours it buys at a rate,
// truncating to the whole minute. Truncation is deliberate: a retainer should
// not claim a minute of allowance that the fee does not cover.
func MinutesForValue(rate Rate, value Money) (int, error) {
	if rate <= 0 {
		return 0, errors.New("a fee-based retainer needs a charge-out rate above zero, so the tool can say how many hours the fee buys")
	}
	if value < 0 {
		return 0, errors.New("a contracted fee cannot be negative")
	}
	return int(int64(value) * 60 / int64(rate)), nil
}

// FormatMinutes prints a duration the way an account manager says it: "12h
// 30m", "45m", "0m". Hours are not rounded away, because a retainer argument
// is usually about the last two hours.
func FormatMinutes(minutes int) string {
	negative := minutes < 0
	if negative {
		minutes = -minutes
	}
	var out string
	switch {
	case minutes >= 60 && minutes%60 == 0:
		out = fmt.Sprintf("%dh", minutes/60)
	case minutes >= 60:
		out = fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
	default:
		out = fmt.Sprintf("%dm", minutes)
	}
	if negative {
		return "-" + out
	}
	return out
}

// ParseMinutes reads a duration a person typed. It accepts plain hours
// ("1.5", "2"), hours and minutes ("1h 30m", "1h30"), bare minutes ("90m")
// and a clock-style "1:30". Hours with a fraction are converted exactly to
// minutes, and anything finer than a minute is refused rather than rounded.
func ParseMinutes(raw string) (int, error) {
	text := strings.ToLower(strings.TrimSpace(raw))
	text = strings.ReplaceAll(text, " ", "")
	if text == "" {
		return 0, nil
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%q is negative; log time as a positive duration", raw)
	}

	// 1:30
	if before, after, found := strings.Cut(text, ":"); found {
		hours, err := strconv.Atoi(orZero(before))
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		mins, err := strconv.Atoi(orZero(after))
		if err != nil || mins >= 60 {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		return hours*60 + mins, nil
	}

	// 1h30m, 1h, 90m, 1h30
	if before, after, found := strings.Cut(text, "h"); found {
		hoursPart := orZero(before)
		minsPart := strings.TrimSuffix(orZero(after), "m")
		total, err := hoursToMinutes(hoursPart)
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		mins, err := strconv.Atoi(orZero(minsPart))
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		return total + mins, nil
	}
	if trimmed, found := strings.CutSuffix(text, "m"); found {
		mins, err := strconv.Atoi(orZero(trimmed))
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		return mins, nil
	}
	return hoursToMinutes(text)
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// hoursToMinutes converts a decimal number of hours into whole minutes
// exactly, refusing anything that is not a whole number of minutes.
func hoursToMinutes(text string) (int, error) {
	whole, frac, hasFrac := strings.Cut(text, ".")
	hours, err := strconv.Atoi(orZero(whole))
	if err != nil {
		return 0, fmt.Errorf("%q is not a number of hours", text)
	}
	if !hasFrac || frac == "" {
		return hours * 60, nil
	}
	// A fraction of an hour is exact in minutes only to two places at most
	// (0.25h = 15m, 0.01h = 36s is not). Scale to a sixtieth and insist it
	// divides.
	if len(frac) > 6 {
		return 0, fmt.Errorf("%q is finer than a minute", text)
	}
	scale := int64(1)
	for range frac {
		scale *= 10
	}
	fraction, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number of hours", text)
	}
	numerator := fraction * 60
	if numerator%scale != 0 {
		return 0, fmt.Errorf("%q is not a whole number of minutes; type it as hours and minutes instead, like 1h 20m", text)
	}
	return hours*60 + int(numerator/scale), nil
}
