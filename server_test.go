package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/retainer-burn-scope-creep-meter/internal/retainer"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	var ui fs.FS = fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>test</title>")},
	}
	return NewServer(store, ui), store
}

func do(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status %d, want %d; body: %s", rec.Code, want, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("Unmarshal %s: %v", rec.Body.String(), err)
	}
	return out
}

// seed puts a retainer and a month of work on the register through the API,
// which is how the interface does it.
func seed(t *testing.T, s *Server) {
	t.Helper()
	rec := do(t, s, "PUT", "/api/retainer", sampleRetainer())
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/retainer: %d %s", rec.Code, rec.Body.String())
	}
	for _, e := range []retainer.Entry{
		{Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 3), Minutes: 480,
			ScopeRef: "monthly seo report", Task: "October report"},
		{Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 8), Minutes: 300,
			Task: "Landing page rebuild"},
		{Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 9), Minutes: 240,
			ScopeRef: "account management", Task: "Calls"},
	} {
		if rec := do(t, s, "PUT", "/api/entry", e); rec.Code != http.StatusOK {
			t.Fatalf("PUT /api/entry: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestStateEndpoint(t *testing.T) {
	s, store := newTestServer(t)
	seed(t, s)

	out := decode[stateResponse](t, do(t, s, "GET", "/api/state", nil), http.StatusOK)
	if out.DataFile != store.Path() {
		t.Errorf("DataFile = %q, want %q", out.DataFile, store.Path())
	}
	if len(out.Retainers) != 1 || len(out.Entries) != 3 {
		t.Errorf("state = %d retainers, %d entries", len(out.Retainers), len(out.Entries))
	}
	if len(out.Currencies) != 2 {
		t.Errorf("currencies = %+v", out.Currencies)
	}
	if out.Defaults.FlagSharePct != retainer.DefaultFlagSharePct {
		t.Errorf("defaults = %+v", out.Defaults)
	}
	if out.Period.Zero() {
		t.Error("the state should name the month the interface opens on")
	}
}

func TestBurnEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	out := decode[retainer.Burn](t,
		do(t, s, "GET", "/api/burn?client=Meridian+Foods&period=2026-11&asOf=2026-11-30", nil), http.StatusOK)

	if out.CountedMinutes != 1020 {
		t.Errorf("CountedMinutes = %d, want 1020", out.CountedMinutes)
	}
	if out.AvailableMinutes != 2400 {
		t.Errorf("AvailableMinutes = %d, want 2400", out.AvailableMinutes)
	}
	if out.Creep.UnscopedMinutes != 300 {
		t.Errorf("UnscopedMinutes = %d, want 300", out.Creep.UnscopedMinutes)
	}
	if out.Creep.Level != retainer.CreepFlag {
		t.Errorf("Level = %q, want flag", out.Creep.Level)
	}
	if out.Headline == "" {
		t.Error("the burn came back without its sentence")
	}
	// Money has to arrive as minor units, not as a formatted string the
	// page would have to parse back into a float.
	var raw map[string]any
	if err := json.Unmarshal(do(t, s, "GET",
		"/api/burn?client=Meridian+Foods&period=2026-11", nil).Body.Bytes(), &raw); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, ok := raw["ratePerHour"].(float64); !ok || got != 250000 {
		t.Errorf("ratePerHour on the wire = %v, want 250000", raw["ratePerHour"])
	}
}

func TestBurnEndpointErrors(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	cases := []struct {
		target string
		want   int
	}{
		{target: "/api/burn?period=2026-11", want: http.StatusBadRequest},
		{target: "/api/burn?client=Nobody&period=2026-11", want: http.StatusNotFound},
		{target: "/api/burn?client=Meridian+Foods&period=nonsense", want: http.StatusBadRequest},
		{target: "/api/burn?client=Meridian+Foods&asOf=23-11-2026", want: http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := do(t, s, "GET", tc.target, nil)
		if rec.Code != tc.want {
			t.Errorf("GET %s = %d, want %d (%s)", tc.target, rec.Code, tc.want, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("GET %s returned no error message: %s", tc.target, rec.Body.String())
		}
	}
}

func TestBoardEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	quiet := sampleRetainer()
	quiet.Client = "Quiet Client"
	if rec := do(t, s, "PUT", "/api/retainer", quiet); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %s", rec.Body.String())
	}

	out := decode[boardResponse](t, do(t, s, "GET", "/api/board?period=2026-11&asOf=2026-11-30", nil), http.StatusOK)
	if len(out.Rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(out.Rows))
	}
	if out.Rows[0].Client != "Meridian Foods" {
		t.Errorf("the client with the creep should be first, got %s", out.Rows[0].Client)
	}
	if out.Totals.Clients != 2 || out.Totals.CreepMinutes != 300 {
		t.Errorf("totals = %+v", out.Totals)
	}
}

func TestLedgerEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	r := sampleRetainer()
	r.StartsOn = retainer.NewDate(2026, time.September, 1)
	r.Rollover = true
	if rec := do(t, s, "PUT", "/api/retainer", r); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %s", rec.Body.String())
	}
	if rec := do(t, s, "PUT", "/api/entry", retainer.Entry{
		Client: "Meridian Foods", On: retainer.NewDate(2026, time.September, 10),
		Minutes: 600, ScopeRef: "account management", Task: "September",
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %s", rec.Body.String())
	}

	out := decode[ledgerResponse](t, do(t, s, "GET", "/api/ledger?client=Meridian+Foods&period=2026-11", nil), http.StatusOK)
	if len(out.Rows) != 3 {
		t.Fatalf("got %d ledger rows, want September to November", len(out.Rows))
	}
	if out.Rows[2].CarryInMinutes != 1800+2400 {
		t.Errorf("November carried in %d, want 30h plus a whole unused October", out.Rows[2].CarryInMinutes)
	}

	if rec := do(t, s, "GET", "/api/ledger?client=Nobody", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown client on the ledger = %d", rec.Code)
	}
}

func TestChangeOrderEndpoints(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	out := decode[retainer.ChangeOrder](t,
		do(t, s, "GET", "/api/change-order?client=Meridian+Foods&period=2026-11&asOf=2026-11-30", nil),
		http.StatusOK)
	if !out.Needed {
		t.Errorf("5h out of scope on a 40h retainer should be raised: %s", out.Reason)
	}
	if out.TotalMinutes != 300 || out.TotalValue != 1750000 {
		t.Errorf("totals = %d minutes, %s", out.TotalMinutes, out.TotalValue)
	}

	// The same draft at a rate agreed on the call.
	atTwoThousand := decode[retainer.ChangeOrder](t,
		do(t, s, "GET", "/api/change-order?client=Meridian+Foods&period=2026-11&rate=2000", nil),
		http.StatusOK)
	if atTwoThousand.TotalValue != 1000000 {
		t.Errorf("at ₹2,000 an hour, 5h = %s, want 10000.00", atTwoThousand.TotalValue)
	}

	rec := do(t, s, "GET", "/api/change-order.txt?client=Meridian+Foods&period=2026-11&asOf=2026-11-30", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("change-order.txt = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "Landing page rebuild") {
		t.Errorf("draft:\n%s", rec.Body.String())
	}

	if rec := do(t, s, "GET", "/api/change-order?client=Meridian+Foods&rate=not-money", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a rate that is not an amount = %d", rec.Code)
	}
}

func TestWorkLogCSVRoundTripOverHTTP(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	rec := do(t, s, "GET", "/api/worklog.csv", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("worklog.csv = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q", ct)
	}
	exported := rec.Body.String()

	// Replacing with what we just exported has to leave the figures alone.
	before := decode[retainer.Burn](t,
		do(t, s, "GET", "/api/burn?client=Meridian+Foods&period=2026-11&asOf=2026-11-30", nil), http.StatusOK)

	req := httptest.NewRequest("POST", "/api/worklog.csv?mode=replace", strings.NewReader(exported))
	post := httptest.NewRecorder()
	s.ServeHTTP(post, req)
	imported := decode[importResponse](t, post, http.StatusOK)
	if imported.Imported != 3 || imported.Entries != 3 || len(imported.Warnings) != 0 {
		t.Fatalf("import = %+v", imported)
	}

	after := decode[retainer.Burn](t,
		do(t, s, "GET", "/api/burn?client=Meridian+Foods&period=2026-11&asOf=2026-11-30", nil), http.StatusOK)
	if before.CountedMinutes != after.CountedMinutes || before.Creep.CreepMinutes != after.Creep.CreepMinutes {
		t.Errorf("the figures moved over an export and re-import: %+v then %+v",
			before.CountedMinutes, after.CountedMinutes)
	}
}

func TestImportWarnsAboutLinesItCannotUse(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	csv := "date,client,scope,task,minutes\n" +
		"2026-11-12,Meridian Foods,,A good line,60\n" +
		"2026-11-13,Someone Else,,No agreement for them,60\n"
	req := httptest.NewRequest("POST", "/api/worklog.csv", strings.NewReader(csv))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	out := decode[importResponse](t, rec, http.StatusOK)
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Someone Else") {
		t.Fatalf("warnings = %v", out.Warnings)
	}
	if out.Entries != 4 {
		t.Errorf("entries after a merge = %d, want the 3 seeded plus 1", out.Entries)
	}
}

