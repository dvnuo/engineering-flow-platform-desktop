//go:build darwin && cgo

package browser

// Spark's calls into WebKit on a Mac. Each goes to the main thread
// (sparkOnMain), where AppKit and WebKit are used, and answers through
// sparkReply with the number Go gave it (calls, in view_darwin.go); what the
// pages tell comes back through the functions of webkit_export_darwin.go.
//
// A page is a WKWebView in Spark's window beside Wails's own, above it, and
// placed where the panel asks. Spark's own page is found as Wails made it: the
// WailsWebView in the WailsWindow.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdint.h>
#include <stdlib.h>

// Go's side (webkit_export_darwin.go).
extern void sparkReply(uint64_t req, void *data, int n, char *failure);
extern int sparkPageStarting(uint64_t page, char *address);
extern void sparkPageChanged(uint64_t page, char *address, char *title, int back, int forward);
extern void sparkPageLoaded(uint64_t page, int ok, int domain, long code);
extern void sparkPageDialog(uint64_t page, int kind, char *message, char *def);
extern int sparkPagePopup(uint64_t page, char *address);
extern void sparkPageCrashed(uint64_t page);
extern void sparkPageDocked(uint64_t page);
extern void sparkPageNote(uint64_t page, char *text);
extern char *sparkDownloadStarting(uint64_t page, char *name);
extern void sparkDownloadEnded(uint64_t page, char *part, int ok, char *why);

static void sparkOnMain(dispatch_block_t block) {
	if ([NSThread isMainThread]) {
		block(); // Spark is closing: the main thread runs Go, and no run loop is left
	} else {
		dispatch_async(dispatch_get_main_queue(), block);
	}
}

static NSString *sparkString(const char *s) {
	NSString *out = s ? [NSString stringWithUTF8String:s] : nil;
	return out ? out : @"";
}

static char *sparkC(NSString *s) {
	const char *c = s ? s.UTF8String : NULL;
	return (char *)(c ? c : "");
}

static void sparkDone(uint64_t req) { sparkReply(req, NULL, 0, NULL); }

static void sparkData(uint64_t req, NSData *data) {
	sparkReply(req, (void *)data.bytes, (int)data.length, NULL);
}

static void sparkText(uint64_t req, NSString *text) {
	sparkData(req, [text dataUsingEncoding:NSUTF8StringEncoding]);
}

static void sparkFailed(uint64_t req, NSString *why) {
	sparkReply(req, NULL, 0, sparkC(why.length ? why : @"it did not work"));
}

static int sparkAvailable(void) {
	if (@available(macOS 11.0, *)) {
		return 1;
	}
	return 0;
}

// ---- downloads (macOS 11.3 and later) ----

API_AVAILABLE(macos(11.3))
@interface SparkDownloads : NSObject <WKDownloadDelegate>
@property (nonatomic) uint64_t pageID;
@property (nonatomic, strong) NSMapTable<WKDownload *, NSString *> *parts; // each download, and the file it is written to
@end

@implementation SparkDownloads

- (instancetype)initWithPage:(uint64_t)pageID {
	if ((self = [super init])) {
		_pageID = pageID;
		_parts = [NSMapTable strongToStrongObjectsMapTable];
	}
	return self;
}

- (void)adopt:(WKDownload *)download {
	download.delegate = self;
	[self.parts setObject:@"" forKey:download]; // held until it ends
}

- (void)download:(WKDownload *)download decideDestinationUsingResponse:(NSURLResponse *)response suggestedFilename:(NSString *)suggestedFilename completionHandler:(void (^)(NSURL *))completionHandler {
	char *part = sparkDownloadStarting(self.pageID, sparkC(suggestedFilename.length ? suggestedFilename : @"download"));
	if (!part) {
		[self.parts removeObjectForKey:download];
		completionHandler(nil); // not downloaded
		return;
	}
	NSString *path = sparkString(part);
	free(part);
	[self.parts setObject:path forKey:download];
	completionHandler([NSURL fileURLWithPath:path]);
}

- (void)downloadDidFinish:(WKDownload *)download {
	NSString *part = [self.parts objectForKey:download];
	[self.parts removeObjectForKey:download];
	if (part.length) {
		sparkDownloadEnded(self.pageID, sparkC(part), 1, "");
	}
}

- (void)download:(WKDownload *)download didFailWithError:(NSError *)error resumeData:(NSData *)resumeData {
	NSString *part = [self.parts objectForKey:download];
	[self.parts removeObjectForKey:download];
	if (part.length) {
		[[NSFileManager defaultManager] removeItemAtPath:part error:nil];
		sparkDownloadEnded(self.pageID, sparkC(part), 0, sparkC(error.localizedDescription));
	}
}

// cancelAll stops what is downloading: the page is closing.
- (void)cancelAll {
	for (WKDownload *download in self.parts.keyEnumerator.allObjects) {
		NSString *part = [self.parts objectForKey:download];
		[self.parts removeObjectForKey:download];
		download.delegate = nil;
		[download cancel:^(NSData *resumeData) {}];
		if (part.length) {
			[[NSFileManager defaultManager] removeItemAtPath:part error:nil];
			sparkDownloadEnded(self.pageID, sparkC(part), 0, "the page was closed");
		}
	}
}

@end

// ---- a page ----

static void *SparkObserving = &SparkObserving;

