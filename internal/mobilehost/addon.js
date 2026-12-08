// Spark's additions to the Appium Inspector it bundles (internal/mobilehost):
// the session view starts in Tap/Swipe By Coordinates, so the member uses the
// phone directly; while the screen shows the app loading, the page source is
// watched in the background and the screen refreshed once the loading is
// over; the Inspector's own recorder (its Start Recording button and Recorder
// tab) is hidden, since mobile-auto records everything; and a note says so,
// in the language of Spark's page (?spark_lang=).
// The Inspector's own files are not touched; inspector.go adds this script to
// its page. Ported from the EFP Portal's inspector_addon.js.
(function () {
  "use strict";

  const DISMISSED_KEY = "spark.inspector.hint.dismissed";
  const LANG = (function () {
    try {
      return new URLSearchParams(window.location.search).get("spark_lang") || "en";
    } catch (_error) {
      return "en";
    }
  })();
  const WORDS = {
    en: {
      recording: "Recording.",
      hint:
        "Every tap, swipe, and key you send through this Inspector is recorded by mobile-auto; there is nothing to start here (the Inspector’s own recorder is hidden). " +
        "Tap and swipe on the screenshot as on the phone. While the app shows it is loading, the screen refreshes by itself once the loading is over; " +
        "otherwise press Refresh Source & Screenshot when the device is ready. To type into a field, switch to Select Elements, pick the field, and use Send Keys. " +
        "When you are done, press Save recording above the Inspector.",
      gotIt: "Got it",
      loading: "The app is loading; the screen refreshes once it is done. You can keep working.",
    },
    "zh-Hans": {
      recording: "正在录制。",
      hint:
        "你在这个 Inspector 里的每次点击、滑动和按键都由 mobile-auto 记录，这里不需要再开始录制（Inspector 自带的录制器已隐藏）。" +
        "在截图上点击和滑动，就像在手机上一样。App 显示加载中时，加载结束后屏幕会自动刷新；" +
        "否则设备就绪后按 Refresh Source & Screenshot。要在输入框里打字，切换到 Select Elements，选中输入框，再用 Send Keys。" +
        "完成后，按 Inspector 上方的“保存录制”。",
      gotIt: "知道了",
      loading: "App 正在加载，加载完成后屏幕会刷新，你可以继续操作。",
    },
    "zh-Hant-HK": {
      recording: "正在錄製。",
      hint:
        "你在這個 Inspector 內的每次點擊、滑動和按鍵都由 mobile-auto 記錄，這裡不需要再開始錄製（Inspector 自帶的錄製器已隱藏）。" +
        "在截圖上點擊和滑動，就像在手機上一樣。App 顯示載入中時，載入完成後畫面會自動重新整理；" +
        "否則裝置就緒後按 Refresh Source & Screenshot。要在輸入欄內打字，切換到 Select Elements，選中輸入欄，再用 Send Keys。" +
        "完成後，按 Inspector 上方的「儲存錄製」。",
      gotIt: "知道了",
      loading: "App 正在載入，載入完成後畫面會重新整理，你可以繼續操作。",
    },
  };
  const T = WORDS[LANG] || WORDS.en;

  // The three screenshot mode buttons carry no stable ids; their Tabler
  // icons do: object-scan is Select Elements, crosshair is Tap/Swipe By
  // Coordinates (ScreenshotControls.jsx in appium-inspector).
  const SELECT_ICON = "tabler-icon-object-scan";
  const TAP_SWIPE_ICON = "tabler-icon-crosshair";
  // The Inspector's Refresh Source & Screenshot button (GeneralControlsGroup.jsx).
  const REFRESH_BUTTON_ID = "btnReload";
  // The Inspector's own recorder only turns commands into code; mobile-auto
  // records every command on its way to the device. Its Start/Pause Recording
  // button (GeneralControlsGroup.jsx) and Recorder tab (SessionInspectorTabs.jsx)
  // are hidden so nobody looks for them.
  const HIDE_STYLE = '#btnStartRecording,#btnPause,.ant-tabs-tab[data-node-key="recorder"]{display:none !important}';
  // After an action the Inspector refreshes once, at once. When that source
  // shows the app loading (a progress indicator, a "loading" text), the
  // source is fetched again in the background every LOADING_POLL_MS (the
  // Inspector's own refresh covers the screen with a spinner and blocks it,
  // so it is pressed only once, at the end), slowing to LOADING_SLOW_MS once
  // the source has not changed for LOADING_SLOW_AFTER polls, until the signs
  // of loading are gone or LOADING_MAX_MS is up. A screen without such signs
  // is left alone.
  const LOADING_POLL_MS = 2000;
  const LOADING_SLOW_MS = 4000;
  const LOADING_SLOW_AFTER = 3;
  const LOADING_MAX_MS = 60000;
  // Pressing Refresh waits for the Inspector to be free, this long at most.
  const REFRESH_RETRY_MS = 500;
  const REFRESH_RETRIES = 40;
  const LOADING_CLASS = /android\.widget\.ProgressBar|ProgressIndicator|ProgressDialog|XCUIElementTypeActivityIndicator/;
  // Texts in a text, label, name, value, or content-desc attribute.
  const LOADING_TEXT = /(?:text|label|name|value|content-desc)="(?:[^"]*\b(?:loading|please wait|signing in|logging in|connecting)|[^"]*(?:正在|加载|载入|載入|請稍候|请稍候|稍等|处理中|處理中|登录中|登入中))/i;
  let modeApplied = false;
  let hintShown = false;

  // ---- Tap/Swipe By Coordinates by default -------------------------------

  function modeButtons() {
    const selectIcon = document.querySelector("button svg." + SELECT_ICON);
    if (!selectIcon) return null;
    const selectButton = selectIcon.closest("button");
    const group = selectButton && (selectButton.closest(".ant-space-compact") || selectButton.parentElement);
    const tapSwipeIcon = group ? group.querySelector("button svg." + TAP_SWIPE_ICON) : null;
    return tapSwipeIcon ? { group, tapSwipe: tapSwipeIcon.closest("button") } : null;
  }

  // Once per page load, when the session view appears: a member who switches
  // back to Select Elements is left alone.
  function applyMode() {
    if (modeApplied) return;
    const found = modeButtons();
    if (!found) return;
    modeApplied = true;
    const button = found.tapSwipe;
    if (!button || button.disabled || button.classList.contains("ant-btn-primary")) return;
    button.click();
  }

  // ---- refresh while the app shows it is loading --------------------------

  let inFlight = 0;
  let afterAction = false;
  let watching = false;
  let watchStartedAt = 0;
  let watchTimer = null;
  let lastSource = null;
  let unchangedPolls = 0;
  // The session's source URL, taken from the Inspector's own requests, for
  // the background polls.
  let sourceUrl = "";
  let nativeFetch = null;

  // What counts as an action: a POST to the session that changes the device,
  // not a find, a setting, a window query, or a mobile: getter.
  function isAction(method, pathname, body) {
    if (method !== "POST") return false;
    const at = pathname.indexOf("/session/");
    if (at < 0) return false;
    const afterId = pathname.slice(at + "/session/".length);
    const slash = afterId.indexOf("/");
    const rest = slash < 0 ? "" : afterId.slice(slash + 1);
    if (!rest || rest === "element" || rest === "elements" || rest === "source" || rest === "screenshot" || rest === "timeouts" || rest === "context" || rest === "orientation") return false;
    if (rest.startsWith("window") || rest.startsWith("appium/settings") || rest.startsWith("appium/device/hide_keyboard")) return false;
    if (rest === "execute/sync" || rest === "execute") {
      let script = "";
      try {
        script = String(JSON.parse(typeof body === "string" ? body : "{}").script || "");
      } catch (_error) {
        return false;
      }
      const name = script.replace(/^mobile:\s*/i, "").toLowerCase();
      return script !== name && !name.startsWith("get") && !name.startsWith("is") && !name.startsWith("list");
    }
    return true;
  }

  function isLoading(source) {
    return LOADING_CLASS.test(source) || LOADING_TEXT.test(source);
  }

  function startWatch() {
    watching = true;
    watchStartedAt = Date.now();
    unchangedPolls = 0;
    showLoadingBadge();
    schedulePoll();
  }

  function stopWatch() {
    watching = false;
    window.clearTimeout(watchTimer);
    hideLoadingBadge();
  }

  function schedulePoll(ms) {
    window.clearTimeout(watchTimer);
    watchTimer = window.setTimeout(pollNow, ms || LOADING_POLL_MS);
  }

  // The Inspector's Refresh: one visible, blocking refresh, once the
  // Inspector is free (its own calls disable the button meanwhile).
  function pressRefresh(attempt) {
    const button = document.getElementById(REFRESH_BUTTON_ID);
    if (button && !button.disabled && inFlight === 0) {
      button.click();
      return;
    }
    if ((attempt || 0) < REFRESH_RETRIES) window.setTimeout(() => pressRefresh((attempt || 0) + 1), REFRESH_RETRY_MS);
  }

  function pollNow() {
    if (!watching) return;
    if (Date.now() - watchStartedAt > LOADING_MAX_MS) {
      // Still showing signs of loading: show whatever the screen is now.
      stopWatch();
      pressRefresh();
      return;
    }
    if (inFlight > 0 || !sourceUrl || !nativeFetch) {
      schedulePoll(500);
      return;
    }
    // In the background: the Inspector keeps its screen and its controls.
    nativeFetch(sourceUrl, { method: "GET", headers: { Accept: "application/json" } })
      .then((response) => response.json())
      .then((payload) => polled(typeof payload.value === "string" ? payload.value : ""), () => schedulePoll());
  }

  // A background poll's source: still loading, keep watching; loading over,
  // refresh the Inspector once so it shows what came after.
  function polled(text) {
    if (!watching) return;
    if (!isLoading(text)) {
      stopWatch();
      pressRefresh();
      return;
    }
    unchangedPolls = text === lastSource ? unchangedPolls + 1 : 0;
    lastSource = text;
    schedulePoll(unchangedPolls >= LOADING_SLOW_AFTER ? LOADING_SLOW_MS : LOADING_POLL_MS);
  }

  // Every source the Inspector itself fetched. The first one after an action
  // says whether the app is loading.
  function sourceSeen(text) {
    const first = afterAction;
    afterAction = false;
    lastSource = text;
    if (first && !watching && isLoading(text)) startWatch();
  }

  function watchFetch() {
    nativeFetch = window.fetch;
    if (typeof nativeFetch !== "function") return;
    window.fetch = function (input, init) {
      // webdriverio passes a URL object; a Request has .url; a string is a string.
      const url = typeof input === "string" ? input : input && typeof input.url === "string" ? input.url : String(input || "");
      const method = String((init && init.method) || (input && input.method) || "GET").toUpperCase();
      let pathname = "";
      try {
        pathname = new URL(url, window.location.href).pathname;
      } catch (_error) {
        pathname = "";
      }
      const promise = nativeFetch.apply(this, arguments);
      if (!pathname.includes("/session/")) return promise;
      inFlight += 1;
      if (isAction(method, pathname, init && init.body)) {
        afterAction = true;
        stopWatch();
      }
      return promise.then(
        (response) => {
          inFlight -= 1;
          if (method === "GET" && pathname.endsWith("/source")) {
            sourceUrl = url;
            response.clone().json().then((payload) => sourceSeen(typeof payload.value === "string" ? payload.value : ""), () => {});
          }
          return response;
        },
        (error) => {
          inFlight -= 1;
          throw error;
        },
      );
    };
  }

  // ---- the notes ----------------------------------------------------------

  const BAR_STYLE = [
    "#spark-inspector-hint,#spark-inspector-loading{position:fixed;left:0;right:0;bottom:0;z-index:2147483000;display:flex;align-items:center;gap:12px;padding:8px 16px;background:#1f2933;color:#f5f7fa;font:13px/1.5 system-ui,-apple-system,'Segoe UI',sans-serif;box-shadow:0 -2px 8px rgba(0,0,0,.25)}",
    "#spark-inspector-loading{left:auto;right:16px;bottom:16px;border-radius:8px;padding:6px 12px;background:#2d3a46}",
    "#spark-inspector-hint .spark-dot{flex:0 0 auto;width:10px;height:10px;border-radius:50%;background:#ff5a5f;animation:spark-rec 1.4s ease-in-out infinite}",
    "#spark-inspector-loading .spark-spin{flex:0 0 auto;width:12px;height:12px;border:2px solid rgba(255,255,255,.35);border-top-color:#fff;border-radius:50%;animation:spark-spin .9s linear infinite}",
    "#spark-inspector-hint p{flex:1 1 auto;margin:0}",
    "#spark-inspector-hint strong{color:#fff}",
    "#spark-inspector-hint button{flex:0 0 auto;padding:4px 12px;border:1px solid #9aa5b1;border-radius:6px;background:transparent;color:#f5f7fa;font:inherit;cursor:pointer}",
    "#spark-inspector-hint button:hover{background:rgba(255,255,255,.12)}",
    "@keyframes spark-rec{0%,100%{opacity:.35}50%{opacity:1}}",
    "@keyframes spark-spin{to{transform:rotate(360deg)}}",
  ].join("");
  let styleAdded = false;

  function ensureStyle() {
    if (styleAdded) return;
    styleAdded = true;
    const style = document.createElement("style");
    style.textContent = BAR_STYLE;
    document.head.appendChild(style);
  }

  function showLoadingBadge() {
    if (document.getElementById("spark-inspector-loading")) return;
    ensureStyle();
    const badge = document.createElement("div");
    badge.id = "spark-inspector-loading";
    badge.setAttribute("role", "status");
    const spin = document.createElement("span");
    spin.className = "spark-spin";
    spin.setAttribute("aria-hidden", "true");
    const text = document.createElement("span");
    text.textContent = T.loading;
    badge.append(spin, text);
    document.body.appendChild(badge);
  }

  function hideLoadingBadge() {
    const badge = document.getElementById("spark-inspector-loading");
    if (badge) badge.remove();
  }

  function dismissed() {
    try {
      return window.localStorage.getItem(DISMISSED_KEY) === "1";
    } catch (_error) {
      return false;
    }
  }

  function remember() {
    try {
      window.localStorage.setItem(DISMISSED_KEY, "1");
    } catch (_error) {
      /* the note returns next time */
    }
  }

  function showHint() {
    if (hintShown || !document.body || !modeButtons()) return;
    hintShown = true;
    if (dismissed()) return;
    ensureStyle();
    const bar = document.createElement("div");
    bar.id = "spark-inspector-hint";
    bar.setAttribute("role", "status");
    const dot = document.createElement("span");
    dot.className = "spark-dot";
    dot.setAttribute("aria-hidden", "true");
    const p = document.createElement("p");
    const strong = document.createElement("strong");
    strong.textContent = T.recording;
    p.append(strong, " " + T.hint);
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = T.gotIt;
    button.addEventListener("click", () => {
      remember();
      bar.remove();
    });
    bar.append(dot, p, button);
    document.body.appendChild(bar);
  }

  // ---- wiring -------------------------------------------------------------

  function tick() {
    applyMode();
    showHint();
    if (modeApplied && hintShown) observer.disconnect();
  }

  watchFetch();
  const hide = document.createElement("style");
  hide.textContent = HIDE_STYLE;
  (document.head || document.documentElement).appendChild(hide);
  // A button pressed by the member (Refresh, a tab, a mode) means they took
  // over; the next action starts afresh. Taps on the screenshot are actions.
  document.addEventListener(
    "pointerdown",
    (event) => {
      if (event.target && event.target.closest && event.target.closest("button")) stopWatch();
    },
    true,
  );
  const observer = new MutationObserver(tick);
  observer.observe(document.documentElement, { childList: true, subtree: true });
  tick();
})();
