package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/retainer-burn-scope-creep-meter/internal/retainer"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and a timesheet of a few thousand lines is well inside this.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading an agency's rate card.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/burn", s.handleBurn)
	s.mux.HandleFunc("GET /api/ledger", s.handleLedger)
	s.mux.HandleFunc("GET /api/change-order", s.handleChangeOrder)
	s.mux.HandleFunc("GET /api/change-order.txt", s.handleChangeOrderText)
	s.mux.HandleFunc("GET /api/board.csv", s.handleBoardCSV)
	s.mux.HandleFunc("GET /api/worklog.csv", s.handleWorkLogCSV)

	s.mux.HandleFunc("PUT /api/retainer", s.handlePutRetainer)
	s.mux.HandleFunc("DELETE /api/retainer", s.handleDeleteRetainer)
	s.mux.HandleFunc("PUT /api/entry", s.handlePutEntry)
	s.mux.HandleFunc("DELETE /api/entry", s.handleDeleteEntry)
	s.mux.HandleFunc("PUT /api/agency", s.handlePutAgency)
	s.mux.HandleFunc("POST /api/worklog.csv", s.handleImportWorkLog)
}

// ---------- reads ----------

type stateResponse struct {
	Today      retainer.Date       `json:"today"`
	Period     retainer.Period     `json:"period"`
	DataFile   string              `json:"dataFile"`
	Agency     string              `json:"agency"`
	Retainers  []retainer.Retainer `json:"retainers"`
	Entries    []retainer.Entry    `json:"entries"`
	Currencies []currencyInfo      `json:"currencies"`
	Defaults   defaultsInfo        `json:"defaults"`
}

type currencyInfo struct {
	Code      retainer.Currency `json:"code"`
	Symbol    string            `json:"symbol"`
	MinorName string            `json:"minorName"`
}