// SparkAway is where a page goes when it is not shown: far outside the
// window, where it is neither seen nor clicked. It is not hidden, as WebKit
// takes a hidden view for one nobody sees and stops drawing it and slows its
// timers, while the assistant still reads it, clicks it and takes pictures.
static const CGFloat SparkAway = -100000;

static NSArray<NSString *> *sparkObserved(void) {
	return @[ @"title", @"URL", @"canGoBack", @"canGoForward", @"loading" ];
}

// sparkAgentName ends the pages' user agent as Safari's does, with the
// version of Safari on this Mac: some pages take a user agent without Safari
// in it for an app's own view, and refuse to sign in there.
static NSString *sparkAgentName(void) {
	NSURL *plist = [NSURL fileURLWithPath:@"/Applications/Safari.app/Contents/Info.plist"];
	NSDictionary *info = [NSDictionary dictionaryWithContentsOfURL:plist error:nil];
	NSString *version = info[@"CFBundleShortVersionString"];
	if (![version isKindOfClass:[NSString class]] || version.length == 0) {
		return nil;
	}
	return [NSString stringWithFormat:@"Version/%@ Safari/605.1.15", version];
}

// sparkSameDocument says whether a navigation only moves within the page's
// document (to #part of it): no page loads, and its address cannot be refused
// as the page's own was not.
static BOOL sparkSameDocument(NSURL *from, WKNavigationAction *action) {
	NSURL *to = action.request.URL;
	if (!from || !to || to.fragment == nil) {
		return NO;
	}
	switch (action.navigationType) {
	case WKNavigationTypeReload:
	case WKNavigationTypeFormSubmitted:
	case WKNavigationTypeFormResubmitted:
		return NO;
	default:
		break;
	}
	NSString *method = action.request.HTTPMethod;
	if (method && ![method isEqualToString:@"GET"]) {
		return NO;
	}
	NSURLComponents *a = [NSURLComponents componentsWithURL:from resolvingAgainstBaseURL:NO];
	NSURLComponents *b = [NSURLComponents componentsWithURL:to resolvingAgainstBaseURL:NO];
	if (!a || !b) {
		return NO;
	}
	a.fragment = nil;
	b.fragment = nil;
	return [a.URL isEqual:b.URL];
}

@interface SparkPage : NSObject <WKNavigationDelegate, WKUIDelegate, NSWindowDelegate>
@property (nonatomic) uint64_t pageID;
@property (nonatomic, strong) WKWebView *view;
@property (nonatomic, weak) NSView *own;          // Spark's own page, which this one lies over
@property (nonatomic, copy) NSString *storeName;  // the data store it keeps what it stores in
@property (nonatomic, strong) NSWindow *popped;   // its window of its own, while it is in one
@property (nonatomic, strong) id downloads;       // SparkDownloads, from macOS 11.3
@property (nonatomic, copy) void (^confirmAnswer)(BOOL);
@property (nonatomic, copy) void (^promptAnswer)(NSString *);
@property (nonatomic) BOOL reported;              // the last navigation said how it ended
@property (nonatomic) NSUInteger allowed;         // navigations let go, counted
@property (nonatomic) BOOL closed;
@end

@implementation SparkPage

- (instancetype)initWithID:(uint64_t)pageID own:(NSView *)own store:(WKWebsiteDataStore *)store {
	if (!(self = [super init])) {
		return nil;
	}
	_pageID = pageID;
	_own = own;
	_reported = YES;
	WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
	config.websiteDataStore = store;
	// Nothing of Spark's in the page's own world: no scripts, no message
	// handlers; pages cannot talk to Spark.
	config.userContentController = [[WKUserContentController alloc] init];
	config.preferences.javaScriptCanOpenWindowsAutomatically = NO;
	NSString *agent = sparkAgentName();
	if (agent) {
		config.applicationNameForUserAgent = agent;
	}
	// Until it is first placed, a page is laid out as on a usual screen, out of sight.
	_view = [[WKWebView alloc] initWithFrame:NSMakeRect(SparkAway, SparkAway, 1280, 800) configuration:config];
	_view.navigationDelegate = self;
	_view.UIDelegate = self;
	_view.allowsBackForwardNavigationGestures = YES;
	// Its top stays where it is while the window changes size, until the panel places it again.
	_view.autoresizingMask = own.superview.isFlipped ? NSViewMaxYMargin : NSViewMinYMargin;
	[own.superview addSubview:_view positioned:NSWindowAbove relativeTo:own];
	for (NSString *key in sparkObserved()) {
		[_view addObserver:self forKeyPath:key options:0 context:SparkObserving];
	}
	return self;
}

- (void)tell {
	if (self.closed) {
		return;
	}
	WKWebView *v = self.view;
	sparkPageChanged(self.pageID, sparkC(v.URL.absoluteString), sparkC(v.title), v.canGoBack ? 1 : 0, v.canGoForward ? 1 : 0);
}

- (void)observeValueForKeyPath:(NSString *)keyPath ofObject:(id)object change:(NSDictionary *)change context:(void *)context {
	if (context != SparkObserving) {
		[super observeValueForKeyPath:keyPath ofObject:object change:change context:context];
		return;
	}
	if (self.closed) {
		return;
	}
	[self tell];
	if ([keyPath isEqualToString:@"loading"] && !self.view.loading && !self.reported) {
		// A load that ended without saying how: taken for done, once what
		// WebKit tells in the same turn (a failure) has been told.
		__weak SparkPage *weak = self;
		dispatch_async(dispatch_get_main_queue(), ^{
			SparkPage *p = weak;
			if (p && !p.closed && !p.reported && !p.view.loading) {
				p.reported = YES;
				sparkPageLoaded(p.pageID, 1, 0, 0);
			}
		});
	}
}

