// Package usage keeps what Spark used until the EFP Portal has it, for the
// Portal's Usage pages: the figures of each model request, and per day how
// often each connector's tool ran and each Spark app was opened. Nothing of
// what was said is kept or sent (the Portal's docs/DESKTOP_CONTRACT.md,
// section 14).
//
// The records wait in usage.json in the app's folder, with the id that
// names this installation to the Portal (machine.go), and go up a batch at a
// time.
// A model request recorded while Spark was signed in to the Portal goes with
// the member's sign-in; one recorded while it was not goes for the
// installation alone.
package usage

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// FileName is the file the records wait in, in the app's folder.
const FileName = "usage.json"

// Limits. The Portal takes at most batchCalls calls and batchDays day totals
// in one report, and nothing older than 40 days.
const (
	maxCalls   = 5000                // waiting at most; the oldest go first
	maxAge     = 35 * 24 * time.Hour // older records are not sent
	maxSeen    = 20000               // requests remembered as recorded
	maxDays    = 2000                // day totals kept at most
	batchCalls = 500
	batchDays  = 200
	maxBatches = 20 // reports in one Flush
)

// Kinds of a day total.
const (
	KindTool = "tool" // Name is the connector's tool
	KindApp  = "app"  // Name is the Spark app's id on the Portal
)

// The Portal's rule for a name or an id.
var nameRule = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

// Call is one model request as the Portal reads it.
type Call struct {
	ID         string  `json:"id"`   // the assistant message
	Turn       string  `json:"turn"` // the user's message it answers; "" for a subagent's request
	At         int64   `json:"at"`   // when it ended, in Unix milliseconds
	MS         int64   `json:"ms"`   // how long it took
	Model      string  `json:"model"`
	Input      int64   `json:"input"` // the prompt without what was read from or written to the cache
	CacheRead  int64   `json:"cache_read"`
	CacheWrite int64   `json:"cache_write"`
	Output     int64   `json:"output"`
	Reasoning  int64   `json:"reasoning"`
	Cost       float64 `json:"cost"` // OpenCode's price in US dollars; the Portal uses it for a model it has no price for
	Failed     bool    `json:"failed"`
}

// Day is one day's total of one kind of use.
type Day struct {
	Day    string `json:"day"` // YYYY-MM-DD, in UTC
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Runs   int    `json:"runs"`
	Failed int    `json:"failed"`
}

// Report is the body of one POST /api/desktop/usage.
type Report struct {
	Installation string `json:"installation"`
	Version      string `json:"version"`
	Platform     string `json:"platform"`
	Calls        []Call `json:"calls"`
	Activity     []Day  `json:"activity"`
}

// Send posts a report to the Portal. member asks for the member's sign-in;
// a Send that holds none sends the report without one. An error that wraps
// ErrRefused says the Portal will never take this report, which is then
// dropped; any other error keeps it for the next Flush.
type Send func(ctx context.Context, report Report, member bool) error

// ErrRefused marks a report the Portal refused as it is.
var ErrRefused = errors.New("the EFP Portal refused the usage report")

type waiting struct {
	Call
	Member bool `json:"member,omitempty"` // recorded while signed in
}

type total struct {
	Day
	Sent bool `json:"sent,omitempty"` // the Portal has these figures
}

type state struct {
	Installation string           `json:"installation"`
	Calls        []waiting        `json:"calls"`
	Days         []total          `json:"days"`
	Seen         map[string]int64 `json:"seen"` // request -> when it ended: recorded already
}

// Recorder keeps the records. Its methods may be called from any goroutine.
type Recorder struct {
	path     string
	version  string
	platform string
	// Now is the clock; tests set it.
	Now func() time.Time

	flushMu sync.Mutex // one Flush at a time
	mu      sync.Mutex
	st      state
	dirty   bool
}

