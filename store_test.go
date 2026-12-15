package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/retainer-burn-scope-creep-meter/internal/retainer"
)

func sampleRetainer() retainer.Retainer {
	return retainer.Retainer{
		Client:                 "Meridian Foods",
		Currency:               retainer.INR,
		Basis:                  retainer.Hours,
		RatePerHour:            250000,
		ContractedMinutes:      40 * 60,
		ChangeOrderRatePerHour: 350000,
		StartsOn:               retainer.NewDate(2026, time.January, 1),
		Scope: []retainer.ScopeItem{
			{Label: "Monthly SEO report", AllowanceMinutes: 8 * 60},
			{Label: "Account management"},
		},
	}
}

func TestOpenStoreOnAMissingFileLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening a register that does not exist should not create one")
	}
	var clients int
	store.Read(func(reg *retainer.Register) { clients = len(reg.Retainers) })
	if clients != 0 {
		t.Fatalf("a fresh register has %d clients", clients)
	}
}

func TestStoreSavesAtomicallyAndReloads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(reg *retainer.Register) error {
		reg.Agency = "Tanglaw Studio"
		_, err := reg.PutRetainer(sampleRetainer())
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := store.Write(func(reg *retainer.Register) error {
		_, err := reg.PutEntry(retainer.Entry{
			Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 3),
			Minutes: 480, ScopeRef: "monthly seo report", Task: "October report",
		})
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the data file is %v; an agency's rate card is owner-only", info.Mode().Perm())
	}

	// No temporary file should be left beside it.
	names, err := filepath.Glob(filepath.Join(dir, "*.tmp-*"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(names) != 0 {
		t.Errorf("temporary files were left behind: %v", names)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	var agency string
	var clients, entries int
	reopened.Read(func(reg *retainer.Register) {
		agency = reg.Agency
		clients = len(reg.Retainers)
		entries = len(reg.Entries)
	})
	if agency != "Tanglaw Studio" || clients != 1 || entries != 1 {
		t.Fatalf("reloaded %q with %d clients and %d entries", agency, clients, entries)
	}
}

func TestStoreDoesNotSaveARejectedEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(reg *retainer.Register) error {
		_, err := reg.PutRetainer(retainer.Retainer{Client: "  "})
		return err
	}); err == nil {
		t.Fatal("a retainer with no client should be refused")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a rejected edit should not have written a file")
	}
}

func TestOpenStoreRejectsAFileThatIsNotJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte("client,hours\nMeridian,40\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a CSV handed to -data should be refused, not silently ignored")
	}
}

func TestOpenStoreOnAnEmptyFileStartsFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("OpenStore on an empty file: %v", err)
	}
}

func TestStoredMoneyIsMinorUnits(t *testing.T) {
	// The data file is the one place a rounding mistake would be permanent.
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	r := sampleRetainer()
	r.RatePerHour = 250050 // ₹2,500.50
	if err := store.Write(func(reg *retainer.Register) error {
		_, err := reg.PutRetainer(r)
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var decoded struct {
		Retainers []struct {
			RatePerHour json.Number `json:"ratePerHour"`
		} `json:"retainers"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got := decoded.Retainers[0].RatePerHour.String(); got != "250050" {
		t.Fatalf("the rate was stored as %s, want 250050 paise", got)
	}
}

func TestReplaceWorkLogKeepsTheAgreements(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(reg *retainer.Register) error {
		reg.Agency = "Tanglaw Studio"
		if _, err := reg.PutRetainer(sampleRetainer()); err != nil {
			return err
		}
		_, err := reg.PutEntry(retainer.Entry{
			Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 3),
			Minutes: 60, Task: "An old line",
		})
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	warnings, err := store.ReplaceWorkLog([]retainer.Entry{
		{Client: "Meridian Foods", On: retainer.NewDate(2026, time.November, 10), Minutes: 120, Task: "A new line"},
		{Client: "Nobody At All", On: retainer.NewDate(2026, time.November, 10), Minutes: 120, Task: "No agreement"},
	})
	if err != nil {
		t.Fatalf("ReplaceWorkLog: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v; the client with no agreement should produce one", warnings)
	}

	var agency string
	var clients int
	var tasks []string
	store.Read(func(reg *retainer.Register) {
		agency = reg.Agency
		clients = len(reg.Retainers)
		for _, e := range reg.Entries {
			tasks = append(tasks, e.Task)
		}
	})
	if agency != "Tanglaw Studio" || clients != 1 {
		t.Errorf("the agreements did not survive the import: %q, %d clients", agency, clients)
	}
	if len(tasks) != 1 || tasks[0] != "A new line" {
		t.Errorf("work log = %v, want only the imported line", tasks)
	}
}
