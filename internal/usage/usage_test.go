package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type sent struct {
	report Report
	member bool
}

type portal struct {
	got  []sent
	fail error
}

func (p *portal) send(_ context.Context, report Report, member bool) error {
	if p.fail != nil {
		return p.fail
	}
	p.got = append(p.got, sent{report, member})
	return nil
}

func at(now time.Time, ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }

func open(t *testing.T, dir string, now time.Time) *Recorder {
	t.Helper()
	r := Open(dir, "0.21.0", "windows-amd64")
	r.Now = func() time.Time { return now }
	return r
}

// onComputer makes the computer's and the account's ids those given, for one test.
func onComputer(t *testing.T, computer, account string) {
	t.Helper()
	real := machine
	machine = func() (string, string) { return computer, account }
	t.Cleanup(func() { machine = real })
}

func TestAnInstallationKeepsItsIDAndWhatWaits(t *testing.T) {
	onComputer(t, "", "S-1-5-21-1") // the computer's id cannot be read: a random id, kept
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, dir, now)
	id := r.Installation()
	if !uuidRule.MatchString(id) || id[14] != '4' {
		t.Fatalf("installation %q is not a random UUID", id)
	}
	if !r.AddCall(Call{ID: "msg_1", Turn: "msg_u", At: at(now, time.Minute), Model: "copilot/gpt-6-sol", Input: 10}, true) {
		t.Fatal("a new request is recorded")
	}
	r.Count(KindTool, "jira", true)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if !strings.Contains(string(data), id) || !strings.Contains(string(data), `"member":true`) {
		t.Errorf("file: %s", data)
	}

	again := open(t, dir, now)
	if again.Installation() != id {
		t.Errorf("installation changed: %s then %s", id, again.Installation())
	}
	if calls, days := again.Waiting(); calls != 1 || days != 1 {
		t.Errorf("waiting after a restart: %d calls, %d days", calls, days)
	}
	if again.AddCall(Call{ID: "msg_1", At: at(now, time.Minute)}, true) {
		t.Error("a request recorded before is not recorded again")
	}

	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fresh := open(t, dir, now); fresh.Installation() == id || !uuidRule.MatchString(fresh.Installation()) {
		t.Errorf("a damaged file starts a new installation: %q", fresh.Installation())
	}
}

func TestTheInstallationIsTheComputerAndTheAccount(t *testing.T) {
	const computer = "4C4C4544-0042-3510-8051-B4C04F4B3933"
	onComputer(t, computer, "S-1-5-21-1")
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	first := open(t, dir, now)
	id := first.Installation()
	if !uuidRule.MatchString(id) || id[14] != '8' {
		t.Fatalf("installation %q is not a derived UUID", id)
	}
	if strings.Contains(strings.ToLower(id), "4c4c4544") {
		t.Errorf("the computer's id can be read in %s", id)
	}
	// Installed again, or its folder emptied: the same person.
	if again := open(t, t.TempDir(), now).Installation(); again != id {
		t.Errorf("another folder on the same computer and account: %s, not %s", again, id)
	}
	// A random id an earlier Spark kept gives way, and what waited stays.
	if !first.AddCall(Call{ID: "msg_1", At: at(now, time.Minute)}, false) {
		t.Fatal("a new request is recorded")
	}
	first.st.Installation = newInstallation()
	if err := first.Save(); err != nil {
		t.Fatal(err)
	}
	if reopened := open(t, dir, now); reopened.Installation() != id {
		t.Errorf("a kept random id stays: %s", reopened.Installation())
	} else if calls, _ := reopened.Waiting(); calls != 1 {
		t.Errorf("waiting: %d calls", calls)
	}

	onComputer(t, computer, "S-1-5-21-2")
	if other := open(t, t.TempDir(), now).Installation(); other == id {
		t.Error("two accounts on one computer are two people")
	}
	onComputer(t, strings.ToLower(computer), "S-1-5-21-1")
	if same := open(t, t.TempDir(), now).Installation(); same != id {
		t.Error("the computer's id is read without regard to case")
	}
	onComputer(t, computer, "")
	if alone := open(t, t.TempDir(), now).Installation(); alone == id || alone[14] != '4' {
		t.Errorf("without the account the id is random, not %s", alone)
	}
}

