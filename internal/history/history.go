// Package history persists fleet samples to an embedded SQLite database
// (~/.local/share/fleet/fleet.db) and folds them into daily/weekly reports.
package history

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/edbror/watr-fleet/internal/adapter"
	"github.com/edbror/watr-fleet/internal/fleet"
	_ "modernc.org/sqlite" // pure-Go driver: the build stays CGO_ENABLED=0
)

const schema = `
CREATE TABLE IF NOT EXISTS samples (
	at       INTEGER NOT NULL, -- unix seconds
	session  TEXT    NOT NULL,
	project  TEXT    NOT NULL,
	agent    TEXT    NOT NULL,
	status   TEXT    NOT NULL,
	tokens   INTEGER NOT NULL, -- cumulative for the session
	cost_usd REAL    NOT NULL, -- cumulative for the session
	secs     REAL    NOT NULL  -- wall time this sample stands for
);
CREATE INDEX IF NOT EXISTS samples_at ON samples(at);
CREATE INDEX IF NOT EXISTS samples_session ON samples(session, at);`

// DefaultPath resolves ~/.local/share/fleet/fleet.db.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "fleet", "fleet.db")
}

// Store is the on-disk history.
type Store struct {
	db        *sql.DB
	retention time.Duration
}

// Open creates the database if needed and drops samples past retention.
func Open(path string, retention time.Duration) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, retention: retention}
	if err := s.Prune(time.Now()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// Prune deletes samples older than the retention window.
func (s *Store) Prune(now time.Time) error {
	if s.retention <= 0 {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM samples WHERE at < ?`, now.Add(-s.retention).Unix())
	return err
}

// Record writes one row per session, each standing for secs of wall time.
func (s *Store) Record(at time.Time, secs float64, sessions []fleet.Session) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO samples(at, session, project, agent, status, tokens, cost_usd, secs) VALUES (?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, ss := range sessions {
		if _, err := stmt.Exec(at.Unix(), ss.ID, ss.Project, string(ss.Agent), ss.Status.String(), ss.Tokens, ss.CostUSD, secs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Line is one row of a report breakdown.
type Line struct {
	Name    string
	CostUSD float64
	Tokens  int
}

// Report summarizes a window of history.
type Report struct {
	Since, Until time.Time
	ByProject    []Line
	ByAgent      []Line
	Hours        map[string]float64 // status name → hours spent in it
}

// Report folds samples in [since, until) into costs and hours. Cost and tokens
// are cumulative per session, so each sample contributes its increment over
// the session's previous sample. The session ID is a tmux pane, so a new agent
// in the same pane restarts the count: a drop is a reset and counts the new
// value whole instead of subtracting.
func (s *Store) Report(since, until time.Time) (Report, error) {
	r := Report{Since: since, Until: until, Hours: map[string]float64{}}
	// ponytail: the window scans every retained sample before until; bounded
	// by retention. Narrow with a per-session "last before since" seek if it grows.
	rows, err := s.db.Query(`
		SELECT project, agent,
		       SUM(CASE WHEN pc IS NULL OR cost_usd < pc THEN cost_usd ELSE cost_usd - pc END),
		       SUM(CASE WHEN pt IS NULL OR tokens   < pt THEN tokens   ELSE tokens   - pt END)
		FROM (SELECT at, project, agent, cost_usd, tokens,
		             LAG(cost_usd) OVER w pc, LAG(tokens) OVER w pt
		      FROM samples WHERE at < ?2
		      WINDOW w AS (PARTITION BY session ORDER BY at, rowid))
		WHERE at >= ?1 GROUP BY project, agent`, since.Unix(), until.Unix())
	if err != nil {
		return r, err
	}
	defer rows.Close()
	byProject, byAgent := map[string]*Line{}, map[string]*Line{}
	for rows.Next() {
		var project, agent string
		var cost float64
		var tokens int
		if err := rows.Scan(&project, &agent, &cost, &tokens); err != nil {
			return r, err
		}
		add(byProject, project, cost, tokens)
		add(byAgent, agent, cost, tokens)
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	r.ByProject, r.ByAgent = sorted(byProject), sorted(byAgent)

	hrows, err := s.db.Query(`SELECT status, SUM(secs) FROM samples WHERE at >= ? AND at < ? GROUP BY status`, since.Unix(), until.Unix())
	if err != nil {
		return r, err
	}
	defer hrows.Close()
	for hrows.Next() {
		var status string
		var secs float64
		if err := hrows.Scan(&status, &secs); err != nil {
			return r, err
		}
		r.Hours[status] = secs / 3600
	}
	return r, hrows.Err()
}

func add(m map[string]*Line, name string, cost float64, tokens int) {
	l, ok := m[name]
	if !ok {
		l = &Line{Name: name}
		m[name] = l
	}
	l.CostUSD += cost
	l.Tokens += tokens
}

func sorted(m map[string]*Line) []Line {
	out := make([]Line, 0, len(m))
	for _, l := range m {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CostUSD > out[j].CostUSD })
	return out
}

// Recorder wraps a Source and samples its snapshots into the Store. The
// refresh loop only pays for a clock check and a non-blocking channel send;
// SQLite writes happen on a background goroutine.
type Recorder struct {
	adapter.Source
	store    *Store
	interval time.Duration
	last     time.Time
	mu       sync.Mutex // guards queue against Close while a snapshot is in flight
	closed   bool
	queue    chan sample
	done     chan struct{}
}

type sample struct {
	at       time.Time
	sessions []fleet.Session
}

// NewRecorder samples at most once per interval (1 row per session per interval).
func NewRecorder(src adapter.Source, store *Store, interval time.Duration) *Recorder {
	r := &Recorder{Source: src, store: store, interval: interval, queue: make(chan sample, 8), done: make(chan struct{})}
	go r.write()
	return r
}

// Snapshot passes the inner snapshot through, queueing a sample when due.
// After Close it only passes snapshots through.
func (r *Recorder) Snapshot() ([]fleet.Session, error) {
	sessions, err := r.Source.Snapshot()
	if err != nil {
		return sessions, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := time.Now(); !r.closed && now.Sub(r.last) >= r.interval {
		r.last = now
		select {
		case r.queue <- sample{at: now, sessions: append([]fleet.Session(nil), sessions...)}:
		default: // writer behind: drop the sample rather than stall the dashboard
		}
	}
	return sessions, nil
}

func (r *Recorder) write() {
	defer close(r.done)
	var prev time.Time
	for s := range r.queue {
		// A sample stands for the time since the previous one, capped so a
		// suspended laptop does not count as hours of work.
		secs := r.interval.Seconds()
		if !prev.IsZero() {
			secs = min(s.at.Sub(prev).Seconds(), 2*r.interval.Seconds())
		}
		prev = s.at
		// History is best-effort: errors go to fleet.log, never to the dashboard.
		if err := r.store.Record(s.at, secs, s.sessions); err != nil {
			adapter.Log().Printf("history: record: %v", err)
		}
		if err := r.store.Prune(s.at); err != nil {
			adapter.Log().Printf("history: prune: %v", err)
		}
	}
}

// Close flushes pending samples and closes the database.
func (r *Recorder) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	close(r.queue)
	r.mu.Unlock()
	<-r.done
	return r.store.Close()
}