// ---- where it goes ----

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
	if (self.closed) {
		decisionHandler(WKNavigationActionPolicyCancel);
		return;
	}
	// A frame of the page goes where the page sends it, as on Windows; a new
	// window opens in a new tab, or in this page when no more tabs open
	// (createWebViewWithConfiguration), and is asked about there.
	if (!action.targetFrame.isMainFrame || sparkSameDocument(webView.URL, action)) {
		decisionHandler(WKNavigationActionPolicyAllow);
		return;
	}
	if (!sparkPageStarting(self.pageID, sparkC(action.request.URL.absoluteString))) {
		decisionHandler(WKNavigationActionPolicyCancel);
		if (!webView.loading) {
			sparkPageLoaded(self.pageID, 0, 2, 102); // nothing loads
		}
		return;
	}
	if (@available(macOS 11.3, *)) {
		if (action.shouldPerformDownload) {
			decisionHandler(WKNavigationActionPolicyDownload);
			if (!webView.loading) {
				sparkPageLoaded(self.pageID, 0, 2, 102); // a download, not a page
			}
			return;
		}
	}
	decisionHandler(WKNavigationActionPolicyAllow);
	// Spark now waits for the page (Tab.starting): should WebKit never start
	// the load, or end it without saying (a 204 answer), it is taken for done.
	self.reported = NO;
	NSUInteger mine = ++self.allowed;
	__weak SparkPage *weak = self;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
		SparkPage *p = weak;
		if (p && !p.closed && p.allowed == mine && !p.reported && !p.view.loading) {
			p.reported = YES;
			sparkPageLoaded(p.pageID, 1, 0, 0);
		}
	});
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationResponse:(WKNavigationResponse *)navigationResponse decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
	BOOL attachment = NO;
	if ([navigationResponse.response isKindOfClass:[NSHTTPURLResponse class]]) {
		NSDictionary *headers = [(NSHTTPURLResponse *)navigationResponse.response allHeaderFields];
		for (id key in headers) {
			id value = headers[key];
			if ([key isKindOfClass:[NSString class]] && [key caseInsensitiveCompare:@"Content-Disposition"] == NSOrderedSame &&
				[value isKindOfClass:[NSString class]]) {
				attachment = [[value lowercaseString] hasPrefix:@"attachment"];
			}
		}
	}
	if (!self.closed && navigationResponse.forMainFrame && (attachment || !navigationResponse.canShowMIMEType)) {
		if (@available(macOS 11.3, *)) {
			decisionHandler(WKNavigationResponsePolicyDownload);
			return;
		}
		NSString *line = [NSString stringWithFormat:@"Spark did not download %@: downloads need macOS 11.3 or later", navigationResponse.response.URL.absoluteString];
		sparkPageNote(self.pageID, sparkC(line));
		decisionHandler(WKNavigationResponsePolicyCancel);
		return;
	}
	decisionHandler(WKNavigationResponsePolicyAllow);
}

- (void)adopt:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	if (self.closed) {
		[download cancel:^(NSData *resumeData) {}];
		return;
	}
	if (!self.downloads) {
		self.downloads = [[SparkDownloads alloc] initWithPage:self.pageID];
	}
	[(SparkDownloads *)self.downloads adopt:download];
}

- (void)webView:(WKWebView *)webView navigationAction:(WKNavigationAction *)navigationAction didBecomeDownload:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	[self adopt:download];
}

- (void)webView:(WKWebView *)webView navigationResponse:(WKNavigationResponse *)navigationResponse didBecomeDownload:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	[self adopt:download];
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
	self.reported = NO;
	[self tell];
}

- (void)webView:(WKWebView *)webView didReceiveServerRedirectForProvisionalNavigation:(WKNavigation *)navigation {
	[self tell];
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
	[self tell];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
	if (self.closed) {
		return;
	}
	self.reported = YES;
	[self tell];
	sparkPageLoaded(self.pageID, 1, 0, 0);
}

- (void)failed:(NSError *)error {
	if (self.closed) {
		return;
	}
	self.reported = YES;
	int domain = 0;
	if ([error.domain isEqualToString:NSURLErrorDomain]) {
		domain = 1;
	} else if ([error.domain isEqualToString:@"WebKitErrorDomain"]) {
		domain = 2;
	}
	[self tell];
	sparkPageLoaded(self.pageID, 0, domain, (long)error.code);
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self failed:error];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self failed:error];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)webView {
	if (!self.closed) {
		sparkPageCrashed(self.pageID);
	}
}

// ---- what the page asks ----

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration forNavigationAction:(WKNavigationAction *)navigationAction windowFeatures:(WKWindowFeatures *)windowFeatures {
	// A page that would open another window opens in a new tab (Spark makes
	// it, apart from this page), or in this one when no more tabs open.
	NSURL *url = navigationAction.request.URL;
	if (!self.closed && url && !sparkPagePopup(self.pageID, sparkC(url.absoluteString))) {
		[webView loadRequest:navigationAction.request];
	}
	return nil;
}

- (void)webView:(WKWebView *)webView runJavaScriptAlertPanelWithMessage:(NSString *)message initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(void))completionHandler {
	completionHandler(); // answered at once; the assistant is told what it said
	if (!self.closed) {
		sparkPageDialog(self.pageID, 1, sparkC(message), "");
	}
}