func TestAMacsOwnIDIsReadFromIoreg(t *testing.T) {
	out := `+-o Mac16,10  <class IOPlatformExpertDevice, id 0x100000254, registered, matched, active, busy 0 (0 ms), retain 39>
    {
      "IOPlatformSerialNumber" = "XYZ123"
      "IOPlatformUUID" = "1A2B3C4D-5E6F-7081-92A3-B4C5D6E7F809"
    }`
	if got := platformUUID(out); got != "1A2B3C4D-5E6F-7081-92A3-B4C5D6E7F809" {
		t.Errorf("read %q", got)
	}
	if got := platformUUID("nothing here"); got != "" {
		t.Errorf("read %q from nothing", got)
	}
}

func TestWhatCannotBeSentIsNotRecorded(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, t.TempDir(), now)
	for _, c := range []Call{
		{ID: "", At: at(now, 0)},
		{ID: "has spaces", At: at(now, 0)},
		{ID: "msg_old", At: at(now, 36*24*time.Hour)},
		{ID: "msg_turn", Turn: "bad turn", At: at(now, 0)},
	} {
		if r.AddCall(c, false) {
			t.Errorf("recorded %+v", c)
		}
	}
	r.Count("printer", "x", false)
	r.Count(KindApp, "", false)
	if calls, days := r.Waiting(); calls != 0 || days != 0 {
		t.Errorf("waiting: %d calls, %d days", calls, days)
	}
}

func TestFlushSendsTheMembersFirstThenTheRest(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, t.TempDir(), now)
	for i := range 3 {
		r.AddCall(Call{ID: fmt.Sprintf("msg_m%d", i), At: at(now, time.Minute)}, true)
	}
	r.AddCall(Call{ID: "msg_a1", At: at(now, time.Minute)}, false)
	r.Count(KindTool, "jira", false)
	r.Count(KindTool, "jira", true)
	r.Count(KindApp, "app-1", false)

	p := &portal{}
	if err := r.Flush(context.Background(), p.send); err != nil {
		t.Fatal(err)
	}
	if len(p.got) != 2 {
		t.Fatalf("reports: %+v", p.got)
	}
	first, second := p.got[0], p.got[1]
	if !first.member || len(first.report.Calls) != 3 || len(first.report.Activity) != 2 {
		t.Errorf("the member's report: %+v", first)
	}
	if first.report.Installation != r.Installation() || first.report.Version != "0.21.0" || first.report.Platform != "windows-amd64" {
		t.Errorf("the report names its Spark: %+v", first.report)
	}
	if jira := first.report.Activity[0]; jira != (Day{Day: "2026-12-06", Kind: KindTool, Name: "jira", Runs: 2, Failed: 1}) {
		t.Errorf("jira's day: %+v", jira)
	}
	if second.member || len(second.report.Calls) != 1 || second.report.Calls[0].ID != "msg_a1" || len(second.report.Activity) != 0 {
		t.Errorf("the report without a sign-in: %+v", second)
	}
	if calls, days := r.Waiting(); calls != 0 || days != 0 {
		t.Errorf("waiting after a flush: %d calls, %d days", calls, days)
	}

	// Today's total goes on from where it was, and is sent whole again.
	r.Count(KindTool, "jira", false)
	p.got = nil
	_ = r.Flush(context.Background(), p.send)
	if len(p.got) != 1 || p.got[0].report.Activity[0].Runs != 3 || len(p.got[0].report.Calls) != 0 {
		t.Errorf("the day's total again: %+v", p.got)
	}

	// A day that is over and was sent is done with.
	r.Now = func() time.Time { return now.Add(24 * time.Hour) }
	_ = r.Save()
	r.mu.Lock()
	left := len(r.st.Days)
	r.mu.Unlock()
	if left != 0 {
		t.Errorf("day totals kept after their day: %d", left)
	}
}

