package desktop

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/appdev"
	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/autostart"
	"engineering-flow-platform-spark/internal/bridge"
	"engineering-flow-platform-spark/internal/browser"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/selfupdate"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
	"engineering-flow-platform-spark/internal/version"
)

// Version of the app.
const Version = version.Number

// mockEnv makes this executable behave as the lor command line; the demo mode
// uses it in place of Lorica.
const mockEnv = "EFP_DESKTOP_MOCKLOR"

// App is what the UI calls. Every exported method is bound into the page.
type App struct {
	ctx  context.Context
	main *store.Store // settings and the real agents

	mu   sync.Mutex
	demo *store.Store // the demo mode's agents and history, kept apart
	hubs map[string]*chat.Hub

	tools         *hosttools.Manager // the member's connectors and tools; see tools.go
	demoPortalURL string             // the stand-in Portal of the demo mode, once started
	demoGitHubAPI string             // and the stand-in GitHub its apps are published to

	publishing map[string]bool // the apps being published now, by draft (under mu); see appmake.go
	answering  sync.Map        // the proposed changes to a connector being saved or declined now, by id; see connectors_answer.go

	update    *selfupdate.Updater // the app's own builds; see update.go
	tooOldFor string              // the Portal that refused this version, once it was looked into

	bridgeMu sync.Mutex
	bridge   atomic.Pointer[bridge.Server] // the windows of one conversation, once one was opened; see window.go

	choiceMu sync.Mutex // picks of a model or level are stored and told in one order

	madeMu sync.Mutex
	made   map[string]madeName // the names CreateAgent made, by project folder, for CreateCommand (under madeMu); see agents.go

	mainMu       sync.Mutex      // one making of the main assistant's conversation at a time; see mainassistant.go
	rulesMu      sync.Mutex      // one settling of the main conversation's rules at a time
	errandMu     sync.Mutex      // one look at the errands at a time; see errands.go
	errandStarts map[string]bool // the errands being sent now, by id (under errandMu)
	errandRead   map[string]bool // the errands whose conversation is being read to see how it stands (under errandMu)
	errandRefuse map[string]bool // the errands whose requests Spark is answering (under errandMu)
	// errandLive are the errands this run of Spark follows, by id, with the
	// runGen each was taken up in (under errandMu).
	errandLive map[string]int64
	// errandMiss are the reads of an errand's conversation that failed in a
	// row in this run of Spark, by id (under errandMu); see readErrand.
	errandMiss map[string]readMiss

	appsMu    sync.Mutex
	apps      *appHost            // Spark apps, once one was listed or opened; see apps.go
	localApps map[string]localApp // apps opened from a folder, by id (under apps.mu)

	trialOnce sync.Once
	trial     *appdev.Trial // the app being made, tried beside its assistant's conversation; see appdev.go

	termMu    sync.Mutex
	terms     map[string]*openTerminal // the terminals, by assistant; see terminal.go
	termCount int                      // terminals started, for their ids

	used *usage.Recorder // what was used, until the Portal has it; see usage.go

	web *browser.Manager // the browser beside each conversation, once one was asked for (under browserMu); see browser.go

	mobileMu   sync.Mutex
	mobileHost *mobileHost // the Mobile tab's recording core and Inspector server; see mobile.go

	phoneMu    sync.Mutex
	phoneDemo  *devices.Demo  // the demo's made-up phones, once asked for (under phoneMu); see phone.go
	phoneEvery *devices.Every // the phones of every kind plugged in, once asked for (under phoneMu)

	schedMu  sync.Mutex
	liveRuns map[string]bool // the scheduled runs this process follows, by id (under schedMu); see schedules.go
	runGen   atomic.Int64    // goes up when the hubs are dropped: runs started before stop with them
	appRuns  scheduledApps   // scheduled app runs going now; see schedules_app.go
	waking   waker           // the timer that wakes the computer for a schedule; see wake.go
	swept    atomic.Int64    // when ended schedules were last looked for, in Unix nanoseconds; see sweepEnded

	// background is set when Spark was started at sign-in: on Windows it goes
	// straight to the notification area (background.go).
	background bool

	quitting       atomic.Bool // Spark is being ended on purpose: closing does not hide it (background.go)
	closeQ         closeQuestion // the question of what closing the window should do (background.go)
	closing        func(choice string) // what closing the window does, in the tests; nil for closeAs's own
	toldBackground atomic.Bool // the member was told Spark went on in the background
	inTray         atomic.Bool // the window is hidden, with Spark's icon in the notification area
	away           awayState   // what the member hears of meanwhile (background.go)
	notifyMu       sync.Mutex
	notifyReady    bool                   // the system's notifications are set up (under notifyMu)
	notifyRefused  bool                   // the member refused them: not asked again (under notifyMu)
	lang           atomic.Pointer[string] // the page's language, for what Spark says outside it (words.go)
}

// NewApp opens the app's data folder.
func NewApp() (*App, error) {
	st, err := store.Open(store.DefaultDir())
	if err != nil {
		return nil, err
	}
	return &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, platform.Name())}, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go a.toolbox() // asks the Portal what there is, so the page has it when opened
	go a.watchTools(ctx)
	go a.watchUpdates(ctx)
	go a.watchUsage(ctx)
	go a.watchSchedules(ctx)
	go a.watchErrands(ctx)
	if a.main.Settings().StartAtSignIn {
		go func() { _ = autostart.Set(true) }() // where Spark is now: an update may have moved it
	}
	if a.background && platform.IsWindows(platform.Name()) {
		go a.startInBackground()
	}
}

func (a *App) shutdown(context.Context) {
	// Scheduled runs end with the hubs they follow (schedules.go).
	a.runGen.Add(1)
	// The icon goes with Spark, not with a mode switched while the window is
	// hidden, which this is too: the icon is how the window comes back.
	if a.quitting.Load() || !a.inTray.Load() {
		nativewin.HideTray()
	}
	a.appsMu.Lock()
	if a.apps != nil {
		// Open apps end, and their tools with them; the server stays for the
		// next mode (this is also a switch of the demo mode or of lor).
		a.apps.server.EndAll()
		a.apps.mu.Lock()
		a.apps.sessions = map[string]*apps.Dispatcher{}
		a.apps.mu.Unlock()
	}
	a.appsMu.Unlock()
	if b := a.bridge.Load(); b != nil {
		b.Close() // its windows end with it
	}
	a.endTerminals()
	browserMu.Lock()
	web := a.web
	browserMu.Unlock()
	if web != nil {
		web.CloseAll() // the assistants they were for belong to the mode that ends
	}
	a.mu.Lock()
	hubs := a.hubs
	a.hubs = map[string]*chat.Hub{}
	a.mu.Unlock()
	// Each waits a moment for what its connection started: all at once.
	var ending sync.WaitGroup
	for _, h := range hubs {
		ending.Go(h.Disconnect)
	}
	ending.Wait()
	a.resetTools()
	if a.used != nil {
		_ = a.used.Save()
	}
}

func (a *App) emit(event string, payload any) {
	a.heard(event, payload)
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, event, payload)
	}
	if b := a.bridge.Load(); b != nil {
		b.Publish(event, payload) // the windows of one conversation hear it too
	}
}