- (void)webView:(WKWebView *)webView runJavaScriptConfirmPanelWithMessage:(NSString *)message initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))completionHandler {
	if (self.closed) {
		completionHandler(NO);
		return;
	}
	[self answer:NO text:nil]; // one question at a time
	self.confirmAnswer = completionHandler;
	sparkPageDialog(self.pageID, 2, sparkC(message), "");
}

- (void)webView:(WKWebView *)webView runJavaScriptTextInputPanelWithPrompt:(NSString *)prompt defaultText:(NSString *)defaultText initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSString *))completionHandler {
	if (self.closed) {
		completionHandler(nil);
		return;
	}
	[self answer:NO text:nil];
	self.promptAnswer = completionHandler;
	sparkPageDialog(self.pageID, 3, sparkC(prompt), sparkC(defaultText));
}

// answer answers the page's open question: the member's answer, or no.
- (void)answer:(BOOL)accept text:(NSString *)text {
	void (^confirm)(BOOL) = self.confirmAnswer;
	void (^prompt)(NSString *) = self.promptAnswer;
	self.confirmAnswer = nil;
	self.promptAnswer = nil;
	if (confirm) {
		confirm(accept);
	}
	if (prompt) {
		prompt(accept ? (text ? text : @"") : nil);
	}
}

// A file the page asks for is one the member picks, in a sheet on Spark's window.
- (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))completionHandler {
	NSWindow *window = webView.window;
	if (self.closed || !window) {
		completionHandler(nil);
		return;
	}
	NSOpenPanel *panel = [NSOpenPanel openPanel];
	panel.allowsMultipleSelection = parameters.allowsMultipleSelection;
	if (@available(macOS 10.13.4, *)) {
		panel.canChooseDirectories = parameters.allowsDirectories;
	}
	panel.canChooseFiles = YES;
	[panel beginSheetModalForWindow:window completionHandler:^(NSModalResponse result) {
		completionHandler(result == NSModalResponseOK ? panel.URLs : nil);
	}];
}

#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 120000
// The camera and the microphone: no.
- (void)webView:(WKWebView *)webView requestMediaCapturePermissionForOrigin:(WKSecurityOrigin *)origin initiatedByFrame:(WKFrameInfo *)frame type:(WKMediaCaptureType)type decisionHandler:(void (^)(WKPermissionDecision))decisionHandler API_AVAILABLE(macos(12.0)) {
	decisionHandler(WKPermissionDecisionDeny);
}
#endif

// ---- Spark's calls ----

// placeAt puts the page over pixels of Spark's own page (its window's pixels,
// from its top left), or puts it away (SparkAway). A page put away keeps its
// size, and its layout, for the assistant.
- (void)placeAt:(NSRect)pixels visible:(BOOL)visible {
	if (self.popped) {
		return; // its window holds it
	}
	NSView *own = self.own;
	if (visible && own.window && pixels.size.width > 0 && pixels.size.height > 0) {
		CGFloat scale = own.window.backingScaleFactor > 0 ? own.window.backingScaleFactor : 1;
		NSRect r = NSMakeRect(pixels.origin.x / scale, pixels.origin.y / scale, pixels.size.width / scale, pixels.size.height / scale);
		if (!own.isFlipped) {
			r.origin.y = NSHeight(own.bounds) - r.origin.y - r.size.height;
		}
		self.view.frame = [self.view.superview convertRect:r fromView:own];
		return;
	}
	[self giveKeysBack];
	[self.view setFrameOrigin:NSMakePoint(SparkAway, SparkAway)];
}

// giveKeysBack gives the keyboard back to Spark's own page when this one had it.
- (void)giveKeysBack {
	NSWindow *window = self.view.window;
	if (!self.own || window != self.own.window) {
		return; // in a window of its own: that window's keys are its own
	}
	NSResponder *first = window.firstResponder;
	if ([first isKindOfClass:[NSView class]] && [(NSView *)first isDescendantOf:self.view]) {
		[window makeFirstResponder:self.own];
	}
}

// popOut moves the page into a window of its own, cascaded from the top left
// of the screen Spark's window is on; n windows are open already.
- (void)popOut:(int)n title:(NSString *)title activate:(BOOL)activate {
	if (self.popped) {
		if (activate) {
			[self raise];
		}
		return;
	}
	NSScreen *screen = self.own.window.screen ?: NSScreen.mainScreen;
	NSRect area = screen.visibleFrame;
	CGFloat w = MIN(1200, NSWidth(area) * 0.7), h = MIN(820, NSHeight(area) * 0.8);
	CGFloat step = 28 * (n % 10);
	NSRect frame = NSMakeRect(NSMinX(area) + 60 + step, NSMaxY(area) - 60 - step - h, w, h);
	NSWindow *window = [[NSWindow alloc] initWithContentRect:frame
		styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable)
		backing:NSBackingStoreBuffered defer:NO];
	window.releasedWhenClosed = NO;
	window.title = title;
	window.minSize = NSMakeSize(420, 300);
	window.delegate = self;
	[self giveKeysBack];
	[self.view removeFromSuperview];
	self.view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
	self.view.frame = window.contentView.bounds;
	[window.contentView addSubview:self.view];
	self.popped = window;
	if (activate) {
		[window makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
	} else {
		[window orderFront:nil];
	}
}

