package retainer

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone. A work log is kept in
// days, and a retainer period runs from a date to a date; the hour somebody
// pressed the button is of no interest to anybody.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// NewDate builds a date.
func NewDate(year int, month time.Month, day int) Date {
	return Date{Year: year, Month: month, Day: day}
}

// Today is the local calendar day.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// Zero reports whether the date was left blank.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String is the ISO form, which is also what goes in a CSV and in JSON.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// Time is the date at midnight UTC, used only for day arithmetic.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Before, After and Equal compare two days.
func (d Date) Before(other Date) bool { return d.Time().Before(other.Time()) }
func (d Date) After(other Date) bool  { return d.Time().After(other.Time()) }
func (d Date) Equal(other Date) bool  { return d == other }

// OnOrAfter and OnOrBefore read better than negating the above at call sites
// where a boundary day counts as inside.
func (d Date) OnOrAfter(other Date) bool  { return !d.Before(other) }
func (d Date) OnOrBefore(other Date) bool { return !d.After(other) }

// AddDays moves a date by whole days.
func (d Date) AddDays(days int) Date {
	t := d.Time().AddDate(0, 0, days)
	return NewDate(t.Year(), t.Month(), t.Day())
}

// DaysUntil counts days from d to other, negative when other is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.Time().Sub(d.Time()).Hours() / 24)
}

// ParseDate reads an ISO date, treating an empty string as a blank date so a
// form field that was not filled in does not become an error.
func ParseDate(raw string) (Date, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return Date{}, nil
	}
	t, err := time.Parse("2006-01-02", text)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in the form YYYY-MM-DD", raw)
	}
	return NewDate(t.Year(), t.Month(), t.Day()), nil
}

// MarshalJSON writes a date as an ISO string.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads a date from an ISO string or from the object form an
// older data file may hold.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		parsed, err := ParseDate(text)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var object struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return fmt.Errorf("%s is not a date", raw)
	}
	*d = Date{Year: object.Year, Month: object.Month, Day: object.Day}
	return nil
}

// Period is a retainer month: the unit a retainer is contracted, burned and
// argued about in. Every retainer this tool handles runs monthly, because that
// is what a retainer is; a quarterly engagement is entered as three months.
type Period struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
}

// PeriodOf is the month a date falls in.
func PeriodOf(d Date) Period { return Period{Year: d.Year, Month: d.Month} }

// String is the form used in URLs, CSVs and JSON: "2026-11".
func (p Period) String() string { return fmt.Sprintf("%04d-%02d", p.Year, int(p.Month)) }

// Label is the form shown to a person: "November 2026".
func (p Period) Label() string { return fmt.Sprintf("%s %d", p.Month.String(), p.Year) }

// Zero reports whether the period was left blank.
func (p Period) Zero() bool { return p.Year == 0 }

// MarshalJSON and UnmarshalJSON keep a period as "2026-11" on the wire.
func (p Period) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

func (p *Period) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return fmt.Errorf("%s is not a period", raw)
	}
	parsed, err := ParsePeriod(text)
	if err != nil {
		return err
	}
	*p = parsed
	return nil
}

// ParsePeriod reads "2026-11", and also accepts a full date so a caller can
// pass the day it cares about and get that day's month.
func ParsePeriod(raw string) (Period, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return Period{}, nil
	}
	if date, err := ParseDate(text); err == nil && !date.Zero() {
		return PeriodOf(date), nil
	}
	year, month, found := strings.Cut(text, "-")
	if !found {
		return Period{}, fmt.Errorf("%q is not a month in the form YYYY-MM", raw)
	}
	y, err := strconv.Atoi(year)
	if err != nil || y < 1900 || y > 2200 {
		return Period{}, fmt.Errorf("%q is not a month this tool will work on", raw)
	}
	m, err := strconv.Atoi(month)
	if err != nil || m < 1 || m > 12 {
		return Period{}, fmt.Errorf("%q is not a month in the form YYYY-MM", raw)
	}
	return Period{Year: y, Month: time.Month(m)}, nil
}

// Start is the first day of the period.
func (p Period) Start() Date { return NewDate(p.Year, p.Month, 1) }

// End is the last day of the period.
func (p Period) End() Date {
	t := p.Start().Time().AddDate(0, 1, -1)
	return NewDate(t.Year(), t.Month(), t.Day())
}

// Days is the number of calendar days in the period.
func (p Period) Days() int { return p.End().Day }

// Contains reports whether a day falls in the period.
func (p Period) Contains(d Date) bool { return PeriodOf(d) == p }

// Next and Prev step a month at a time.
func (p Period) Next() Period {
	t := p.Start().Time().AddDate(0, 1, 0)
	return Period{Year: t.Year(), Month: t.Month()}
}

func (p Period) Prev() Period {
	t := p.Start().Time().AddDate(0, -1, 0)
	return Period{Year: t.Year(), Month: t.Month()}
}

// Before and After order two periods.
func (p Period) Before(other Period) bool { return p.Start().Before(other.Start()) }
func (p Period) After(other Period) bool  { return p.Start().After(other.Start()) }

// MonthsUntil counts whole months from p to other, negative when other is
// earlier. Used to cap how far the rollover chain is walked.
func (p Period) MonthsUntil(other Period) int {
	return (other.Year-p.Year)*12 + int(other.Month) - int(p.Month)
}
