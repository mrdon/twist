package scripting

import (
	"database/sql"
	"testing"
	"twist/internal/api"
)

// TestWarpsStayOneWay verifies that visiting a sector records its outgoing
// warps without writing reverse warps into the destination sectors. TWX keeps
// warps-in in a separate index (Database.pas AddWarpIn) and never adds them to
// the destination's warp list, so one-way warps must stay one-way.
func TestWarpsStayOneWay(t *testing.T) {
	serverScript := `send "Sector  : 1000 in Test Space*"
send "Warps to Sector(s) : 1001 - 1002*"
send "Command [TL=00:00:01]:[1000] (?=Help)? : "`

	clientScript := `expect "Sector  : 1000"
expect "Warps to Sector"
expect "Command"`

	dbPath := t.TempDir() + "/test.db"
	connectOpts := &api.ConnectOptions{DatabasePath: dbPath}

	result := Execute(t, serverScript, clientScript, connectOpts)
	if result.Database == nil {
		t.Fatal("Expected database instance")
	}

	var warp1, warp2 int
	err := result.Database.QueryRow("SELECT warp1, warp2 FROM sectors WHERE sector_index = 1000").Scan(&warp1, &warp2)
	if err != nil {
		t.Fatalf("Failed to query sector 1000: %v", err)
	}
	if warp1 != 1001 || warp2 != 1002 {
		t.Errorf("Sector 1000 warps = %d,%d; want 1001,1002", warp1, warp2)
	}

	for _, warpSector := range []int{1001, 1002} {
		var hasReverseWarp bool
		err := result.Database.QueryRow("SELECT (warp1 = 1000 OR warp2 = 1000 OR warp3 = 1000 OR warp4 = 1000 OR warp5 = 1000 OR warp6 = 1000) FROM sectors WHERE sector_index = ?", warpSector).Scan(&hasReverseWarp)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			t.Fatalf("Failed to query sector %d: %v", warpSector, err)
		}
		if hasReverseWarp {
			t.Errorf("Sector %d has a reverse warp to 1000; warps must stay one-way", warpSector)
		}
	}
}