func TestAFailedSendKeepsEverythingAndARefusedOneDropsIt(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, t.TempDir(), now)
	r.AddCall(Call{ID: "msg_1", At: at(now, time.Minute)}, true)
	r.Count(KindTool, "jira", false)

	offline := errors.New("the EFP Portal cannot be reached")
	if err := r.Flush(context.Background(), (&portal{fail: offline}).send); !errors.Is(err, offline) {
		t.Fatalf("flush: %v", err)
	}
	if calls, days := r.Waiting(); calls != 1 || days != 1 {
		t.Errorf("kept after a failure: %d calls, %d days", calls, days)
	}
	refused := fmt.Errorf("%w: 400 Bad Request", ErrRefused)
	if err := r.Flush(context.Background(), (&portal{fail: refused}).send); err != nil {
		t.Fatalf("a refused report is not an error to retry: %v", err)
	}
	if calls, days := r.Waiting(); calls != 0 || days != 0 {
		t.Errorf("kept after a refusal: %d calls, %d days", calls, days)
	}
}

func TestBatchesAndLimits(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, t.TempDir(), now)
	for i := range maxCalls + 10 {
		r.AddCall(Call{ID: fmt.Sprintf("msg_%05d", i), At: at(now, time.Hour)}, false)
	}
	if calls, _ := r.Waiting(); calls != maxCalls {
		t.Fatalf("waiting: %d", calls)
	}
	p := &portal{}
	_ = r.Flush(context.Background(), p.send)
	if len(p.got) != maxCalls/batchCalls {
		t.Fatalf("reports: %d", len(p.got))
	}
	if first := p.got[0].report.Calls[0].ID; first != "msg_00010" {
		t.Errorf("the oldest go first when too many wait: the first sent is %s", first)
	}
	for _, s := range p.got {
		if len(s.report.Calls) > batchCalls {
			t.Errorf("a report of %d calls", len(s.report.Calls))
		}
	}

	// What is too old to send by now goes, and so is the memory of it.
	r.AddCall(Call{ID: "msg_late", At: at(now, 34*24*time.Hour)}, false)
	r.Now = func() time.Time { return now.Add(3 * 24 * time.Hour) }
	p.got = nil
	_ = r.Flush(context.Background(), p.send)
	if len(p.got) != 0 {
		t.Errorf("sent what is too old: %+v", p.got)
	}
	r.Now = func() time.Time { return now.Add(40 * 24 * time.Hour) }
	_ = r.Save()
	r.mu.Lock()
	seen := len(r.st.Seen)
	r.mu.Unlock()
	if seen != 0 {
		t.Errorf("remembered %d requests past their time", seen)
	}
}

func TestAWaitingRequestTakesItsLatestFiguresAndDropForgetsWhatWaits(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := open(t, t.TempDir(), now)
	r.AddCall(Call{ID: "msg_1", At: at(now, time.Minute), Output: 5}, true)
	r.AddCall(Call{ID: "msg_1", At: at(now, time.Minute), Output: 5, Failed: true}, true) // the error came after the end
	p := &portal{}
	_ = r.Flush(context.Background(), p.send)
	if len(p.got) != 1 || !p.got[0].report.Calls[0].Failed {
		t.Fatalf("sent: %+v", p.got)
	}
	r.AddCall(Call{ID: "msg_1", At: at(now, time.Minute), Output: 9}, true)
	if calls, _ := r.Waiting(); calls != 0 {
		t.Error("a request already sent is not sent again")
	}

	r.AddCall(Call{ID: "msg_2", At: at(now, time.Minute)}, true)
	r.Count(KindTool, "jira", false)
	r.Drop()
	if calls, days := r.Waiting(); calls != 0 || days != 0 {
		t.Errorf("waiting after Drop: %d calls, %d days", calls, days)
	}
	if r.AddCall(Call{ID: "msg_2", At: at(now, time.Minute)}, true) {
		t.Error("a request dropped for another Portal is not recorded again")
	}
}
