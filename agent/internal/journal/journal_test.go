package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReceivedThenTerminalLookup(t *testing.T) {
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	payload := json.RawMessage(`{"vm_name":"abc","ssh_port":20001}`)
	if err := j.Received("cmd1", "CREATE_VM", "inst1", payload); err != nil {
		t.Fatal(err)
	}
	if err := j.Step("cmd1", "overlay"); err != nil {
		t.Fatal(err)
	}
	if err := j.OK("cmd1", map[string]any{"vm_ip": "192.168.122.100"}); err != nil {
		t.Fatal(err)
	}
	entries, ok, err := j.Lookup("cmd1")
	if err != nil || !ok {
		t.Fatalf("lookup: ok=%v err=%v", ok, err)
	}
	if len(entries) != 3 {
		t.Fatalf("want 3 entries, got %d", len(entries))
	}
	if entries[0].Phase != PhaseReceived || string(entries[0].Payload) != string(payload) {
		t.Fatalf("received entry must retain the FULL payload (R-35): %+v", entries[0])
	}
	term, ok, err := j.Terminal("cmd1")
	if err != nil || !ok || term.Phase != PhaseOK {
		t.Fatalf("terminal: %+v ok=%v err=%v", term, ok, err)
	}
}

// Crash tolerance: a truncated trailing line (kill -9 mid-append) must not
// lose the prior fsync'd entries (journal-v1 reader contract).
func TestTruncatedTrailingLineIgnored(t *testing.T) {
	dir := t.TempDir()
	j, _ := Open(dir)
	if err := j.Received("cmd2", "DELETE_VM", "inst2", nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "cmd2.json"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"v":1,"command_id":"cmd2","phase":"o`); err != nil {
		t.Fatal(err)
	}
	f.Close() //nolint:errcheck
	entries, ok, err := j.Lookup("cmd2")
	if err != nil || !ok || len(entries) != 1 || entries[0].Phase != PhaseReceived {
		t.Fatalf("truncated line must be ignored: entries=%+v ok=%v err=%v", entries, ok, err)
	}
}

func TestGCAndNewestCreate(t *testing.T) {
	dir := t.TempDir()
	j, _ := Open(dir)
	old := time.Now().Add(-91 * 24 * time.Hour)
	j.now = func() time.Time { return old }
	if err := j.Received("oldcmd", "CREATE_VM", "i1", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	j.now = time.Now
	if err := j.Received("newcmd", "CREATE_VM", "i2", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	newest, err := j.NewestCreateAt()
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(newest) > time.Minute {
		t.Fatalf("newest CREATE should be recent, got %s", newest)
	}
	if err := j.GC(90 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := j.Lookup("oldcmd"); ok {
		t.Fatal("91-day-old journal must be GC'd (R-35)")
	}
	if _, ok, _ := j.Lookup("newcmd"); !ok {
		t.Fatal("fresh journal must survive GC")
	}
}