// dock puts the page back over Spark's own page, put away until it is placed.
- (void)dock {
	NSWindow *window = self.popped;
	if (!window) {
		return;
	}
	self.popped = nil;
	window.delegate = nil;
	[window makeFirstResponder:nil];
	[self.view removeFromSuperview];
	NSView *own = self.own;
	if (own.superview) {
		self.view.autoresizingMask = own.superview.isFlipped ? NSViewMaxYMargin : NSViewMinYMargin;
		[self.view setFrameOrigin:NSMakePoint(SparkAway, SparkAway)];
		[own.superview addSubview:self.view positioned:NSWindowAbove relativeTo:own];
	}
	[window orderOut:nil];
	[window close];
}

- (void)raise {
	[self.popped makeKeyAndOrderFront:nil];
	[NSApp activateIgnoringOtherApps:YES];
}

// The member closes the window: Spark puts the page back in the panel.
- (BOOL)windowShouldClose:(NSWindow *)sender {
	if (!self.closed) {
		sparkPageDocked(self.pageID);
	}
	return NO;
}

- (void)close {
	if (self.closed) {
		return;
	}
	self.closed = YES;
	[self answer:NO text:nil];
	if (@available(macOS 11.3, *)) {
		[(SparkDownloads *)self.downloads cancelAll];
	}
	for (NSString *key in sparkObserved()) {
		[self.view removeObserver:self forKeyPath:key context:SparkObserving];
	}
	[self giveKeysBack];
	self.view.navigationDelegate = nil;
	self.view.UIDelegate = nil;
	[self.view stopLoading];
	[self.view removeFromSuperview];
	self.view = nil;
	if (self.popped) {
		NSWindow *window = self.popped;
		self.popped = nil;
		window.delegate = nil;
		[window orderOut:nil];
		[window close];
	}
}

@end

// ---- the pages, and where they keep what they store ----

static NSMutableDictionary<NSNumber *, SparkPage *> *sparkPages; // on the main thread alone
static NSMutableDictionary<NSString *, WKWebsiteDataStore *> *sparkStores; // by name: the shared profile's, and each named profile's
static NSInteger sparkEvents;

// sparkStoreUsed says whether an open page keeps what it stores in the store named name.
static BOOL sparkStoreUsed(NSString *name) {
	for (SparkPage *p in sparkPages.allValues) {
		if (!p.closed && [p.storeName isEqualToString:name]) {
			return YES;
		}
	}
	return NO;
}

// sparkOwnPage is Wails's web view of Spark's own page, in Spark's window.
static NSView *sparkOwnPage(void) {
	Class windowClass = NSClassFromString(@"WailsWindow");
	Class viewClass = NSClassFromString(@"WailsWebView");
	if (!viewClass) {
		return nil;
	}
	for (NSWindow *window in NSApp.windows) {
		if (windowClass && ![window isKindOfClass:windowClass]) {
			continue;
		}
		for (NSView *view in window.contentView.subviews) {
			if ([view isKindOfClass:viewClass]) {
				return view;
			}
		}
	}
	return nil;
}

// sparkDataStore is the data store named name: on macOS 14 and later the one
// WebKit keeps by that name, which lasts; before, one that lasts while Spark runs.
static WKWebsiteDataStore *sparkDataStore(NSString *name) {
	if (!sparkStores) {
		sparkStores = [NSMutableDictionary dictionary];
	}
	WKWebsiteDataStore *store = sparkStores[name];
	if (store) {
		return store;
	}
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 140000
	if (@available(macOS 14.0, *)) {
		NSUUID *uuid = name.length ? [[NSUUID alloc] initWithUUIDString:name] : nil;
		if (uuid) {
			store = [WKWebsiteDataStore dataStoreForIdentifier:uuid];
		}
	}
#endif
	if (!store) {
		store = [WKWebsiteDataStore nonPersistentDataStore];
	}
	sparkStores[name] = store;
	return store;
}

static void sparkOpen(uint64_t page, uint64_t req, const char *store) {
	@autoreleasepool { // Go's thread has none
		NSString *name = sparkString(store);
		sparkOnMain(^{
			if (@available(macOS 11.0, *)) {
			} else {
				sparkFailed(req, @"the browser needs macOS 11 or later");
				return;
			}
			if (!sparkPages) {
				sparkPages = [NSMutableDictionary dictionary];
			}
			if (sparkPages[@(page)]) {
				sparkDone(req);
				return;
			}
			NSView *own = sparkOwnPage();
			if (!own || !own.superview) {
				sparkFailed(req, @"Spark's window is not open");
				return;
			}
			SparkPage *made = [[SparkPage alloc] initWithID:page own:own store:sparkDataStore(name)];
			made.storeName = name;
			sparkPages[@(page)] = made;
			sparkDone(req);
		});
	}
}

#define SPARK_PAGE(page, req) \
	SparkPage *p = sparkPages[@(page)]; \
	if (!p || p.closed) { \
		sparkFailed(req, @"the page was closed"); \
		return; \
	}

static void sparkNavigate(uint64_t page, uint64_t req, const char *address) {
	@autoreleasepool {
		NSString *a = sparkString(address);
		sparkOnMain(^{
			SPARK_PAGE(page, req)
			NSURL *url = [NSURL URLWithString:a]; // ASCII alone (asciiAddress)
			if (!url) {
				sparkFailed(req, @"Spark could not read the address");
				return;
			}
			[p.view loadRequest:[NSURLRequest requestWithURL:url]];
			sparkDone(req);
		});
	}
}