// Open reads what an earlier run left in dir. A file that cannot be read
// starts anew; the installation's id is the computer's and the account's
// all the same, or a new random one where the computer's id is unknown.
func Open(dir, version, platform string) *Recorder {
	r := &Recorder{path: filepath.Join(dir, FileName), version: version, platform: platform, Now: time.Now}
	if data, err := os.ReadFile(r.path); err == nil {
		_ = json.Unmarshal(data, &r.st)
	}
	if !uuidRule.MatchString(r.st.Installation) {
		r.st = state{}
	}
	id := derivedInstallation(machine())
	if id == "" && r.st.Installation == "" {
		id = newInstallation()
	}
	if id != "" && id != r.st.Installation {
		r.st.Installation = id
		r.dirty = true
	}
	if r.st.Seen == nil {
		r.st.Seen = map[string]int64{}
	}
	return r
}

// uuidRule is an installation's id: random (version 4) or derived (version 8).
var uuidRule = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[48][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// newInstallation is a random UUID, for a computer whose own id cannot be read.
func newInstallation() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Installation is the id that names this Spark to the Portal.
func (r *Recorder) Installation() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st.Installation
}

// AddCall records a model request that has ended; it says whether it was
// new. One too old to send is left out. The same request again replaces the
// figures while they wait, in case they changed (an error told after the
// end); once sent, it is left out.
func (r *Recorder) AddCall(c Call, member bool) bool {
	if !nameRule.MatchString(c.ID) || (c.Turn != "" && !nameRule.MatchString(c.Turn)) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.At < r.Now().Add(-maxAge).UnixMilli() {
		return false
	}
	if _, seen := r.st.Seen[c.ID]; seen {
		for i := range r.st.Calls {
			if r.st.Calls[i].ID == c.ID && r.st.Calls[i].Call != c {
				r.st.Calls[i].Call = c
				r.dirty = true
			}
		}
		return false
	}
	r.st.Seen[c.ID] = c.At
	r.st.Calls = append(r.st.Calls, waiting{Call: c, Member: member})
	if over := len(r.st.Calls) - maxCalls; over > 0 {
		r.st.Calls = append([]waiting{}, r.st.Calls[over:]...)
	}
	r.dirty = true
	return true
}

// Count adds one run of a tool or one opening of an app to today's total.
func (r *Recorder) Count(kind, name string, failed bool) {
	if (kind != KindTool && kind != KindApp) || !nameRule.MatchString(name) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	day := r.Now().UTC().Format(time.DateOnly)
	i := r.totalLocked(Day{Day: day, Kind: kind, Name: name})
	if i < 0 {
		if len(r.st.Days) >= maxDays {
			return
		}
		r.st.Days = append(r.st.Days, total{Day: Day{Day: day, Kind: kind, Name: name}})
		i = len(r.st.Days) - 1
	}
	t := &r.st.Days[i]
	t.Runs++
	if failed {
		t.Failed++
	}
	t.Sent = false
	r.dirty = true
}

func (r *Recorder) totalLocked(d Day) int {
	for i, t := range r.st.Days {
		if t.Day.Day == d.Day && t.Kind == d.Kind && t.Name == d.Name {
			return i
		}
	}
	return -1
}

// Drop forgets what waits to be sent, for a Portal that is no longer the
// one in use: it is not the new one's to have. The requests stay known as
// recorded, so they are not recorded again for the new one.
func (r *Recorder) Drop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Calls, r.st.Days = nil, nil
	r.dirty = true
}

// Waiting is how many model requests and day totals the Portal does not have yet.
func (r *Recorder) Waiting() (calls, days int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.st.Days {
		if !t.Sent {
			days++
		}
	}
	return len(r.st.Calls), days
}

// Save writes the records to disk when they changed.
func (r *Recorder) Save() error {
	r.mu.Lock()
	if !r.dirty {
		r.mu.Unlock()
		return nil
	}
	r.pruneLocked()
	data, err := json.Marshal(r.st)
	r.dirty = false
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err == nil {
		err = os.Rename(tmp, r.path)
		if err == nil {
			return nil
		}
	}
	r.mu.Lock()
	r.dirty = true // try again next time
	r.mu.Unlock()
	return fmt.Errorf("the usage records could not be saved to %s", r.path)
}

