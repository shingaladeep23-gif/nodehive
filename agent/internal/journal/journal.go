// Package journal implements the append-only command journal
// (contracts/journal-v1.md, R-35). `received` is written and fsync'd BEFORE
// the first side-effecting step; journal write failure = command failure —
// the agent never acts un-journaled.
package journal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const FormatVersion = 1

// Phases per journal-v1: received | started | step:<name> | ok | error.
const (
	PhaseReceived = "received"
	PhaseStarted  = "started"
	PhaseOK       = "ok"
	PhaseError    = "error"
)

type Entry struct {
	V          int             `json:"v"`
	CommandID  string          `json:"command_id"`
	Type       string          `json:"type"`
	InstanceID string          `json:"instance_id"`
	Phase      string          `json:"phase"`
	At         time.Time       `json:"at"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Detail     json.RawMessage `json:"detail,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type Journal struct {
	dir string
	now func() time.Time
}

func Open(dir string) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("journal: %w", err)
	}
	return &Journal{dir: dir, now: time.Now}, nil
}

func (j *Journal) path(commandID string) string {
	return filepath.Join(j.dir, commandID+".json")
}

// Record appends one entry and fsyncs before returning. detail/payload may be nil.
func (j *Journal) Record(e Entry) error {
	e.V = FormatVersion
	e.At = j.now().UTC()
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("journal: marshal: %w", err)
	}
	f, err := os.OpenFile(j.path(e.CommandID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("journal: open: %w", err)
	}
	defer f.Close() //nolint:errcheck
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("journal: append: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("journal: fsync: %w", err)
	}
	return nil
}

// Received journals the full command payload (R-35) — call BEFORE any side effect.
func (j *Journal) Received(commandID, cmdType, instanceID string, payload json.RawMessage) error {
	return j.Record(Entry{CommandID: commandID, Type: cmdType, InstanceID: instanceID,
		Phase: PhaseReceived, Payload: payload})
}

func (j *Journal) Step(commandID, name string) error {
	return j.Record(Entry{CommandID: commandID, Phase: "step:" + name})
}

func (j *Journal) OK(commandID string, detail any) error {
	var raw json.RawMessage
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("journal: marshal detail: %w", err)
		}
		raw = b
	}
	return j.Record(Entry{CommandID: commandID, Phase: PhaseOK, Detail: raw})
}

func (j *Journal) Errorf(commandID, format string, args ...any) error {
	return j.Record(Entry{CommandID: commandID, Phase: PhaseError, Error: fmt.Sprintf(format, args...)})
}

// Lookup returns all entries for the command, oldest first. A truncated final
// line (crash mid-append) is ignored per journal-v1.
func (j *Journal) Lookup(commandID string) ([]Entry, bool, error) {
	f, err := os.Open(j.path(commandID))
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("journal: %w", err)
	}
	defer f.Close() //nolint:errcheck
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			break // unparsable trailing line: ignore (crash tolerance)
		}
		out = append(out, e)
	}
	return out, len(out) > 0, nil
}

// Last returns the final entry, if any.
func (j *Journal) Last(commandID string) (Entry, bool, error) {
	entries, ok, err := j.Lookup(commandID)
	if err != nil || !ok {
		return Entry{}, false, err
	}
	return entries[len(entries)-1], true, nil
}

// Terminal reports whether the command already reached ok/error, with the
// stored result for first-result re-reporting.
func (j *Journal) Terminal(commandID string) (Entry, bool, error) {
	last, ok, err := j.Last(commandID)
	if err != nil || !ok {
		return Entry{}, false, err
	}
	if last.Phase == PhaseOK || last.Phase == PhaseError {
		return last, true, nil
	}
	return Entry{}, false, nil
}

// NewestCreateAt returns the timestamp of the most recent CREATE_VM `received`
// entry across the whole journal — the R1 staleness reference: an expectation
// older than this means the control-plane DB may be a stale restore.
func (j *Journal) NewestCreateAt() (time.Time, error) {
	files, err := os.ReadDir(j.dir)
	if err != nil {
		return time.Time{}, fmt.Errorf("journal: %w", err)
	}
	var newest time.Time
	for _, fi := range files {
		if fi.IsDir() || !strings.HasSuffix(fi.Name(), ".json") {
			continue
		}
		entries, ok, err := j.Lookup(strings.TrimSuffix(fi.Name(), ".json"))
		if err != nil || !ok {
			continue
		}
		for _, e := range entries {
			if e.Type == "CREATE_VM" && e.Phase == PhaseReceived && e.At.After(newest) {
				newest = e.At
			}
		}
	}
	return newest, nil
}

// GC removes files whose last entry is older than retention (90 days, R-35).
func (j *Journal) GC(retention time.Duration) error {
	files, err := os.ReadDir(j.dir)
	if err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	cutoff := j.now().Add(-retention)
	for _, fi := range files {
		if fi.IsDir() || !strings.HasSuffix(fi.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(fi.Name(), ".json")
		last, ok, err := j.Last(id)
		if err != nil || !ok {
			continue
		}
		if last.At.Before(cutoff) {
			if err := os.Remove(j.path(id)); err != nil {
				return fmt.Errorf("journal: gc %s: %w", id, err)
			}
		}
	}
	return nil
}