static void sparkGo(uint64_t page, uint64_t req, int how) {
	sparkOnMain(^{
		SPARK_PAGE(page, req)
		switch (how) {
		case 0:
			[p.view goBack];
			break;
		case 1:
			[p.view goForward];
			break;
		case 2:
			[p.view reload];
			break;
		default:
			[p.view stopLoading];
			break;
		}
		sparkDone(req);
	});
}

static void sparkPlace(uint64_t page, uint64_t req, double x, double y, double w, double h, int visible) {
	sparkOnMain(^{
		SparkPage *p = sparkPages[@(page)];
		if (p && !p.closed) {
			[p placeAt:NSMakeRect(x, y, w, h) visible:visible != 0];
		}
		sparkDone(req);
	});
}

static void sparkAnswer(uint64_t page, uint64_t req, int accept, const char *text) {
	@autoreleasepool {
		NSString *t = sparkString(text);
		sparkOnMain(^{
			SparkPage *p = sparkPages[@(page)];
			[p answer:accept != 0 text:t];
			sparkDone(req);
		});
	}
}

static void sparkClose(uint64_t page, uint64_t req) {
	sparkOnMain(^{
		SparkPage *p = sparkPages[@(page)];
		if (p) {
			[sparkPages removeObjectForKey:@(page)];
			[p close];
		}
		sparkDone(req);
	});
}

static NSString *sparkScriptError(NSError *error) {
	NSString *message = error.userInfo[@"WKJavaScriptExceptionMessage"];
	if ([message isKindOfClass:[NSString class]] && message.length) {
		return message;
	}
	return error.localizedDescription;
}

static void sparkScript(uint64_t page, uint64_t req, const char *body) {
	@autoreleasepool {
		NSString *b = sparkString(body);
		sparkOnMain(^{
			SPARK_PAGE(page, req)
			if (@available(macOS 11.0, *)) {
				// Spark's own world of the page, where the page's scripts never reach.
				WKContentWorld *world = [WKContentWorld worldWithName:@"spark"];
				[p.view callAsyncJavaScript:b arguments:@{} inFrame:nil inContentWorld:world completionHandler:^(id result, NSError *error) {
					if (error) {
						sparkFailed(req, sparkScriptError(error));
					} else if (![result isKindOfClass:[NSString class]]) {
						sparkFailed(req, @"the page's answer was not text");
					} else {
						sparkText(req, (NSString *)result);
					}
				}];
			} else {
				sparkFailed(req, @"the browser needs macOS 11 or later");
			}
		});
	}
}

// sparkMouse hands the page's view a mouse event at x, y of the view, in its
// points (the page's CSS pixels: the page is not zoomed). The event is given
// to the view itself, never to the window or the system.
static void sparkMouse(uint64_t page, uint64_t req, int kind, double x, double y) {
	sparkOnMain(^{
		SPARK_PAGE(page, req)
		WKWebView *v = p.view;
		NSWindow *window = v.window;
		if (!window) {
			sparkFailed(req, @"the page is not in Spark's window");
			return;
		}
		NSPoint at = NSMakePoint(x, v.isFlipped ? y : NSHeight(v.bounds) - y);
		NSPoint inWindow = [v convertPoint:at toView:nil];
		NSEventType type = kind == 1 ? NSEventTypeLeftMouseDown : (kind == 2 ? NSEventTypeLeftMouseUp : NSEventTypeMouseMoved);
		NSEvent *event = [NSEvent mouseEventWithType:type location:inWindow modifierFlags:0 timestamp:[NSProcessInfo processInfo].systemUptime
			windowNumber:window.windowNumber context:nil eventNumber:(NSInteger)++sparkEvents clickCount:(kind == 0 ? 0 : 1) pressure:(kind == 1 ? 1.0f : 0.0f)];
		if (!event) {
			sparkFailed(req, @"the click could not be made");
			return;
		}
		switch (kind) {
		case 1:
			[v mouseDown:event];
			break;
		case 2:
			[v mouseUp:event];
			break;
		default:
			[v mouseMoved:event];
			break;
		}
		sparkDone(req);
	});
}

static NSData *sparkPNGOfImage(NSImage *image) {
	CGImageRef cg = [image CGImageForProposedRect:NULL context:nil hints:nil];
	if (!cg) {
		return nil;
	}
	NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithCGImage:cg];
	return [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
}

// sparkPNGOfPDF draws the page WebKit gave as a PDF, one pixel a point, from
// its top, at most width × height.
static NSData *sparkPNGOfPDF(NSData *pdf, double width, double height) {
	NSPDFImageRep *page = [NSPDFImageRep imageRepWithData:pdf];
	if (!page) {
		return nil;
	}
	NSRect bounds = page.bounds;
	NSInteger w = (NSInteger)ceil(width > 0 ? MIN(bounds.size.width, width) : bounds.size.width);
	NSInteger h = (NSInteger)ceil(height > 0 ? MIN(bounds.size.height, height) : bounds.size.height);
	if (w < 1 || h < 1) {
		return nil;
	}
	NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:w pixelsHigh:h bitsPerSample:8
		samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
	if (!bitmap) {
		return nil;
	}
	bitmap.size = NSMakeSize(w, h);
	NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:bitmap];
	[NSGraphicsContext saveGraphicsState];
	[NSGraphicsContext setCurrentContext:context];
	[[NSColor whiteColor] setFill];
	NSRectFill(NSMakeRect(0, 0, w, h));
	// The PDF's top at the picture's top: what is below height is left out.
	[page drawInRect:NSMakeRect(0, h - bounds.size.height, bounds.size.width, bounds.size.height)];
	[NSGraphicsContext restoreGraphicsState];
	return [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
}