// pruneLocked drops what is too old to send, and the oldest of what was
// recorded once the list of it grows too long.
func (r *Recorder) pruneLocked() {
	now := r.Now()
	oldest := now.Add(-maxAge).UnixMilli()
	kept := r.st.Calls[:0]
	for _, c := range r.st.Calls {
		if c.At >= oldest {
			kept = append(kept, c)
		}
	}
	r.st.Calls = kept

	today := now.UTC().Format(time.DateOnly)
	firstDay := now.Add(-maxAge).UTC().Format(time.DateOnly)
	days := r.st.Days[:0]
	for _, t := range r.st.Days {
		// A day that is over and that the Portal has is done with.
		if t.Day.Day < firstDay || (t.Sent && t.Day.Day < today) {
			continue
		}
		days = append(days, t)
	}
	r.st.Days = days

	forget := now.Add(-maxAge - 24*time.Hour).UnixMilli()
	for id, at := range r.st.Seen {
		if at < forget {
			delete(r.st.Seen, id)
		}
	}
	if over := len(r.st.Seen) - maxSeen; over > 0 {
		type seen struct {
			id string
			at int64
		}
		list := make([]seen, 0, len(r.st.Seen))
		for id, at := range r.st.Seen {
			list = append(list, seen{id, at})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].at < list[j].at })
		for _, s := range list[:over] {
			delete(r.st.Seen, s.id)
		}
	}
}

// Flush sends what waits, a report at a time, and stops at the first error,
// which it returns: what was not sent waits for the next Flush. The member's
// records and the day totals go first, then those recorded while signed out.
func (r *Recorder) Flush(ctx context.Context, send Send) error {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	for range maxBatches {
		r.mu.Lock()
		r.pruneLocked()
		report, member, ok := r.batchLocked()
		r.mu.Unlock()
		if !ok {
			return nil
		}
		if err := send(ctx, report, member); err != nil && !errors.Is(err, ErrRefused) {
			return err
		}
		r.mu.Lock()
		r.sentLocked(report)
		r.mu.Unlock()
	}
	return nil
}

// batchLocked is the next report: the member's requests with the day
// totals, else the requests recorded while signed out. ok is false when
// nothing waits.
func (r *Recorder) batchLocked() (report Report, member bool, ok bool) {
	report = Report{Installation: r.st.Installation, Version: r.version, Platform: r.platform, Calls: []Call{}, Activity: []Day{}}
	for _, t := range r.st.Days {
		if !t.Sent && len(report.Activity) < batchDays {
			report.Activity = append(report.Activity, t.Day)
		}
	}
	for _, c := range r.st.Calls {
		if c.Member && len(report.Calls) < batchCalls {
			report.Calls = append(report.Calls, c.Call)
		}
	}
	if len(report.Calls) > 0 || len(report.Activity) > 0 {
		return report, true, true
	}
	for _, c := range r.st.Calls {
		if len(report.Calls) < batchCalls {
			report.Calls = append(report.Calls, c.Call)
		}
	}
	return report, false, len(report.Calls) > 0
}

// sentLocked takes what a report carried off the list. A day total that
// grew while the report was on its way stays to be sent again.
func (r *Recorder) sentLocked(report Report) {
	gone := make(map[string]bool, len(report.Calls))
	for _, c := range report.Calls {
		gone[c.ID] = true
	}
	kept := r.st.Calls[:0]
	for _, c := range r.st.Calls {
		if !gone[c.ID] {
			kept = append(kept, c)
		}
	}
	r.st.Calls = kept
	for _, d := range report.Activity {
		if i := r.totalLocked(d); i >= 0 && r.st.Days[i].Runs == d.Runs && r.st.Days[i].Failed == d.Failed {
			r.st.Days[i].Sent = true
		}
	}
	r.dirty = true
}
