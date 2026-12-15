package retainer

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The work log is the one thing an agency already has somewhere else —
// in a spreadsheet, in a timesheet tool, in somebody's notebook. It comes in
// and goes out as CSV so this tool never becomes the only place the hours
// live.

// workLogHeader is the column order written on export and expected, in any
// order, on import.
var workLogHeader = []string{"date", "client", "scope", "task", "minutes", "who", "billed", "note"}

// WriteWorkLogCSV writes the whole work log.
func WriteWorkLogCSV(w io.Writer, reg *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write(workLogHeader); err != nil {
		return err
	}
	for _, e := range reg.Entries {
		scope := e.ScopeRef
		if agreement, ok := reg.Find(e.Client); ok {
			if item, found := agreement.ScopeItemFor(e.ScopeRef); found {
				scope = item.Label
			}
		}
		if err := out.Write([]string{
			e.On.String(), e.Client, scope, e.Task,
			fmt.Sprintf("%d", e.Minutes), e.Who, yesNo(e.Billed), e.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// ReadWorkLogCSV reads a work log. A row that cannot be used produces a
// warning naming the line and the rest of the file still imports: a
// hand-kept timesheet always has a blank row or a total line in it somewhere,
// and refusing the whole file over one of them helps nobody.
func ReadWorkLogCSV(r io.Reader) (entries []Entry, warnings []string, err error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	// The rows are read one at a time rather than with ReadAll so that
	// FieldPos can give the line number in the file itself. A blank row in
	// the middle of a hand-kept timesheet is skipped by the CSV reader, and
	// counting records instead would send somebody to the wrong line of
	// their own spreadsheet.
	header, err := reader.Read()
	if err == io.EOF {
		return nil, nil, errors.New("that file is empty")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("that file is not readable as CSV: %w", err)
	}
	index, err := headerIndex(header)
	if err != nil {
		return nil, nil, err
	}

	entries = []Entry{}
	warnings = []string{}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		line, _ := reader.FieldPos(0)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if blankRow(row) {
			continue
		}
		entry, err := entryFromRow(row, index)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 && len(warnings) == 0 {
		return nil, nil, errors.New("that file has a header but no work log lines")
	}
	return entries, warnings, nil
}

func headerIndex(header []string) (map[string]int, error) {
	index := map[string]int{}
	for i, cell := range header {
		key := strings.ToLower(strings.TrimSpace(cell))
		switch key {
		case "date", "on", "day":
			index["date"] = i
		case "client", "account":
			index["client"] = i
		case "scope", "scope item", "scoperef", "deliverable":
			index["scope"] = i
		case "task", "work", "description", "what":
			index["task"] = i
		case "minutes", "mins", "duration", "time":
			index["minutes"] = i
		case "hours", "hrs":
			index["hours"] = i
		case "who", "person", "staff", "by":
			index["who"] = i
		case "billed", "invoiced":
			index["billed"] = i
		case "note", "notes", "comment":
			index["note"] = i
		}
	}
	for _, required := range []string{"date", "client", "task"} {
		if _, ok := index[required]; !ok {
			return nil, fmt.Errorf("the file needs a %q column; the columns this tool writes are: %s",
				required, strings.Join(workLogHeader, ", "))
		}
	}
	if _, ok := index["minutes"]; !ok {
		if _, ok := index["hours"]; !ok {
			return nil, errors.New("the file needs a \"minutes\" column, or an \"hours\" one")
		}
	}
	return index, nil
}

func entryFromRow(row []string, index map[string]int) (Entry, error) {
	cell := func(key string) string {
		i, ok := index[key]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	on, err := ParseDate(cell("date"))
	if err != nil {
		return Entry{}, err
	}
	// A bare number under "minutes" is minutes; a bare number under "hours"
	// is hours. Anything with a unit in it ("1h 30m", "1:30", "90m") says
	// what it is and ParseMinutes reads it either way.
	minutes := 0
	if raw := cell("minutes"); raw != "" {
		if whole, convErr := strconv.Atoi(raw); convErr == nil {
			minutes = whole
		} else if minutes, err = ParseMinutes(raw); err != nil {
			return Entry{}, err
		}
	} else if raw := cell("hours"); raw != "" {
		if minutes, err = ParseMinutes(raw); err != nil {
			return Entry{}, err
		}
	}

	entry := Entry{
		Client:   cell("client"),
		On:       on,
		Minutes:  minutes,
		ScopeRef: cell("scope"),
		Task:     cell("task"),
		Who:      cell("who"),
		Note:     cell("note"),
		Billed:   truthy(cell("billed")),
	}
	if err := entry.Validate(); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func blankRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func truthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "y", "yes", "true", "1", "billed", "invoiced":
		return true
	}
	return false
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// WriteBoardCSV writes the portfolio view for a month: one line per client,
// the way an owner would want it in front of them at a Monday meeting.
func WriteBoardCSV(w io.Writer, rows []BoardRow) error {
	out := csv.NewWriter(w)
	header := []string{
		"client", "period", "status", "basis", "currency",
		"contracted", "carried in", "available", "logged", "billed separately", "counted",
		"remaining", "over", "burn %", "projected %", "out of scope", "creep %", "creep level",
		"change order value", "carried out",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		contracted := FormatMinutes(row.ContractedMinutes)
		if row.Basis == Fee {
			contracted = row.ContractedValue.String()
		}
		if err := out.Write([]string{
			row.Client, row.Period.String(), string(row.Status), string(row.Basis), string(row.Currency),
			contracted,
			FormatMinutes(row.CarryInMinutes),
			FormatMinutes(row.AvailableMinutes),
			FormatMinutes(row.LoggedMinutes),
			FormatMinutes(row.BilledMinutes),
			FormatMinutes(row.CountedMinutes),
			FormatMinutes(max0(row.RemainingMinutes)),
			FormatMinutes(row.OverMinutes),
			formatBP(row.BurnBP),
			formatBP(row.ProjectedBP),
			FormatMinutes(row.Creep.CreepMinutes),
			formatBP(row.Creep.ShareBP),
			string(row.Creep.Level),
			row.Creep.ChangeOrderValue.String(),
			FormatMinutes(row.CarryOutMinutes),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