static void sparkPicture(uint64_t page, uint64_t req, int full, double width, double height) {
	sparkOnMain(^{
		SPARK_PAGE(page, req)
		if (!full) {
			[p.view takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *image, NSError *error) {
				NSData *png = image ? sparkPNGOfImage(image) : nil;
				if (png) {
					sparkData(req, png);
				} else {
					sparkFailed(req, error.localizedDescription);
				}
			}];
			return;
		}
		if (@available(macOS 11.0, *)) {
			// All of the page: WebKit draws its whole content as one PDF page.
			[p.view createPDFWithConfiguration:nil completionHandler:^(NSData *pdf, NSError *error) {
				NSData *png = pdf ? sparkPNGOfPDF(pdf, width, height) : nil;
				if (png) {
					sparkData(req, png);
				} else {
					sparkFailed(req, error.localizedDescription);
				}
			}];
		} else {
			sparkFailed(req, @"the browser needs macOS 11 or later");
		}
	});
}

// ---- a page in a window of its own ----

static void sparkPopOut(uint64_t page, uint64_t req, int n, const char *title, int activate) {
	@autoreleasepool {
		NSString *t = sparkString(title);
		sparkOnMain(^{
			SPARK_PAGE(page, req)
			[p popOut:n title:t activate:activate != 0];
			sparkDone(req);
		});
	}
}

static void sparkDock(uint64_t page, uint64_t req) {
	sparkOnMain(^{
		SparkPage *p = sparkPages[@(page)];
		if (p && !p.closed) {
			[p dock];
		}
		sparkDone(req);
	});
}

static void sparkRetitle(uint64_t page, uint64_t req, const char *title, int attention) {
	@autoreleasepool {
		NSString *t = sparkString(title);
		sparkOnMain(^{
			SparkPage *p = sparkPages[@(page)];
			if (p && !p.closed && p.popped) {
				p.popped.title = t;
				if (attention) {
					[NSApp requestUserAttention:NSInformationalRequest];
				}
			}
			sparkDone(req);
		});
	}
}

static void sparkRaise(uint64_t page, uint64_t req) {
	sparkOnMain(^{
		SparkPage *p = sparkPages[@(page)];
		if (p && !p.closed && p.popped) {
			[p raise];
		}
		sparkDone(req);
	});
}

// sparkTop is the top of the main screen: windows are placed from its top left.
static CGFloat sparkTop(void) {
	NSScreen *main = NSScreen.screens.firstObject;
	return main ? NSMaxY(main.frame) : 0;
}

// sparkScreen answers the visible part of the page window's screen as
// "x y width height", in points from the main screen's top left.
static void sparkScreen(uint64_t page, uint64_t req) {
	sparkOnMain(^{
		SPARK_PAGE(page, req)
		NSWindow *window = p.popped ?: p.own.window;
		NSScreen *screen = window.screen ?: NSScreen.mainScreen;
		if (!screen) {
			sparkFailed(req, @"no screen was found");
			return;
		}
		NSRect r = screen.visibleFrame;
		sparkText(req, [NSString stringWithFormat:@"%.0f %.0f %.0f %.0f", NSMinX(r), sparkTop() - NSMaxY(r), NSWidth(r), NSHeight(r)]);
	});
}

static void sparkFrame(uint64_t page, uint64_t req, double x, double y, double w, double h) {
	sparkOnMain(^{
		SPARK_PAGE(page, req)
		NSWindow *window = p.popped;
		if (!window) {
			sparkFailed(req, @"the page is not in a window of its own");
			return;
		}
		if (window.miniaturized) {
			[window deminiaturize:nil];
		}
		[window setFrame:NSMakeRect(x, sparkTop() - y - h, w, h) display:YES];
		[window orderFront:nil];
		sparkDone(req);
	});
}

// sparkLetGo lets go of the data stores no open page uses: one that lasts
// only while Spark runs is gone with it.
static void sparkLetGo(uint64_t req) {
	sparkOnMain(^{
		for (NSString *name in sparkStores.allKeys) {
			if (!sparkStoreUsed(name)) {
				[sparkStores removeObjectForKey:name];
			}
		}
		sparkDone(req);
	});
}

static void sparkRemoveStore(NSString *name, int tries, uint64_t req) {
	if (sparkStoreUsed(name) || sparkStores[name]) {
		sparkText(req, @"0"); // a page uses it again
		return;
	}
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 140000
	if (@available(macOS 14.0, *)) {
		NSUUID *uuid = name.length ? [[NSUUID alloc] initWithUUIDString:name] : nil;
		if (uuid) {
			[WKWebsiteDataStore removeDataStoreForIdentifier:uuid completionHandler:^(NSError *error) {
				if (!error) {
					sparkText(req, @"1");
				} else if (tries > 0) {
					// WebKit lets go of a store a moment after its last page.
					dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 250 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
						sparkRemoveStore(name, tries - 1, req);
					});
				} else {
					sparkText(req, @"0"); // kept, and empty
				}
			}];
			return;
		}
	} else if (name.length) {
		sparkText(req, @"1"); // it lasted only while Spark ran, and it is let go
		return;
	}