type defaultsInfo struct {
	WatchSharePct int `json:"watchSharePct"`
	FlagSharePct  int `json:"flagSharePct"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:     retainer.Today(),
		DataFile:  s.store.Path(),
		Retainers: []retainer.Retainer{},
		Entries:   []retainer.Entry{},
		Defaults: defaultsInfo{
			WatchSharePct: retainer.DefaultWatchSharePct,
			FlagSharePct:  retainer.DefaultFlagSharePct,
		},
	}
	out.Period = retainer.PeriodOf(out.Today)
	for _, c := range retainer.AllCurrencies() {
		out.Currencies = append(out.Currencies, currencyInfo{
			Code: c, Symbol: c.Symbol(), MinorName: c.MinorName(),
		})
	}
	s.store.Read(func(reg *retainer.Register) {
		out.Agency = reg.Agency
		out.Retainers = append(out.Retainers, reg.Retainers...)
		out.Entries = append(out.Entries, reg.Entries...)
	})
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	Period retainer.Period     `json:"period"`
	AsOf   retainer.Date       `json:"asOf"`
	Rows   []retainer.BoardRow `json:"rows"`
	Totals retainer.Totals     `json:"totals"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	period, asOf, err := scopeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{Period: period, AsOf: asOf, Rows: []retainer.BoardRow{}}
	var boardErr error
	s.store.Read(func(reg *retainer.Register) {
		rows, err := reg.Board(period, asOf)
		if err != nil {
			boardErr = err
			return
		}
		out.Rows = append(out.Rows, rows...)
	})
	if boardErr != nil {
		writeError(w, http.StatusBadRequest, boardErr)
		return
	}
	out.Totals = retainer.Summarise(period, out.Rows)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBurn(w http.ResponseWriter, r *http.Request) {
	period, asOf, err := scopeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	client := strings.TrimSpace(r.URL.Query().Get("client"))
	if client == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which client?"))
		return
	}
	var out retainer.Burn
	var burnErr error
	s.store.Read(func(reg *retainer.Register) {
		out, burnErr = reg.BurnFor(client, period, asOf)
	})
	if burnErr != nil {
		writeError(w, http.StatusNotFound, burnErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type ledgerResponse struct {
	Client string               `json:"client"`
	Rows   []retainer.LedgerRow `json:"rows"`
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	period, asOf, err := scopeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	client := strings.TrimSpace(r.URL.Query().Get("client"))
	out := ledgerResponse{Client: client, Rows: []retainer.LedgerRow{}}
	var ledgerErr error
	s.store.Read(func(reg *retainer.Register) {
		rows, err := reg.Ledger(client, period, asOf)
		if err != nil {
			ledgerErr = err
			return
		}
		out.Rows = append(out.Rows, rows...)
	})
	if ledgerErr != nil {
		writeError(w, http.StatusNotFound, ledgerErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// changeOrder reads the draft a request is asking for, shared by the JSON and
// the plain-text handlers so the two can never disagree.
func (s *Server) changeOrder(r *http.Request) (retainer.ChangeOrder, error) {
	period, asOf, err := scopeParams(r)
	if err != nil {
		return retainer.ChangeOrder{}, err
	}
	client := strings.TrimSpace(r.URL.Query().Get("client"))
	rate := retainer.Rate(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("rate")); raw != "" {
		parsed, err := retainer.ParseMoney(raw)
		if err != nil {
			return retainer.ChangeOrder{}, err
		}
		rate = parsed
	}
	var out retainer.ChangeOrder
	var coErr error
	s.store.Read(func(reg *retainer.Register) {
		out, coErr = reg.ChangeOrderFor(client, period, asOf, rate)
	})
	return out, coErr
}

func (s *Server) handleChangeOrder(w http.ResponseWriter, r *http.Request) {
	out, err := s.changeOrder(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleChangeOrderText(w http.ResponseWriter, r *http.Request) {
	out, err := s.changeOrder(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="change-order.txt"`)
	_, _ = io.WriteString(w, out.Text)
}

func (s *Server) handleBoardCSV(w http.ResponseWriter, r *http.Request) {
	period, asOf, err := scopeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rows []retainer.BoardRow
	var boardErr error
	s.store.Read(func(reg *retainer.Register) { rows, boardErr = reg.Board(period, asOf) })
	if boardErr != nil {
		writeError(w, http.StatusBadRequest, boardErr)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="retainer-burn.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	_ = retainer.WriteBoardCSV(w, rows)
}

func (s *Server) handleWorkLogCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="work-log.csv"`)
	s.store.Read(func(reg *retainer.Register) { _ = retainer.WriteWorkLogCSV(w, reg) })
}

// ---------- writes ----------

func (s *Server) handlePutRetainer(w http.ResponseWriter, r *http.Request) {
	var in retainer.Retainer
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved retainer.Retainer
	if err := s.store.Write(func(reg *retainer.Register) error {
		var err error
		saved, err = reg.PutRetainer(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type deleteRetainerResponse struct {
	Client         string `json:"client"`
	RemovedEntries int    `json:"removedEntries"`
}

func (s *Server) handleDeleteRetainer(w http.ResponseWriter, r *http.Request) {
	client := strings.TrimSpace(r.URL.Query().Get("client"))
	out := deleteRetainerResponse{Client: client}
	if err := s.store.Write(func(reg *retainer.Register) error {
		removed, ok := reg.RemoveRetainer(client)
		if !ok {
			return fmt.Errorf("there is no retainer for %q", client)
		}
		out.RemovedEntries = removed
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutEntry(w http.ResponseWriter, r *http.Request) {
	var in retainer.Entry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved retainer.Entry
	if err := s.store.Write(func(reg *retainer.Register) error {
		var err error
		saved, err = reg.PutEntry(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *retainer.Register) error {
		if !reg.RemoveEntry(id) {
			return fmt.Errorf("there is no work log line with the id %q", id)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type agencyRequest struct {
	Agency string `json:"agency"`
}

func (s *Server) handlePutAgency(w http.ResponseWriter, r *http.Request) {
	var in agencyRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *retainer.Register) error {
		reg.Agency = strings.TrimSpace(in.Agency)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Mode     string   `json:"mode"`
	Imported int      `json:"imported"`
	Entries  int      `json:"entries"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportWorkLog(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	imported, warnings, err := retainer.ReadWorkLogCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "merge"
	}
	out := importResponse{Mode: mode, Warnings: warnings, Imported: len(imported)}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}

	switch mode {
	case "replace":
		more, err := s.store.ReplaceWorkLog(imported)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		out.Warnings = append(out.Warnings, more...)
	case "merge":
		if err := s.store.Write(func(reg *retainer.Register) error {
			for _, entry := range imported {
				if _, err := reg.PutEntry(entry); err != nil {
					out.Warnings = append(out.Warnings, err.Error())
				}
			}
			return nil
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"merge\" or \"replace\"", mode))
		return
	}

	s.store.Read(func(reg *retainer.Register) { out.Entries = len(reg.Entries) })
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

// scopeParams reads the month and the day every read is answered for. An
// absent month is this one and an absent day is today, which is what the
// interface asks for when it first loads.
func scopeParams(r *http.Request) (retainer.Period, retainer.Date, error) {
	query := r.URL.Query()
	today := retainer.Today()

	asOf := today
	if raw := strings.TrimSpace(query.Get("asOf")); raw != "" {
		parsed, err := retainer.ParseDate(raw)
		if err != nil {
			return retainer.Period{}, retainer.Date{}, err
		}
		if !parsed.Zero() {
			asOf = parsed
		}
	}

	period := retainer.PeriodOf(asOf)
	if raw := strings.TrimSpace(query.Get("period")); raw != "" {
		parsed, err := retainer.ParsePeriod(raw)
		if err != nil {
			return retainer.Period{}, retainer.Date{}, err
		}
		if !parsed.Zero() {
			period = parsed
		}
	}
	return period, asOf, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
