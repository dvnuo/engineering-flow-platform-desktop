package browser

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The fake pages can go into windows of their own; where they go is remembered.
var fakeWindows = struct {
	sync.Mutex
	framed map[*fakeView]rect
}{framed: map[*fakeView]rect{}}

// popOut takes the page off the panel: it shows in its own window.
func (v *fakeView) popOut(int, string, bool) error {
	v.mu.Lock()
	v.visible = false
	v.mu.Unlock()
	return nil
}

func (v *fakeView) dock() error           { return nil }
func (v *fakeView) retitle(string, bool)  {}
func (v *fakeView) raise()                {}
func (v *fakeView) screen() (rect, error) { return rect{w: 1920, h: 1080}, nil }
func (v *fakeView) frame(r rect) error {
	fakeWindows.Lock()
	fakeWindows.framed[v] = r
	fakeWindows.Unlock()
	return nil
}

// The fake engine lets go of a store at once.
var fakeRemoved = struct {
	sync.Mutex
	stores []string
}{}

func (*fakePages) removeStore(store string) bool {
	fakeRemoved.Lock()
	fakeRemoved.stores = append(fakeRemoved.stores, store)
	fakeRemoved.Unlock()
	return true
}

func tabOfID(t *testing.T, m *Manager, id int) *Tab {
	t.Helper()
	tab := m.browser("a").byID(id)
	if tab == nil {
		t.Fatalf("no tab [%d]", id)
	}
	return tab
}

func TestProfilesKeepSignInsApart(t *testing.T) {
	m, _ := tabsManager(t)
	out := must(t, m, "open", "https://shared.example")
	if strings.Contains(out, "profile") {
		t.Fatalf("a tab of the shared profile says nothing of profiles: %q", out)
	}
	if tab := tabOfID(t, m, 1); tab.profile != "" || tab.store != "" {
		t.Fatalf("the first tab is in the shared profile: %+v", tab)
	}

	// A profile that is not there yet is made, and the page opens in a new tab of it.
	out = must(t, m, "open", "--profile", "AWS prod", "https://console.example")
	wantIn(t, out, `Made the profile "AWS prod"`, `in the profile "AWS prod"`, "tab [2]")
	prod := tabOfID(t, m, 2)
	if prod.profile == "" || !isUUID(prod.store) {
		t.Fatalf("tab [2] keeps its own store: %+v", prod)
	}
	// --new opens beside it in the same profile.
	must(t, m, "open", "--new", "https://console.example/ec2")
	if tab := tabOfID(t, m, 3); tab.profile != prod.profile || tab.store != prod.store {
		t.Fatalf("--new stays in the profile of the tab in use: %+v", tab)
	}
	// The profile the tab in use is in: no new tab.
	must(t, m, "open", "--profile", "aws PROD", "https://console.example/s3")
	if n := m.browser("a").count(); n != 3 {
		t.Fatalf("open --profile of the tab in use opens in it; %d tabs", n)
	}
	// Another profile, and back to the shared one.
	must(t, m, "open", "--profile", "AWS dev", "https://console.example")
	dev := tabOfID(t, m, 4)
	if dev.store == prod.store || dev.profile == prod.profile {
		t.Fatal("two profiles share a store")
	}
	must(t, m, "open", "--profile", "shared", "https://shared.example/2")
	if tab := tabOfID(t, m, 5); tab.profile != "" {
		t.Fatalf("--profile shared opens in the shared profile: %+v", tab)
	}
	must(t, m, "open", "--profile", "共享", "https://shared.example/3")
	if tab := tabOfID(t, m, 5); tab.profile != "" || tab.navNow().url != "https://shared.example/3" {
		t.Fatalf("--profile 共享 is the shared profile too: %+v", tab)
	}

	wantIn(t, must(t, m, "tabs"), `[2] "page https://console.example" at https://console.example (profile "AWS prod")`, `[3] "page https://console.example/s3" at https://console.example/s3 (profile "AWS prod")`, `[4] "page https://console.example" at https://console.example (profile "AWS dev")`)
	wantIn(t, must(t, m, "profiles"), "shared: where tabs open", "your tabs [1], [5]", `"AWS prod": your tabs [2], [3]`, `"AWS dev": your tabs [4]`)

	// The panel shows each tab's profile and its colour.
	s := m.State("a")
	if s.Tabs[1].ProfileName != "AWS prod" || s.Tabs[1].Color == "" || s.Tabs[0].Color != "" {
		t.Fatalf("state: %+v", s.Tabs)
	}

	// The profiles stay, kept on this computer, for the next start.
	again := New(Options{Dir: m.o.Dir})
	t.Cleanup(again.Shutdown)
	got := again.Profiles()
	if len(got) != 2 || got[0].Name != "AWS prod" || got[1].Name != "AWS dev" || got[0].Color == got[1].Color {
		t.Fatalf("profiles read again: %+v", got)
	}
}