#else
	if (name.length) {
		sparkText(req, @"1"); // it lasted only while Spark ran, and it is let go
		return;
	}
#endif
	sparkText(req, @"0");
}

// sparkForget removes what the pages stored in the store named store, then
// the store itself when WebKit lets it (macOS 14 and later); it answers "1"
// when the store went. A store an open page uses stays.
static void sparkForget(uint64_t req, const char *store) {
	@autoreleasepool {
		NSString *name = sparkString(store);
		sparkOnMain(^{
			if (name.length && sparkStoreUsed(name)) {
				sparkText(req, @"0");
				return;
			}
			__block WKWebsiteDataStore *data = name.length ? sparkStores[name] : nil;
			if (name.length) {
				[sparkStores removeObjectForKey:name];
			}
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 140000
			if (!data && name.length) {
				if (@available(macOS 14.0, *)) {
					NSUUID *uuid = [[NSUUID alloc] initWithUUIDString:name];
					if (uuid) {
						data = [WKWebsiteDataStore dataStoreForIdentifier:uuid];
					}
				}
			}
#endif
			if (!data) {
				sparkRemoveStore(name, 0, req);
				return;
			}
			[data removeDataOfTypes:[WKWebsiteDataStore allWebsiteDataTypes] modifiedSince:[NSDate distantPast] completionHandler:^{
				data = nil; // let go before WebKit is asked to remove the store
				dispatch_async(dispatch_get_main_queue(), ^{
					sparkRemoveStore(name, 8, req);
				});
			}];
		});
	}
}
*/
import "C"

import (
	"context"
	"unsafe"
)

// ask makes a call on the main thread and waits for its answer.
func ask(ctx context.Context, start func(req C.uint64_t)) ([]byte, error) {
	id, ch := calls.add()
	start(C.uint64_t(id))
	return calls.wait(ctx, id, ch)
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func wkAvailable() bool { return C.sparkAvailable() != 0 }

func wkOpen(ctx context.Context, page uint64, store string) error {
	cs := C.CString(store)
	defer C.free(unsafe.Pointer(cs))
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkOpen(C.uint64_t(page), req, cs) })
	return err
}

func wkNavigate(ctx context.Context, page uint64, address string) error {
	cs := C.CString(address)
	defer C.free(unsafe.Pointer(cs))
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkNavigate(C.uint64_t(page), req, cs) })
	return err
}

func wkGo(ctx context.Context, page uint64, how int) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkGo(C.uint64_t(page), req, C.int(how)) })
	return err
}

func wkPlace(ctx context.Context, page uint64, r rect, visible bool) error {
	_, err := ask(ctx, func(req C.uint64_t) {
		C.sparkPlace(C.uint64_t(page), req, C.double(r.x), C.double(r.y), C.double(r.w), C.double(r.h), cbool(visible))
	})
	return err
}

func wkAnswer(ctx context.Context, page uint64, accept bool, text string) error {
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkAnswer(C.uint64_t(page), req, cbool(accept), cs) })
	return err
}

func wkClose(ctx context.Context, page uint64) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkClose(C.uint64_t(page), req) })
	return err
}

func wkScript(ctx context.Context, page uint64, body string) ([]byte, error) {
	cs := C.CString(body)
	defer C.free(unsafe.Pointer(cs))
	return ask(ctx, func(req C.uint64_t) { C.sparkScript(C.uint64_t(page), req, cs) })
}

func wkMouse(ctx context.Context, page uint64, kind int, x, y float64) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkMouse(C.uint64_t(page), req, C.int(kind), C.double(x), C.double(y)) })
	return err
}

func wkPicture(ctx context.Context, page uint64, full bool, width, height float64) ([]byte, error) {
	return ask(ctx, func(req C.uint64_t) {
		C.sparkPicture(C.uint64_t(page), req, cbool(full), C.double(width), C.double(height))
	})
}

func wkPopOut(ctx context.Context, page uint64, n int, title string, activate bool) error {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkPopOut(C.uint64_t(page), req, C.int(n), cs, cbool(activate)) })
	return err
}

func wkDock(ctx context.Context, page uint64) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkDock(C.uint64_t(page), req) })
	return err
}

func wkRetitle(ctx context.Context, page uint64, title string, attention bool) error {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkRetitle(C.uint64_t(page), req, cs, cbool(attention)) })
	return err
}

func wkRaise(ctx context.Context, page uint64) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkRaise(C.uint64_t(page), req) })
	return err
}

func wkScreen(ctx context.Context, page uint64) ([]byte, error) {
	return ask(ctx, func(req C.uint64_t) { C.sparkScreen(C.uint64_t(page), req) })
}

func wkFrame(ctx context.Context, page uint64, r rect) error {
	_, err := ask(ctx, func(req C.uint64_t) {
		C.sparkFrame(C.uint64_t(page), req, C.double(r.x), C.double(r.y), C.double(r.w), C.double(r.h))
	})
	return err
}

func wkLetGo(ctx context.Context) error {
	_, err := ask(ctx, func(req C.uint64_t) { C.sparkLetGo(req) })
	return err
}

func wkForget(ctx context.Context, store string) (bool, error) {
	cs := C.CString(store)
	defer C.free(unsafe.Pointer(cs))
	b, err := ask(ctx, func(req C.uint64_t) { C.sparkForget(req, cs) })
	return string(b) == "1", err
}