func TestImportRejectsAnUnknownMode(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	req := httptest.NewRequest("POST", "/api/worklog.csv?mode=sideways",
		strings.NewReader("date,client,task,minutes\n2026-11-12,Meridian Foods,Work,60\n"))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mode=sideways = %d", rec.Code)
	}
}

func TestBoardCSVEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	rec := do(t, s, "GET", "/api/board.csv?period=2026-11&asOf=2026-11-30", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("board.csv = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "client,period,status") || !strings.Contains(body, "Meridian Foods") {
		t.Errorf("board CSV:\n%s", body)
	}
}

func TestWriteEndpointsValidate(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)

	cases := []struct {
		name   string
		method string
		target string
		body   any
		want   int
	}{
		{name: "a retainer with no client", method: "PUT", target: "/api/retainer",
			body: retainer.Retainer{ContractedMinutes: 600}, want: http.StatusBadRequest},
		{name: "an entry for a client with no agreement", method: "PUT", target: "/api/entry",
			body: retainer.Entry{Client: "Nobody", On: retainer.NewDate(2026, time.November, 3),
				Minutes: 60, Task: "Work"}, want: http.StatusBadRequest},
		{name: "an entry with a scope item that is not in the agreement", method: "PUT", target: "/api/entry",
			body: retainer.Entry{Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 3),
				Minutes: 60, ScopeRef: "invented", Task: "Work"}, want: http.StatusBadRequest},
		{name: "deleting a client who is not there", method: "DELETE", target: "/api/retainer?client=Nobody",
			want: http.StatusNotFound},
		{name: "deleting a line that is not there", method: "DELETE", target: "/api/entry?id=e999",
			want: http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, s, tc.method, tc.target, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d, want %d (%s)", tc.method, tc.target, rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestUnknownFieldsAreRefused(t *testing.T) {
	// A field the server does not know is a field the interface thinks it is
	// setting and is not. Better a loud 400 than a silent default.
	s, _ := newTestServer(t)
	req := httptest.NewRequest("PUT", "/api/retainer",
		strings.NewReader(`{"client":"X","contractedMinutes":600,"contractedHours":40}`))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestDeleteRetainerReportsWhatWentWithIt(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	out := decode[deleteRetainerResponse](t,
		do(t, s, "DELETE", "/api/retainer?client=Meridian+Foods", nil), http.StatusOK)
	if out.RemovedEntries != 3 {
		t.Fatalf("RemovedEntries = %d, want 3", out.RemovedEntries)
	}
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", nil), http.StatusOK)
	if len(state.Retainers) != 0 || len(state.Entries) != 0 {
		t.Fatalf("state after the delete = %+v", state)
	}
}

func TestPutAgencyReturnsTheNewState(t *testing.T) {
	s, _ := newTestServer(t)
	out := decode[stateResponse](t,
		do(t, s, "PUT", "/api/agency", agencyRequest{Agency: "  Tanglaw Studio  "}), http.StatusOK)
	if out.Agency != "Tanglaw Studio" {
		t.Fatalf("Agency = %q", out.Agency)
	}
}

func TestTheInterfaceIsServedAndCarriesTheSafetyHeaders(t *testing.T) {
	s, _ := newTestServer(t)
	rec := do(t, s, "GET", "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestTheEmbeddedInterfaceIsThere(t *testing.T) {
	// The binary ships its own UI. If the embed directive stops matching,
	// everything still compiles and the tool serves nothing.
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatalf("fs.Sub: %v", err)
	}
	for _, name := range []string{"index.html", "assets/app.js", "assets/app.css", "assets/style.css"} {
		if _, err := fs.Stat(ui, name); err != nil {
			t.Errorf("the binary does not carry %s: %v", name, err)
		}
	}
}
