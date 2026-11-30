package streaming

import (
	"testing"

	"twist/internal/proxy/database"
)

// A sector header split across two reads must not be parsed from the partial
// line: "Sector  : 12" followed by "34 ..." used to save a bogus sector 12.
func TestPartialSectorLineNotParsed(t *testing.T) {
	db := database.NewDatabase()
	if err := db.CreateDatabase(":memory:"); err != nil {
		t.Fatalf("create db: %v", err)
	}
	defer db.CloseDatabase()

	parser := NewTWXParser(func() database.Database { return db }, nil)

	parser.ProcessInBound("Sector  : 12")
	if parser.currentSectorIndex == 12 {
		t.Fatalf("partial line set current sector to 12")
	}
	parser.ProcessInBound("34 in Test Space\r")
	parser.ProcessInBound("Warps to Sector(s) : 1235\r")
	parser.ProcessInBound("Command [TL=00:00:01]:[1234] (?=Help)? : ")

	if sector, err := db.LoadSector(12); err == nil && sector.Explored != 0 {
		t.Errorf("bogus sector 12 saved with explored=%d", sector.Explored)
	}
	sector, err := db.LoadSector(1234)
	if err != nil {
		t.Fatalf("load sector 1234: %v", err)
	}
	if sector.Warp[0] != 1235 {
		t.Errorf("sector 1234 warp[0] = %d, want 1235", sector.Warp[0])
	}
}

// The density scanner header switches display mode without returning early
// (it used to skip the script events for that line).
func TestDensityHeaderSwitchesDisplay(t *testing.T) {
	db := database.NewDatabase()
	if err := db.CreateDatabase(":memory:"); err != nil {
		t.Fatalf("create db: %v", err)
	}
	defer db.CloseDatabase()

	parser := NewTWXParser(func() database.Database { return db }, nil)
	parser.ProcessInBound("                          Relative Density Scan\r")
	if parser.currentDisplay != DisplayDensity {
		t.Fatalf("display = %v, want DisplayDensity", parser.currentDisplay)
	}
}