func TestProfileNamesAreChecked(t *testing.T) {
	m, _ := tabsManager(t)
	for _, name := range []string{"", "  ", "shared", "Default", "共享", strings.Repeat("x", 41)} {
		if _, err := m.AddProfile(name, ""); err == nil {
			t.Errorf("AddProfile(%q) is refused", name)
		}
	}
	p, err := m.AddProfile("  Customer   A ", "purple")
	if err != nil || p.Name != "Customer A" || p.Color != "purple" {
		t.Fatalf("AddProfile: %+v, %v", p, err)
	}
	if _, err := m.AddProfile("customer a", ""); err == nil {
		t.Error("a name in use is refused, whatever its case")
	}
	if err := m.SaveProfile(p.ID, "Customer B", "nope"); err != nil {
		t.Fatal(err)
	}
	if got := m.Profiles()[0]; got.Name != "Customer B" || got.Color != "purple" {
		t.Fatalf("a colour that is not one keeps the one it had: %+v", got)
	}
	for i := len(m.Profiles()); i < maxProfiles; i++ {
		if _, err := m.AddProfile("p"+strings.Repeat("x", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.AddProfile("one more", ""); err == nil {
		t.Errorf("more than %d profiles are refused", maxProfiles)
	}
	if _, err := do(t, m, "open", "--profile", "one more", "https://x.example"); err == nil {
		t.Error("open --profile cannot make a profile past the limit")
	}
}

func TestClearingAProfileClosesItsTabsAndEmptiesIt(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://shared.example")
	must(t, m, "open", "--profile", "AWS prod", "https://console.example")
	p, _ := m.profileNamed("AWS prod")
	old := p.Store

	if err := m.ClearProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	if n := m.browser("a").count(); n != 1 {
		t.Fatalf("the profile's tab closed; %d tabs are open", n)
	}
	now, _ := m.profileNamed("AWS prod")
	if now.Store == old || !isUUID(now.Store) {
		t.Fatalf("a cleared profile gets new storage: %q -> %q", old, now.Store)
	}
	waitFor(t, func() bool {
		fakeRemoved.Lock()
		defer fakeRemoved.Unlock()
		return slices.Contains(fakeRemoved.stores, old)
	})
	waitFor(t, func() bool { return len(m.staleStores()) == 0 })

	if err := m.DeleteProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	if len(m.Profiles()) != 0 {
		t.Fatal("the profile is gone")
	}
	waitFor(t, func() bool { return len(m.staleStores()) == 0 }) // nothing writes after the test
	if err := m.ClearProfile(""); err == nil {
		t.Error("the shared profile is cleared with the browser's data, not alone")
	}
	if err := m.NewTab("a", "no-such"); err == nil {
		t.Error("a new tab names a profile that is there")
	}
}

func TestTabFlagActsWithoutChangingTheTabInUse(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://one.example")
	must(t, m, "open", "--new", "https://two.example")
	must(t, m, "open", "--new", "https://three.example")
	b := m.browser("a")
	if b.current().id != 3 {
		t.Fatal("tab [3] is in use")
	}

	wantIn(t, must(t, m, "where", "--tab", "1"), "https://one.example", "tab [1]")
	if b.current().id != 3 {
		t.Fatal("--tab leaves the tab in use as it was")
	}

	out := must(t, m, "open", "--tab=1,2", "https://four.example")
	wantIn(t, out, "Tab [1]:\nOpened page", "Tab [2]:\nOpened page", "https://four.example")
	if b.current().id != 3 || tabOfID(t, m, 1).navNow().url != "https://four.example" || tabOfID(t, m, 2).navNow().url != "https://four.example" {
		t.Fatal("open --tab opens the page in those tabs alone")
	}
	wantIn(t, must(t, m, "where", "--tab", "[1],3"), "Tab [1]:", "Tab [3]:", "https://three.example")
	wantIn(t, must(t, m, "reload", "--tab", "1,2"), "Tab [1]:\nNow at", "Tab [2]:\nNow at")

	for _, bad := range [][]string{
		{"click", "--tab", "1,2", "#go"},
		{"tabs", "--tab", "1"},
		{"open", "--tab", "1", "--new", "https://x.example"},
		{"where", "--tab", "9"},
		{"where", "--tab"},
		{"where", "--tab", ","},
	} {
		if _, err := do(t, m, bad...); err == nil {
			t.Errorf("efp browser %s is refused", strings.Join(bad, " "))
		}
	}
}

func TestWindowsOfTheirOwn(t *testing.T) {
	m, pages := tabsManager(t)
	must(t, m, "open", "https://one.example")
	must(t, m, "open", "--new", "https://two.example")

	wantIn(t, must(t, m, "window"), "Tab [2] is in a window of its own")
	if !tabOfID(t, m, 2).isPopped() || tabOfID(t, m, 1).isPopped() {
		t.Fatal("the tab in use went into a window")
	}
	if s := m.State("a"); !s.Tabs[1].Popped {
		t.Fatalf("the panel is told: %+v", s.Tabs)
	}
	// A page in a window of its own is not laid over the panel.
	m.Place("a", &Box{Width: 800, Height: 600, Scale: 1})
	if got := pages.shown(); len(got) != 0 {
		t.Fatalf("the panel shows no page: %v", got)
	}
	wantIn(t, must(t, m, "where"), "(in a window of its own)")

	// Another assistant's window is not moved by this one's --tile.
	if _, err := m.browser("b").run(context.Background(), "open", []string{"https://other.example"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.browser("b").run(context.Background(), "window", nil, nil); err != nil {
		t.Fatal(err)
	}
	other := m.browser("b").current().current().(*fakeView)

	wantIn(t, must(t, m, "window", "1,2", "--tile"), "Tab [1], [2] is in a window", "side by side")
	fakeWindows.Lock()
	var boxes []rect
	for _, v := range []*fakeView{tabOfID(t, m, 1).current().(*fakeView), tabOfID(t, m, 2).current().(*fakeView)} {
		boxes = append(boxes, fakeWindows.framed[v])
	}
	_, moved := fakeWindows.framed[other]
	fakeWindows.Unlock()
	if boxes[0] != (rect{x: 0, y: 0, w: 960, h: 1080}) || boxes[1] != (rect{x: 960, y: 0, w: 960, h: 1080}) {
		t.Fatalf("two windows side by side: %+v", boxes)
	}
	if moved {
		t.Fatal("another assistant's window was tiled too")
	}

	wantIn(t, must(t, m, "window", "--back"), "Put tab [1], [2] back in the panel")
	if tabOfID(t, m, 1).isPopped() || tabOfID(t, m, 2).isPopped() {
		t.Fatal("both are back in the panel")
	}
	m.Place("a", &Box{Width: 800, Height: 600, Scale: 1})
	if got := pages.shown(); len(got) != 1 || got[0] != "https://two.example" {
		t.Fatalf("the tab in use shows in the panel again: %v", got)
	}

	// Closing the window (the member) puts it back too.
	if err := m.PopOut("a", 1); err != nil {
		t.Fatal(err)
	}
	tabOfID(t, m, 1).docked()
	waitFor(t, func() bool { return !tabOfID(t, m, 1).isPopped() })
	if _, err := do(t, m, "window", "--tile", "--back"); err == nil {
		t.Error("--tile and --back together are refused")
	}
}

func TestGridLaysWindowsSideBySide(t *testing.T) {
	wide := rect{x: 100, y: 50, w: 1920, h: 1080}
	for _, c := range []struct {
		area rect
		n    int
		cols []int // windows in each row
	}{
		{wide, 1, []int{1}},
		{wide, 2, []int{2}},
		{wide, 3, []int{2, 1}},
		{rect{w: 3840, h: 1080}, 3, []int{3}},
		{wide, 4, []int{2, 2}},
		{wide, 5, []int{3, 2}},
		{wide, 8, []int{3, 3, 2}},
		{rect{w: 1080, h: 1920}, 2, []int{1, 1}},
	} {
		boxes := grid(c.area, c.n)
		if len(boxes) != c.n {
			t.Fatalf("grid(%v, %d): %d boxes", c.area, c.n, len(boxes))
		}
		rows := map[int32]int{}
		var area int64
		for i, b := range boxes {
			rows[b.y]++
			area += int64(b.w) * int64(b.h)
			if b.x < c.area.x || b.y < c.area.y || b.x+b.w > c.area.x+c.area.w || b.y+b.h > c.area.y+c.area.h {
				t.Errorf("grid(%v, %d)[%d] = %v is outside the area", c.area, c.n, i, b)
			}
			for _, o := range boxes[:i] {
				if b.x < o.x+o.w && o.x < b.x+b.w && b.y < o.y+o.h && o.y < b.y+b.h {
					t.Errorf("grid(%v, %d): %v lies over %v", c.area, c.n, b, o)
				}
			}
		}
		if area != int64(c.area.w)*int64(c.area.h) {
			t.Errorf("grid(%v, %d) leaves part of the area empty", c.area, c.n)
		}
		var got []int
		var ys []int32
		for y := range rows {
			ys = append(ys, y)
		}
		slices.Sort(ys)
		for _, y := range ys {
			got = append(got, rows[y])
		}
		if !slices.Equal(got, c.cols) {
			t.Errorf("grid(%v, %d) rows %v, want %v", c.area, c.n, got, c.cols)
		}
	}
	if grid(rect{}, 2) != nil || grid(wide, 0) != nil {
		t.Error("no area, or no window: nothing")
	}
}

func TestTakeTabs(t *testing.T) {
	words, rest, err := takeTabs([]string{"click", "--tab=2,3", "#go", "--force"})
	if err != nil || !slices.Equal(words, []string{"2", "3"}) || !slices.Equal(rest, []string{"click", "#go", "--force"}) {
		t.Fatalf("got %v %v %v", words, rest, err)
	}
	words, rest, err = takeTabs([]string{"type", "#q", "--", "--tab 2"})
	if err != nil || words != nil || !slices.Equal(rest, []string{"type", "#q", "--", "--tab 2"}) {
		t.Fatalf("after -- is text: %v %v %v", words, rest, err)
	}
	if words, _, _ := takeTabs([]string{"where"}); words != nil {
		t.Fatal("no --tab: nil")
	}
}
