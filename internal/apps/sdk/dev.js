// Spark's helper for an app being made. Spark puts it into the app's pages,
// as their first script, only while the app is tried from its folder beside
// the conversation of the assistant that makes it. It tells Spark what the
// page logs and what goes wrong in it, carries out what the assistant asks
// (the page as text, a click, typing, a key, scrolling, waiting, the layout
// measured) and draws the marks the member puts on the page. It talks to Spark's page alone, and
// takes orders from it alone. Its messages carry sparkDev and an ask number,
// never a JSON-RPC id, so that the app's own code does not take them for
// answers to its calls.
(function () {
  'use strict';
  var host = window.parent;
  if (!host || host === window || window.__sparkDev) return;
  window.__sparkDev = true;

  var MAX_TEXT = 4000;
  var MAX_LINES = 1500;
  var MAX_PAGE = 60000;

  function post(message) {
    message.sparkDev = 1;
    try {
      host.postMessage(message, '*');
    } catch (e) {
      // what cannot be sent is left out
    }
  }

  function clip(text, n) {
    text = String(text);
    return text.length > n ? text.slice(0, n) + '…' : text;
  }

  // The app's own address, up to its folder: http://127.0.0.1:<port>/<run token>/app/<session>/.
  // What is logged names the app's files without it, as they are named in its folder.
  var own = (/^https?:\/\/[^/]+\/[^/]+\/app\/[^/]+\//.exec(location.href) || [''])[0];

  function tidy(text) {
    if (own) text = text.split(own).join('');
    // The helper's own lines of a stack: what it did for the assistant, not the app.
    text = text.split('\n').filter(function (line) { return !/^\s+at .*_spark\/dev\.js/.test(line); }).join('\n');
    return text.replace(/data:[^\s)]{60,}/g, 'data:…');
  }

  function pageName() {
    if (own && location.href.indexOf(own) === 0) return location.href.slice(own.length).split(/[?#]/)[0] || 'index.html';
    return location.protocol === 'data:' ? 'page' : clip(location.pathname.split('/').pop(), 80);
  }

  function show(value) {
    if (value instanceof Error) return value.stack ? String(value.stack) : value.name + ': ' + value.message;
    if (typeof value === 'string') return value;
    if (value === undefined) return 'undefined';
    if (typeof value === 'function') return 'function ' + (value.name || '');
    if (value instanceof Element) return '<' + value.localName + (value.id ? '#' + value.id : '') + '>';
    try {
      var json = JSON.stringify(value);
      return json === undefined ? String(value) : json;
    } catch (e) {
      return String(value);
    }
  }

  function log(level, args) {
    var parts = [];
    for (var i = 0; i < args.length; i++) parts.push(show(args[i]));
    post({ event: 'log', level: level, text: clip(tidy(parts.join(' ')), MAX_TEXT), at: Date.now() });
  }

  // --- what the page logs, and what goes wrong in it ---

  ['log', 'info', 'warn', 'error', 'debug'].forEach(function (level) {
    var original = console[level];
    console[level] = function () {
      log(level, arguments);
      return original.apply(this, arguments);
    };
  });
  window.addEventListener('error', function (e) {
    if (e instanceof ErrorEvent) {
      var where = e.filename ? ' (' + e.filename.split('/').pop() + ':' + e.lineno + ':' + e.colno + ')' : '';
      log('error', [e.error instanceof Error ? e.error : 'Uncaught ' + e.message + where]);
      return;
    }
    var t = e.target;
    if (t && t !== window && t.localName) log('error', ['could not load <' + t.localName + '> ' + (t.src || t.href || '')]);
  }, true);
  window.addEventListener('unhandledrejection', function (e) {
    log('error', ['Unhandled promise rejection:', e.reason]);
  });
  document.addEventListener('securitypolicyviolation', function (e) {
    log('error', ["blocked by Spark's rules for apps: " + e.violatedDirective + ' ' + (e.blockedURI || '') +
      ' (an app loads only its own files and talks to nothing but Spark)']);
  });

  post({ event: 'start', at: Date.now() });
  window.addEventListener('load', function () {
    post({ event: 'ready', title: document.title, at: Date.now() });
  });

  // --- elements: found by the number the page text gave them, or a CSS selector ---

  var refs = new Map(); // number -> WeakRef of an element
  var refOf = new WeakMap();
  var nextRef = 1;

  function ref(el) {
    var n = refOf.get(el);
    if (!n) {
      n = nextRef++;
      refOf.set(el, n);
      refs.set(n, new WeakRef(el));
    }
    return n;
  }

  function find(target) {
    target = String(target || '').trim();
    var m = /^\[?(\d+)\]?$/.exec(target);
    if (m) {
      var held = refs.get(Number(m[1]));
      var el = held && held.deref();
      if (!el || !el.isConnected) throw new Error('[' + m[1] + '] is not on the page any more: read it again with efp app page');
      return el;
    }
    if (!target) throw new Error('name an element: [n] from efp app page, or a CSS selector');
    var found;
    try {
      found = document.querySelector(target);
    } catch (e) {
      throw new Error(JSON.stringify(target) + ' is not a CSS selector');
    }
    if (!found) throw new Error('nothing on the page matches ' + JSON.stringify(target));
    return found;
  }

  function shown(el) {
    if (el.checkVisibility) return el.checkVisibility({ visibilityProperty: true, checkVisibilityCSS: true });
    var s = getComputedStyle(el);
    return s.display !== 'none' && s.visibility !== 'hidden';
  }

  function flat(text) {
    return String(text || '').replace(/\s+/g, ' ').trim();
  }

  var INTERACTIVE = 'a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=checkbox],[role=radio],' +
    '[role=tab],[role=menuitem],[role=option],[role=switch],[contenteditable=""],[contenteditable=true],[tabindex]:not([tabindex="-1"])';

  function interactive(el) {
    if (el.matches(INTERACTIVE)) return !(el.localName === 'input' && el.type === 'hidden');
    return typeof el.onclick === 'function';
  }

  function labelOf(el) {
    var by = el.getAttribute('aria-labelledby');
    if (by) {
      var text = by.split(/\s+/).map(function (id) {
        var t = document.getElementById(id);
        return t ? flat(t.innerText || t.textContent) : '';
      }).join(' ').trim();
      if (text) return text;
    }
    var label = el.getAttribute('aria-label');
    if (label) return flat(label);
    if (el.labels && el.labels.length) return wordsOf(el.labels[0]) || flat(el.labels[0].innerText);
    return '';
  }

  // A label's own words: not the list its select offers, nor the hint under its control.
  function wordsOf(label) {
    var out = '';
    (function walk(node) {
      for (var c = node.firstChild; c; c = c.nextSibling) {
        if (c.nodeType === 3) out += c.data;
        else if (c.nodeType === 1 && !c.matches('select,textarea,input,button,small,.hint,script,style') && shown(c)) {
          walk(c);
          out += ' ';
        }
      }
    })(label);
    return flat(out);
  }

  function nameOf(el) {
    var tag = el.localName;
    var name = labelOf(el);
    if (!name && (tag === 'input' || tag === 'textarea')) name = el.placeholder || '';
    if (!name && tag === 'input' && /^(button|submit|reset)$/.test(el.type)) name = el.value;
    if (!name && tag !== 'select' && tag !== 'textarea' && tag !== 'input') name = flat(el.innerText);
    if (!name) name = el.getAttribute('title') || el.getAttribute('alt') || '';
    return clip(flat(name), 100);
  }

  function roleOf(el) {
    var role = el.getAttribute('role');
    if (role) return role;
    var tag = el.localName;
    if (tag === 'a') return 'link';
    if (tag === 'button' || tag === 'summary') return 'button';
    if (tag === 'select') return 'select';
    if (tag === 'textarea') return 'textbox';
    if (tag === 'input') {
      var type = el.type;
      if (/^(button|submit|reset|image)$/.test(type)) return 'button';
      if (type === 'checkbox' || type === 'radio' || type === 'range' || type === 'file' || type === 'color') return type;
      return 'textbox';
    }
    if (el.isContentEditable) return 'textbox';
    return 'clickable';
  }

  function describe(el) {
    var role = roleOf(el);
    var line = role + ' ' + JSON.stringify(nameOf(el));
    var tag = el.localName;
    if (role === 'textbox') {
      var value = tag === 'input' || tag === 'textarea' ? el.value : flat(el.innerText);
      if (tag === 'input' && el.type === 'password' && value) value = '•'.repeat(Math.min(value.length, 8));
      line += ' = ' + JSON.stringify(clip(value, 200));
      if (tag === 'input' && el.type !== 'text' && el.type) line += ' (' + el.type + ')';
    } else if (role === 'checkbox' || role === 'radio' || role === 'switch') {
      var on = tag === 'input' ? el.checked : el.getAttribute('aria-checked') === 'true';
      line += on ? ' (checked)' : ' (not checked)';
    } else if (role === 'select') {
      var options = Array.prototype.slice.call(el.options || [], 0, 30).map(function (o) { return flat(o.text); });
      var picked = el.selectedOptions && el.selectedOptions[0];
      line += ' = ' + JSON.stringify(picked ? flat(picked.text) : '') + ' of ' + options.join(' | ');
    } else if (role === 'range') {
      line += ' = ' + el.value;
    } else if (role === 'link' && el.getAttribute('href')) {
      line += ' -> ' + clip(el.getAttribute('href'), 120);
    }
    if (el.disabled || el.getAttribute('aria-disabled') === 'true') line += ' (disabled)';
    if (el.getAttribute('aria-expanded')) line += el.getAttribute('aria-expanded') === 'true' ? ' (expanded)' : ' (collapsed)';
    if (el.getAttribute('aria-selected') === 'true') line += ' (selected)';
    if (document.activeElement === el) line += ' (focused)';
    return '[' + ref(el) + '] ' + line;
  }

  var SKIP = { script: 1, style: 1, noscript: 1, template: 1, meta: 1, link: 1, head: 1, title: 1, base: 1 };
  var GROUPS = { ul: 'list', ol: 'list', table: 'table', form: 'form', dialog: 'dialog', nav: 'navigation', main: 'main', header: 'header', footer: 'footer', aside: 'aside', fieldset: 'group' };

  // The page as lines of text, indented as its parts nest: what can be clicked
  // or typed into carries a number for efp app click / type.
  function snapshot() {
    var lines = [];
    var size = 0;
    var full = false;
    function add(depth, text) {
      if (full) return;
      var line = '  '.repeat(Math.min(depth, 12)) + text;
      if (lines.length >= MAX_LINES || size + line.length > MAX_PAGE) {
        full = true;
        return;
      }
      lines.push(line);
      size += line.length + 1;
    }
    function walk(node, depth) {
      for (var child = node.firstChild; child && !full; child = child.nextSibling) {
        if (child.nodeType === 3) {
          var text = flat(child.data);
          if (text) add(depth, JSON.stringify(clip(text, 300)));
          continue;
        }
        if (child.nodeType !== 1) continue;
        var el = child;
        var tag = el.localName;
        if (SKIP[tag] || el === overlay || !shown(el)) continue;
        if (interactive(el)) {
          add(depth, describe(el));
          // What is inside a button or a link is its name already.
          if (!/^(a|button|summary|select|textarea)$/.test(tag) && el.querySelector(INTERACTIVE)) walk(el, depth + 1);
          continue;
        }
        if (/^h[1-6]$/.test(tag)) {
          add(depth, 'heading' + tag.slice(1) + ' ' + JSON.stringify(clip(flat(el.innerText), 200)));
          continue;
        }
        if (tag === 'img' || tag === 'svg' || tag === 'canvas' || tag === 'video') {
          var alt = el.getAttribute('alt') || el.getAttribute('aria-label') || el.getAttribute('title') || '';
          if (alt || tag !== 'svg') add(depth, tag + (alt ? ' ' + JSON.stringify(clip(flat(alt), 100)) : ''));
          continue;
        }
        if (tag === 'tr') {
          var cells = Array.prototype.map.call(el.children, function (c) { return clip(flat(c.innerText), 60); });
          if (!el.querySelector(INTERACTIVE)) {
            add(depth, 'row: ' + cells.join(' | '));
            continue;
          }
        }
        var group = GROUPS[tag] || (el.getAttribute('role') === 'dialog' ? 'dialog' : '');
        if (group) {
          var label = labelOf(el);
          add(depth, group + (label ? ' ' + JSON.stringify(clip(label, 100)) : '') + (tag === 'dialog' && !el.open ? ' (closed)' : ''));
          walk(el, depth + 1);
          continue;
        }
        // A part with nothing to click or type into in it reads as one line.
        if (!el.querySelector(INTERACTIVE) && !el.querySelector('h1,h2,h3,h4,h5,h6,img,table,ul,ol') && !el.shadowRoot) {
          var all = flat(el.innerText);
          if (all) add(depth, JSON.stringify(clip(all, 300)));
          continue;
        }
        if (el.shadowRoot) walk(el.shadowRoot, depth);
        walk(el, depth);
      }
    }
    if (document.body) walk(document.body, 0);
    var page = document.scrollingElement || document.documentElement;
    var head = [
      'page: ' + JSON.stringify(document.title || '') + ' at ' + pageName(),
      'size: ' + innerWidth + '×' + innerHeight + (page.scrollHeight > innerHeight + 1 ? ', scrolled to ' + Math.round(page.scrollTop) + ' of ' + page.scrollHeight : ''),
    ];
    if (document.activeElement && document.activeElement !== document.body && document.activeElement !== document.documentElement) {
      head.push('focus: [' + ref(document.activeElement) + ']');
    }
    var text = head.join('\n') + '\n\n' + lines.join('\n');
    if (full) text += '\n… (the page goes on: efp app page shows the first ' + lines.length + ' lines; a CSS selector reaches the rest)';
    return text;
  }

  // --- what the assistant asks the page to do ---

  function point(el) {
    el.scrollIntoView({ block: 'center', inline: 'center' });
    var r = el.getBoundingClientRect();
    return { x: r.left + r.width / 2, y: r.top + r.height / 2, box: r };
  }

  function mouse(target, type, at) {
    var init = { bubbles: true, cancelable: true, composed: true, view: window, clientX: at.x, clientY: at.y, button: 0, buttons: type.indexOf('down') >= 0 ? 1 : 0 };
    if (type.indexOf('pointer') === 0) {
      init.pointerId = 1;
      init.pointerType = 'mouse';
      init.isPrimary = true;
      return target.dispatchEvent(new PointerEvent(type, init));
    }
    return target.dispatchEvent(new MouseEvent(type, init));
  }

  function click(args) {
    var el = find(args.target);
    if (!shown(el)) throw new Error('that element is not shown on the page');
    if (el.disabled) throw new Error('that element is disabled');
    var at = point(el);
    var top = document.elementFromPoint(at.x, at.y);
    if (top && top !== el && !el.contains(top) && !args.force) {
      throw new Error('it is covered by ' + (interactive(top) ? describe(top) : '<' + top.localName + '> ' + JSON.stringify(clip(flat(top.innerText), 80))) +
        '; close what covers it, or click with --force');
    }
    var target = top && el.contains(top) ? top : el;
    mouse(target, 'pointerdown', at);
    mouse(target, 'mousedown', at);
    if (el.focus) el.focus({ preventScroll: true });
    mouse(target, 'pointerup', at);
    mouse(target, 'mouseup', at);
    mouse(target, 'click', at);
    return { did: 'clicked ' + describe(el) };
  }

  function setValue(el, text) {
    var proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
    var setter = Object.getOwnPropertyDescriptor(proto, 'value').set;
    setter.call(el, text);
  }

  function key(target, name) {
    var init = { key: name, code: name.length === 1 ? 'Key' + name.toUpperCase() : name, bubbles: true, cancelable: true, composed: true };
    var go = target.dispatchEvent(new KeyboardEvent('keydown', init));
    if (go && name.length === 1) target.dispatchEvent(new KeyboardEvent('keypress', init));
    target.dispatchEvent(new KeyboardEvent('keyup', init));
    return go;
  }

  function submitFrom(el) {
    var form = el.form || (el.closest && el.closest('form'));
    if (form && form.requestSubmit) form.requestSubmit();
  }

  function type(args) {
    var el = find(args.target);
    var text = String(args.text == null ? '' : args.text);
    var tag = el.localName;
    if (el.disabled || el.readOnly) throw new Error('that field does not take text: it is disabled or read-only');
    point(el);
    if (el.focus) el.focus({ preventScroll: true });
    if (tag === 'select') {
      var option = Array.prototype.find.call(el.options, function (o) { return o.value === text || flat(o.text) === text; });
      if (!option) throw new Error('the list has no ' + JSON.stringify(text) + '; it has ' + Array.prototype.map.call(el.options, function (o) { return JSON.stringify(flat(o.text)); }).join(', '));
      setValue(el, option.value);
    } else if (tag === 'input' || tag === 'textarea') {
      setValue(el, text);
    } else if (el.isContentEditable) {
      el.textContent = text;
    } else {
      throw new Error('that element does not take text: ' + describe(el));
    }
    el.dispatchEvent(new InputEvent('input', { bubbles: true, composed: true, inputType: 'insertText', data: text }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    if (args.enter && key(el, 'Enter') && tag === 'input') submitFrom(el);
    return { did: 'typed into ' + describe(el) };
  }

  var focusable = 'a[href],button:not([disabled]),input:not([disabled]):not([type=hidden]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"]),[contenteditable=""],[contenteditable=true]';

  function press(args) {
    var name = String(args.key || '');
    if (!name) throw new Error('name a key: Enter, Escape, Tab, ArrowDown, a letter…');
    var target = document.activeElement || document.body;
    var go = key(target, name);
    if (go && name === 'Enter' && target.localName === 'input') submitFrom(target);
    if (go && name === 'Tab') {
      var all = Array.prototype.filter.call(document.querySelectorAll(focusable), shown);
      var next = all[(all.indexOf(target) + 1) % Math.max(all.length, 1)];
      if (next) next.focus();
    }
    return { did: 'pressed ' + name + (target !== document.body ? ' in ' + describe(target) : '') };
  }

  function scroll(args) {
    var page = document.scrollingElement || document.documentElement;
    var to = String(args.target || 'down');
    if (to === 'down' || to === 'up') page.scrollBy(0, (to === 'down' ? 1 : -1) * Math.round(innerHeight * 0.8));
    else if (to === 'top') page.scrollTo(0, 0);
    else if (to === 'bottom') page.scrollTo(0, page.scrollHeight);
    else find(to).scrollIntoView({ block: 'center' });
    return { did: 'scrolled to ' + Math.round(page.scrollTop) + ' of ' + page.scrollHeight };
  }

  function wait(args) {
    var timeout = Math.min(Math.max(Number(args.timeout) || 10, 0.1), 60) * 1000;
    var started = Date.now();
    var met = function () {
      var there;
      if (args.selector) {
        var el;
        try {
          el = document.querySelector(args.selector);
        } catch (e) {
          throw new Error(JSON.stringify(args.selector) + ' is not a CSS selector');
        }
        there = !!el && shown(el);
      } else {
        there = !!document.body && document.body.innerText.indexOf(String(args.text)) >= 0;
      }
      return args.gone ? !there : there;
    };
    return new Promise(function (resolve, reject) {
      (function look() {
        try {
          if (met()) return resolve({ did: 'waited ' + (Date.now() - started) + ' ms' });
        } catch (e) {
          return reject(e);
        }
        if (Date.now() - started > timeout) {
          var what = args.selector ? JSON.stringify(args.selector) : JSON.stringify(String(args.text));
          return reject(new Error(what + (args.gone ? ' is still there' : ' did not show') + ' after ' + timeout / 1000 + ' s'));
        }
        setTimeout(look, 100);
      })();
    });
  }

  // --- the layout, measured ---
  //
  // What a person sees at a glance and the page's text does not tell: controls
  // of one row that differ in height or stand at different heights, words
  // above a control that do not start where it does, what sticks out of its
  // box or the page, words that do not fit, controls that overlap or touch,
  // what stands at the very edge. Each is measured, never guessed from the
  // style sheet, and named the way efp app page names it, so the assistant
  // that made the page can put it right without looking at a picture.

  var TYPED = 'input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=file]):not([type=color]):not([type=hidden])' +
    ':not([type=image]):not([type=button]):not([type=submit]):not([type=reset]),select';
  var PRESSED = 'button,.button,[role=button],input[type=button],input[type=submit],input[type=reset]';
  var WORDS = 'button,.button,label,th,legend,summary,.pill,.chip'; // what holds the page's own words, not its data
  var SOLID = 'table,img,video,canvas,pre,textarea';
  var MAX_CONTROLS = 600;
  var MAX_TEXTS = 4000;
  var MAX_OF_A_KIND = 5;

  function px(n) { return Math.round(n * 10) / 10 + 'px'; }

  function nameIt(el) {
    if (interactive(el)) {
      // As efp app page numbers it, without the list of what a select offers.
      var called = nameOf(el);
      if (!called && el.localName === 'select') called = el.selectedOptions && el.selectedOptions[0] ? flat(el.selectedOptions[0].text) : '';
      if (!called && (el.localName === 'input' || el.localName === 'textarea') && el.type !== 'password') called = clip(el.value, 40);
      return '[' + ref(el) + '] ' + roleOf(el) + (called ? ' ' + JSON.stringify(clip(called, 50)) : '');
    }
    // A label by its own words, not by what its select offers or its hint says.
    var text = clip((el.localName === 'label' && wordsOf(el)) || flat(el.innerText || el.getAttribute('alt') || ''), 50);
    return '<' + el.localName + (el.classList.length ? '.' + el.classList[0] : '') + '>' + (text ? ' ' + JSON.stringify(text) : '');
  }

  // What is over the page now is what is looked at: a dialog covers the rest.
  function checkRoot() {
    var over = document.querySelectorAll('dialog[open],.modal,[aria-modal=true]');
    for (var i = over.length - 1; i >= 0; i--) if (shown(over[i])) return over[i];
    return document.body;
  }

  function check() {
    var root = checkRoot();
    if (!root) return { text: 'The page has no body yet.', count: 0 };
    var findings = []; // one a kind: {kind, title, fix, seen: [what was measured, at one place]}
    var counts = {};
    var styles = new Map();
    var styleOf = function (el) {
      var s = styles.get(el);
      if (!s) styles.set(el, s = getComputedStyle(el));
      return s;
    };
    // kind: what went wrong; measured: the elements and their numbers; where: the part of the page; fix: what puts it right.
    var found = function (kind, title, measured, where, fix) {
      counts[kind] = (counts[kind] || 0) + 1;
      var of = findings.find(function (f) { return f.kind === kind; });
      if (!of) findings.push(of = { kind: kind, title: title, fix: fix, seen: [] });
      if (of.seen.length >= MAX_OF_A_KIND) return;
      of.seen.push(measured.join(', ') + (where && where !== document.body && where !== root ? '  (in ' + selectorOf(where) + ')' : ''));
    };
    var visible = function (el) {
      if (el === overlay || (overlay && overlay.contains(el)) || !shown(el)) return null;
      var r = el.getBoundingClientRect();
      return r.width > 0 && r.height > 0 ? r : null;
    };
    // The part of the page an element is laid out in: what is put over the page is apart from what is under it.
    var layerOf = function (el) {
      for (var e = el.parentElement; e && e !== root; e = e.parentElement) {
        var pos = styleOf(e).position;
        if (pos === 'fixed' || pos === 'absolute') return e;
      }
      return root;
    };

    // What a part of the page that does not scroll cuts off altogether (a panel folded to no height) is not seen:
    // it is not measured against what is. What scrolls is reached by scrolling, and counts.
    var cutAway = function (el, r) {
      for (var e = el.parentElement; e && e !== document.body && e !== document.documentElement; e = e.parentElement) {
        var s = styleOf(e);
        if (s.overflowX === 'visible' && s.overflowY === 'visible') continue;
        if (/auto|scroll/.test(s.overflowX + s.overflowY)) return false;
        var b = e.getBoundingClientRect();
        if (r.right <= b.left || r.left >= b.right || r.bottom <= b.top || r.top >= b.bottom) return true;
      }
      return false;
    };

    // ---- the controls ----
    var controls = [];
    Array.prototype.some.call(root.querySelectorAll(PRESSED + ',' + TYPED + ',textarea,input[type=checkbox],input[type=radio],.seg'), function (el) {
      // Choices joined side by side are one control; what is inside a button is the button's.
      if (el.parentElement && el.parentElement.closest('.seg,' + PRESSED)) return false;
      var r = visible(el);
      if (!r || cutAway(el, r)) return false;
      var kind = el.matches('.seg') ? 'seg' : el.matches('textarea') ? 'area' : el.matches('input[type=checkbox],input[type=radio]') ? 'tick' : el.matches(TYPED) ? 'typed' : 'pressed';
      controls.push({ el: el, r: r, kind: kind });
      return controls.length >= MAX_CONTROLS;
    });
    // A button with no border and no ground of its own (an icon in a bar) may stand close to the next.
    var bare = function (el) {
      var s = styleOf(el);
      var clear = function (colour) { return colour === 'transparent' || /, 0\)$/.test(colour); };
      return clear(s.backgroundColor) && (parseFloat(s.borderTopWidth) === 0 || s.borderTopStyle === 'none' || clear(s.borderTopColor));
    };
    var inLine = controls.filter(function (c) { return c.kind === 'typed' || c.kind === 'pressed' || c.kind === 'seg'; });

    // Controls of one row: those of the smallest part of the page that holds more than one, whose heights overlap.
    var holders = new Map();
    inLine.forEach(function (c) {
      var p = c.el.parentElement;
      while (p && p !== root && !inLine.some(function (o) { return o !== c && p.contains(o.el); })) p = p.parentElement;
      if (!p) return;
      if (!holders.has(p)) holders.set(p, []);
      holders.get(p).push(c);
    });
    var rows = [];
    holders.forEach(function (list, holder) {
      list.sort(function (a, b) { return a.r.top - b.r.top; });
      var lines = [];
      list.forEach(function (c) {
        var line = lines.find(function (l) {
          return l.some(function (o) {
            var shared = Math.min(o.r.bottom, c.r.bottom) - Math.max(o.r.top, c.r.top);
            return shared > 0.25 * Math.min(o.r.height, c.r.height);
          });
        });
        if (line) line.push(c);
        else lines.push([c]);
      });
      lines.forEach(function (line) {
        if (line.length > 1) rows.push({ holder: holder, line: line.sort(function (a, b) { return a.r.left - b.r.left; }) });
      });
    });
    rows.forEach(function (row) {
      var line = row.line;
      var heights = line.map(function (c) { return c.r.height; });
      var low = Math.min.apply(null, heights), high = Math.max.apply(null, heights);
      var spread = function (of) {
        var values = line.map(of);
        return Math.max.apply(null, values) - Math.min.apply(null, values);
      };
      var tops = spread(function (c) { return c.r.top; });
      var bottoms = spread(function (c) { return c.r.bottom; });
      var middles = spread(function (c) { return c.r.top + c.r.height / 2; });
      // The kit's own two sizes may stand together: a small button beside a field.
      var kits = heights.every(function (h) { return Math.abs(h - 32) < 0.6 || Math.abs(h - 28) < 0.6; });
      if (high - low > 1 && !kits) {
        found('height', 'Controls of one row differ in height', line.map(function (c) { return nameIt(c.el) + ' ' + px(c.r.height); }), row.holder,
          'The kit\'s controls are 32px high as they come. Take away the rule of the page that sets a height, a padding, a line height, a border or a font on one of them.');
      } else if (tops > 1 && bottoms > 1 && middles > 1) {
        var first = Math.min.apply(null, line.map(function (c) { return c.r.top; }));
        found('line', 'Controls of one row stand at different heights', line.map(function (c) {
          var lower = c.r.top - first;
          return nameIt(c.el) + (lower > 1 ? ' ' + px(lower) + ' lower' : '');
        }), row.holder,
          'Side by side with their labels above, they are .field in a .form: its controls start on one line whatever label wraps. ' +
          'In a .row, give each its .field, and keep a hint out of it.');
      }
      // Side by side with next to nothing between them.
      for (var i = 1; i < line.length; i++) {
        var gap = line[i].r.left - line[i - 1].r.right;
        var together = line[i].el.parentElement === line[i - 1].el.parentElement && !line[i].el.parentElement.matches('.tabs,[role=tablist]');
        if (together && gap > -0.5 && gap < 5.5 && !(bare(line[i].el) && bare(line[i - 1].el))) {
          found('gap', 'Controls of one row stand against each other, or nearly', [nameIt(line[i - 1].el), nameIt(line[i].el) + (gap < 0.5 ? ' touch' : ' are ' + px(gap) + ' apart')], row.holder,
            'Things in a line go in a .row, which keeps them 8px apart; choices that belong together are a .seg.');
          break;
        }
      }
    });

    // Controls over each other.
    for (var a = 0; a < controls.length && (counts.overlap || 0) <= MAX_OF_A_KIND; a++) {
      for (var b = a + 1; b < controls.length; b++) {
        var one = controls[a], two = controls[b];
        var w = Math.min(one.r.right, two.r.right) - Math.max(one.r.left, two.r.left);
        var h = Math.min(one.r.bottom, two.r.bottom) - Math.max(one.r.top, two.r.top);
        if (w <= 2 || h <= 2 || one.el.contains(two.el) || two.el.contains(one.el) || layerOf(one.el) !== layerOf(two.el)) continue;
        found('overlap', 'Controls lie over each other', [nameIt(two.el) + ' covers ' + px(w) + ' by ' + px(h) + ' of ' + nameIt(one.el)], null,
          'Take away the fixed width, the negative margin or the position that puts one on the other; a .row wraps what does not fit.');
      }
    }

    // ---- the words ----
    var texts = [];
    var small = [];
    var walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    var range = document.createRange();
    for (var node = walker.nextNode(); node && texts.length < MAX_TEXTS; node = walker.nextNode()) {
      var words = flat(node.data);
      var parent = node.parentElement;
      if (!words || !parent || SKIP[parent.localName] || parent.closest('select,textarea,option,spark-dev-marks') || !shown(parent)) continue;
      range.selectNodeContents(node);
      var boxes = Array.prototype.filter.call(range.getClientRects(), function (r) { return r.width > 0 && r.height > 0; });
      if (!boxes.length) continue;
      var size = parseFloat(styleOf(parent).fontSize);
      if (size < 11 && small.indexOf(parent) < 0) small.push(parent);
      texts.push({
        el: parent, words: words, inControl: !!parent.closest(PRESSED),
        left: boxes[0].left, top: boxes[0].top, lineBottom: boxes[0].bottom, bottom: boxes[boxes.length - 1].bottom,
      });
    }
    if (small.length) {
      found('small', 'Words smaller than 11px are hard to read', small.slice(0, 4).map(function (el) { return nameIt(el) + ' ' + px(parseFloat(styleOf(el).fontSize)); }), null,
        'The kit\'s smallest words are 11px (a .pill) and 12px (a hint, small).');
    }

    // The words right above a control start where the control starts.
    var boxed = function (el, until) {
      for (var e = el; e && e !== until && !e.contains(until); e = e.parentElement) {
        var s = styleOf(e);
        if (parseFloat(s.borderLeftWidth) > 0 && s.borderLeftStyle !== 'none') return true;
        if (s.backgroundColor !== 'rgba(0, 0, 0, 0)' && s.backgroundColor !== 'transparent') return true;
      }
      return false;
    };
    // Words that follow a control on their line, as a tick box's do, are not a label over what is below.
    var follows = function (t) {
      var scope = t.el.closest('label') || t.el.parentElement || t.el;
      return Array.prototype.some.call(scope.querySelectorAll('input,select,button,textarea'), function (el) {
        var r = el.getBoundingClientRect();
        return r.width > 0 && r.right <= t.left + 2 && Math.min(r.bottom, t.lineBottom) - Math.max(r.top, t.top) > 0.5 * (t.lineBottom - t.top);
      });
    };
    controls.forEach(function (c) {
      if (c.kind !== 'typed' && c.kind !== 'area') return;
      var best = null;
      texts.forEach(function (t) {
        var gap = c.r.top - t.bottom;
        if (t.inControl || gap < -1 || gap > 24 || Math.abs(t.left - c.r.left) > 24) return;
        if (!best || gap < best.gap - 0.5 || (gap < best.gap + 0.5 && Math.abs(t.left - c.r.left) < Math.abs(best.t.left - c.r.left))) best = { t: t, gap: gap };
      });
      if (!best) return;
      var off = best.t.left - c.r.left;
      var align = styleOf(best.t.el).textAlign;
      if (Math.abs(off) <= 1.5 || best.t.words.length > 80 || /center|right|end/.test(align) || follows(best.t) || boxed(best.t.el, c.el)) return;
      found('label', 'The words above a control do not start where it does',
        [JSON.stringify(clip(best.t.words, 60)) + ' starts ' + px(Math.abs(off)) + ' to the ' + (off > 0 ? 'right' : 'left') + ' of ' + nameIt(c.el)], null,
        'A control and its label are a .field (<label class="field">Name <input></label>). Rows of the same fields are a <table>, ' +
        'whose headings stand over its columns by themselves: no widths in pixels, no size= on a field.');
    });

    // A field of a form has a line for its control and one for its hint: a second of either lands beside the first.
    Array.prototype.forEach.call(root.querySelectorAll('.form > .field, .form > label'), function (el) {
      if (!visible(el) || el.matches('.check')) return;
      var held = function (which) {
        return Array.prototype.filter.call(el.children, function (c) { return c.matches(which) && shown(c); }).length;
      };
      var typed = held(TYPED + ',textarea,.seg,.row'), hints = held('small,.hint');
      if (typed < 2 && hints < 2) return;
      found('field', 'A field of a form holds more than one control or more than one hint', [nameIt(el) + ' has ' + (typed > 1 ? typed + ' controls' : hints + ' hints')], null,
        'A field is a label, one control and one hint. Controls that belong together go in a <div class="row"> inside the field; ' +
        'what else there is to say goes into the same <small>.');
    });

    // A field too narrow to show what is in it.
    controls.forEach(function (c) {
      if (c.kind !== 'typed' || c.r.width >= 48 || c.el.type === 'number') return;
      found('narrow', 'A field is too narrow to show what is in it', [nameIt(c.el) + ' is ' + px(c.r.width) + ' wide'], null,
        'At this width the page has no room for it beside the others. Fields in a .form go under each other by themselves; ' +
        'a table too wide for a narrow page scrolls in <div class="scroll">, with a min-width on the table.');
    });

    // A tick box and the words beside it stand on one line.
    controls.forEach(function (c) {
      if (c.kind !== 'tick') return;
      var scope = c.el.closest('label') || c.el.parentElement;
      var beside = null;
      texts.forEach(function (t) {
        var gap = t.left - c.r.right;
        if (!scope.contains(t.el) || gap < -1 || gap > 24 || t.lineBottom <= c.r.top || t.top >= c.r.bottom) return;
        if (!beside || gap < beside.left - c.r.right) beside = t;
      });
      if (!beside) return;
      var off = (c.r.top + c.r.height / 2) - (beside.top + beside.lineBottom) / 2;
      if (Math.abs(off) <= 2.5) return;
      found('tick', 'A tick box is not on a line with its words', [nameIt(c.el) + ' stands ' + px(Math.abs(off)) + (off < 0 ? ' higher' : ' lower') + ' than its words'], null,
        'A tick box and its words are <label class="check"><input type="checkbox"> Words</label>, with no margin or position of the page on either.');
    });

    // Words of the page that do not fit where they are put.
    Array.prototype.forEach.call(root.querySelectorAll(WORDS), function (el) {
      // A label that holds its control is as wide as the control makes it: the control is measured below.
      if (!el.clientWidth || !visible(el) || !flat(el.innerText) || (el.localName === 'label' && el.querySelector('input,select,textarea'))) return;
      if (styleOf(el).textOverflow === 'ellipsis') return; // cut on purpose, as .clip does
      var wide = el.scrollWidth - el.clientWidth, tall = el.scrollHeight - el.clientHeight;
      var fixedHeight = el.matches(PRESSED + ',.pill,.chip');
      if (wide <= 1 && !(fixedHeight && tall > 2)) return;
      found('fit', 'Words do not fit where they are put', [nameIt(el) + (wide > 1 ? ' needs ' + px(wide) + ' more width' : ' needs ' + px(tall) + ' more height')], null,
        'Take away the width or the height set on it, or say it in fewer words; a button is as wide as its words.');
    });

    // ---- what sticks out ----
    var page = document.scrollingElement || document.documentElement;
    var wideBy = page.scrollWidth - page.clientWidth;
    var stuck = [];
    if (root === document.body && wideBy > 1) {
      var edge = page.clientWidth - page.scrollLeft;
      var out = [];
      var everything = document.body.getElementsByTagName('*');
      for (var i = 0; i < everything.length && i < 6000; i++) {
        var el = everything[i];
        if (SKIP[el.localName] || el === overlay) continue;
        var r = el.getBoundingClientRect();
        if (r.width > 0 && r.right > edge + 1 && shown(el)) out.push({ el: el, by: r.right - edge });
      }
      // The innermost ones: what holds them only follows.
      var inner = out.filter(function (o) { return !out.some(function (p) { return p !== o && o.el.contains(p.el); }); });
      inner.sort(function (x, y) { return y.by - x.by; });
      stuck = inner.slice(0, 3).map(function (o) { return o.el; });
      found('wide', 'The page is wider than its window' + (styleOf(page).overflowX === 'hidden' || styleOf(document.body).overflowX === 'hidden' ? ', and that part is cut off' : ' and scrolls sideways'),
        ['by ' + px(wideBy)].concat(inner.slice(0, 3).map(function (o) { return nameIt(o.el) + ' reaches ' + px(o.by) + ' past the right edge'; })), null,
        'Nothing has a width in pixels wider than a narrow panel: let it wrap (.row does), let it shrink (.grow, min-width: 0), ' +
        'or let it scroll in its own box (overflow: auto on what holds a wide table or pre).');
    }
    var tallBy = page.scrollHeight - page.clientHeight;
    if (root === document.body && tallBy > 1 && (styleOf(document.body).overflowY === 'hidden' || styleOf(page).overflowY === 'hidden')) {
      found('tall', 'The page is taller than its window, and that part cannot be reached', ['by ' + px(tallBy)], null,
        'The part of the page that grows is what scrolls: overflow-y: auto on it and min-height: 0 on what holds it, as the .content of the .app shape has; ' +
        'or take overflow: hidden off the body.');
    }
    Array.prototype.forEach.call(root.querySelectorAll(PRESSED + ',' + TYPED + ',' + SOLID), function (el) {
      if (stuck.indexOf(el) >= 0) return;
      var r = visible(el);
      if (!r) return;
      for (var box = el.parentElement; box && box !== document.documentElement; box = box.parentElement) {
        var s = styleOf(box);
        if (s.display === 'inline' || s.display === 'contents') continue;
        var b = box.getBoundingClientRect();
        var right = b.right - parseFloat(s.borderRightWidth), left = b.left + parseFloat(s.borderLeftWidth);
        var by = Math.max(r.right - right, left - r.left);
        if (/auto|scroll/.test(s.overflowX)) return; // it scrolls in there
        var cuts = s.overflowX !== 'visible';
        var isBox = cuts || parseFloat(s.borderLeftWidth) > 0 || parseFloat(s.borderRightWidth) > 0 || (s.backgroundColor !== 'rgba(0, 0, 0, 0)' && s.backgroundColor !== 'transparent');
        if (!isBox) continue;
        if (by > 1) {
          found('out', 'Part of the page sticks out of its box', [nameIt(el) + ' reaches ' + px(by) + ' past the edge of ' + nameIt(box) + (cuts ? ', which cuts it off' : '')], null,
            'Take away the width set on it (a control in a .field or a table cell fills what it is given), or let its box scroll (overflow: auto).');
        }
        return;
      }
    });

    // ---- what stands at the very edge ----
    if (root === document.body && page.scrollLeft === 0) {
      var atEdge = texts.filter(function (t) { return !t.inControl && t.left < 4 && t.left >= 0; }).map(function (t) { return t.el; })
        .concat(controls.filter(function (c) { return c.r.left < 4 && c.r.left >= 0; }).map(function (c) { return c.el; }));
      if (atEdge.length) {
        found('edge', 'The page starts at the very edge of its window', atEdge.slice(0, 3).map(nameIt), null,
          'Wrap the page in <main class="page">, which keeps it 24px from the edges, or build it in the .app shape, whose parts have their own.');
      }
    }
    var bordered = new Map();
    texts.some(function (t) {
      if (t.inControl) return false;
      for (var e = t.el; e && e !== root; e = e.parentElement) {
        var s = styleOf(e);
        if (!(parseFloat(s.borderLeftWidth) > 0) || s.borderLeftStyle === 'none') continue;
        if (s.display === 'inline') break; // a word of code in a line of text
        var inside = t.left - (e.getBoundingClientRect().left + parseFloat(s.borderLeftWidth));
        if (inside >= 0 && inside < 3 && !/center|right|end/.test(styleOf(t.el).textAlign) && !bordered.has(e)) bordered.set(e, t);
        break;
      }
      return bordered.size >= MAX_OF_A_KIND;
    });
    bordered.forEach(function (t, box) {
      found('tight', 'Words stand against the border of their box', [JSON.stringify(clip(t.words, 50)) + ' in ' + nameIt(box)], null,
        'A box has padding: a .card has 16px, a table cell 8px.');
    });

    // ---- said in words ----
    var at = innerWidth + '×' + innerHeight;
    var total = Object.keys(counts).reduce(function (n, k) { return n + counts[k]; }, 0);
    var looked = controls.length + ' control' + (controls.length === 1 ? '' : 's') + ', ' + rows.length + ' row' + (rows.length === 1 ? '' : 's') + ' of them and the words above them';
    var kit = document.querySelector('link[rel~=stylesheet][href*="_spark/spark-app.css"]')
      ? '' : '\nThe page does not load ./_spark/spark-app.css: the kit\'s parts named below are not there until it does.';
    var covers = root === document.body ? '' : '\nA dialog is open: only what is in it was looked at.';
    if (!total) {
      return {
        count: 0,
        text: 'Layout at ' + at + ': nothing is out of line (' + looked + ' were measured).' + kit + covers +
          '\nThis measures what is out of line, sticks out, is cut off or overlaps at the size the app has now; it does not judge the look as a whole: efp app shot shows that.',
      };
    }
    var out = ['Layout at ' + at + ': ' + total + ' thing' + (total === 1 ? ' is' : 's are') + ' out of line (' + looked + ' were measured).' + kit + covers, ''];
    findings.forEach(function (f, n) {
      out.push((n + 1) + '. ' + f.title);
      f.seen.forEach(function (line) { out.push('   - ' + line); });
      if (counts[f.kind] > f.seen.length) out.push('   - … and ' + (counts[f.kind] - f.seen.length) + ' more like ' + (f.seen.length === 1 ? 'it' : 'these'));
      out.push('   ' + f.fix);
      out.push('');
    });
    out.push('Put these right and run efp app check again; it measures the page at the size it has now. For the look as a whole, efp app shot.');
    return { count: total, text: out.join('\n') };
  }

  // --- the member's marks ---

  var overlay = null; // an element of Spark's own on the page, out of the app's styles' reach
  var layer = null;
  var hover = null;
  var drag = null;
  var marking = false;
  var marks = []; // { n, el (WeakRef) | null, box (page coordinates) | null }
  var nextMark = 1;

  function ensureOverlay() {
    if (overlay) return;
    overlay = document.createElement('spark-dev-marks');
    overlay.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483647;display:block';
    var shadow = overlay.attachShadow({ mode: 'closed' });
    shadow.innerHTML = '<style>' +
      '.box{position:fixed;border:2px solid #f76b15;border-radius:3px;background:rgba(247,107,21,.08);box-sizing:border-box}' +
      '.hover{border-style:dashed;background:rgba(247,107,21,.05)}' +
      '.n{position:absolute;top:-11px;left:-11px;min-width:20px;height:20px;padding:0 5px;box-sizing:border-box;border-radius:10px;' +
      'background:#f76b15;color:#fff;font:600 12px/20px system-ui,sans-serif;text-align:center;box-shadow:0 1px 3px rgba(0,0,0,.35)}' +
      '</style><div class="layer"></div>';
    layer = shadow.querySelector('.layer');
    document.documentElement.appendChild(overlay);
  }

  function boxOf(mark) {
    if (mark.el) {
      var el = mark.el.deref();
      if (!el || !el.isConnected) return null;
      return el.getBoundingClientRect();
    }
    return { left: mark.box.x - scrollX, top: mark.box.y - scrollY, width: mark.box.w, height: mark.box.h };
  }

  function draw() {
    if (!marks.length && !marking) {
      if (overlay) overlay.remove();
      overlay = layer = null;
      return;
    }
    ensureOverlay();
    if (!overlay.isConnected) document.documentElement.appendChild(overlay);
    var html = '';
    var place = function (r, cls, n) {
      return '<div class="box' + cls + '" style="left:' + r.left + 'px;top:' + r.top + 'px;width:' + r.width + 'px;height:' + r.height + 'px">' +
        (n ? '<span class="n">' + n + '</span>' : '') + '</div>';
    };
    marks.forEach(function (m) {
      var r = boxOf(m);
      if (r) html += place(r, '', m.n);
    });
    if (marking && drag && drag.moved) {
      html += place({ left: Math.min(drag.x, drag.x2), top: Math.min(drag.y, drag.y2), width: Math.abs(drag.x2 - drag.x), height: Math.abs(drag.y2 - drag.y) }, ' hover', 0);
    } else if (marking && hover && hover.isConnected) {
      html += place(hover.getBoundingClientRect(), ' hover', 0);
    }
    layer.innerHTML = html;
  }

  function selectorOf(el) {
    var unique = function (sel) {
      try {
        return document.querySelectorAll(sel).length === 1;
      } catch (e) {
        return false;
      }
    };
    if (el.id && unique('#' + CSS.escape(el.id))) return '#' + CSS.escape(el.id);
    var parts = [];
    for (var e = el; e && e.nodeType === 1 && e !== document.documentElement; e = e.parentElement) {
      if (e !== el && e.id && unique('#' + CSS.escape(e.id))) {
        parts.unshift('#' + CSS.escape(e.id));
        break;
      }
      var part = e.localName;
      var classes = Array.prototype.filter.call(e.classList, function (c) { return /^[A-Za-z_-][\w-]*$/.test(c); }).slice(0, 2);
      if (classes.length) part += '.' + classes.join('.');
      var parent = e.parentElement;
      if (parent) {
        var same = Array.prototype.filter.call(parent.children, function (c) { return c.localName === e.localName; });
        if (same.length > 1) part += ':nth-of-type(' + (same.indexOf(e) + 1) + ')';
      }
      parts.unshift(part);
      if (unique(parts.join(' > '))) break;
    }
    return parts.join(' > ');
  }

  function under(x, y) {
    var el = document.elementFromPoint(x, y);
    return el && el !== overlay ? el : null;
  }

  // What a box drawn over the page covers: the shown elements of the page
  // that lie in it, the part of the page that holds them all, and their text.
  function covered(box) {
    var inside = [];
    var all = document.body ? document.body.getElementsByTagName('*') : [];
    for (var i = 0; i < all.length && i < 5000 && inside.length < 60; i++) {
      var el = all[i];
      if (el === overlay || SKIP[el.localName]) continue;
      var r = el.getBoundingClientRect();
      if (!r.width || !r.height || r.right < box.left || r.left > box.left + box.width || r.bottom < box.top || r.top > box.top + box.height) continue;
      // Elements with text of their own, or that can be used: not the parts that merely hold them.
      var hasText = Array.prototype.some.call(el.childNodes, function (c) { return c.nodeType === 3 && flat(c.data); });
      if ((hasText || interactive(el) || el.localName === 'img') && shown(el)) inside.push(el);
    }
    if (!inside.length) return null;
    var common = inside[0];
    inside.forEach(function (el) {
      while (common && !common.contains(el)) common = common.parentElement;
    });
    var text = inside.map(function (el) { return interactive(el) ? describe(el).replace(/^\[\d+\] /, '') : flat(el.innerText || el.getAttribute('alt') || ''); })
      .filter(function (t, i, list) { return t && list.indexOf(t) === i; }).join(' · ');
    return { el: common || document.body, text: text };
  }

  function addMark(el, box) {
    var n = nextMark++;
    var r = box || el.getBoundingClientRect();
    marks.push({ n: n, el: box ? null : new WeakRef(el), box: box ? { x: box.left + scrollX, y: box.top + scrollY, w: box.width, h: box.height } : null });
    var area = box && covered(box);
    if (area) el = area.el;
    var text = area ? area.text : flat(el.innerText || el.value || el.getAttribute('aria-label') || el.getAttribute('alt') || '');
    post({
      event: 'mark',
      mark: {
        n: n, area: !!box, selector: selectorOf(el), tag: el.localName, text: clip(text, 300),
        describe: interactive(el) ? describe(el).replace(/^\[\d+\] /, '') : '',
        x: Math.round(r.left), y: Math.round(r.top), w: Math.round(r.width), h: Math.round(r.height),
      },
    });
    draw();
  }

  function swallow(e) {
    if (!marking) return;
    e.preventDefault();
    e.stopImmediatePropagation();
  }

  ['click', 'dblclick', 'mousedown', 'mouseup', 'auxclick', 'contextmenu', 'submit', 'dragstart', 'touchstart'].forEach(function (type) {
    window.addEventListener(type, swallow, true);
  });
  window.addEventListener('pointermove', function (e) {
    if (!marking) return;
    if (drag) {
      drag.x2 = e.clientX;
      drag.y2 = e.clientY;
      if (Math.abs(drag.x2 - drag.x) + Math.abs(drag.y2 - drag.y) > 6) drag.moved = true;
    } else {
      hover = under(e.clientX, e.clientY);
    }
    draw();
    swallow(e);
  }, true);
  window.addEventListener('pointerdown', function (e) {
    if (!marking || e.button !== 0) return swallow(e);
    drag = { x: e.clientX, y: e.clientY, x2: e.clientX, y2: e.clientY, moved: false };
    swallow(e);
  }, true);
  window.addEventListener('pointerup', function (e) {
    if (!marking || !drag) return swallow(e);
    var d = drag;
    drag = null;
    if (d.moved) {
      var box = { left: Math.min(d.x, d.x2), top: Math.min(d.y, d.y2), width: Math.abs(d.x2 - d.x), height: Math.abs(d.y2 - d.y) };
      var at = under(box.left + box.width / 2, box.top + box.height / 2) || document.body;
      addMark(at, box);
    } else {
      var el = under(d.x, d.y);
      if (el) addMark(el, null);
    }
    swallow(e);
  }, true);
  window.addEventListener('keydown', function (e) {
    if (!marking) return;
    if (e.key === 'Escape') post({ event: 'markEnd' });
    swallow(e);
  }, true);
  window.addEventListener('scroll', function () { if (marks.length || marking) draw(); }, true);
  window.addEventListener('resize', function () { if (marks.length || marking) draw(); });
  setInterval(function () { if (marks.length) draw(); }, 800);

  function setMarking(args) {
    marking = !!args.on;
    hover = null;
    drag = null;
    if (args.keep) {
      var keep = {};
      args.keep.forEach(function (n) { keep[n] = true; });
      marks = marks.filter(function (m) { return keep[m.n]; });
    }
    if (args.clear) {
      marks = [];
      nextMark = 1;
    }
    if (overlay) overlay.style.cursor = marking ? 'crosshair' : '';
    document.documentElement.style.cursor = marking ? 'crosshair' : '';
    draw();
    return { marking: marking, marks: marks.length };
  }

  // Before Spark takes a picture: no outline under the pointer, marks in place.
  function still() {
    hover = null;
    drag = null;
    draw();
    return new Promise(function (resolve) {
      requestAnimationFrame(function () { requestAnimationFrame(function () { resolve({}); }); });
    });
  }

  var ops = {
    page: function () { return { text: snapshot() }; },
    click: click,
    type: type,
    press: press,
    scroll: scroll,
    wait: wait,
    check: function (args) {
      if (!args.count) return check();
      // The count alone (efp app open says it): the numbers it would hand out to name things are taken back,
      // so that efp app page still numbers the page from the top.
      var from = nextRef;
      var counted = check().count;
      for (var n = from; n < nextRef; n++) {
        var el = refs.get(n) && refs.get(n).deref();
        if (el) refOf.delete(el);
        refs.delete(n);
      }
      nextRef = from;
      return { count: counted };
    },
    mark: setMarking,
    still: still,
  };

  window.addEventListener('message', function (e) {
    if (e.source !== host) return;
    var m = e.data;
    if (!m || m.sparkDev !== 1 || typeof m.ask !== 'number' || typeof m.op !== 'string' || !ops.hasOwnProperty(m.op)) return;
    Promise.resolve().then(function () { return ops[m.op](m.args || {}); }).then(function (result) {
      post({ ask: m.ask, result: result });
    }, function (err) {
      post({ ask: m.ask, error: err && err.message ? err.message : String(err) });
    });
  });
})();
