// Spark's helper for an app being made. Spark puts it into the app's pages,
// as their first script, only while the app is tried from its folder beside
// the conversation of the assistant that makes it. It tells Spark what the
// page logs and what goes wrong in it, carries out what the assistant asks
// (the page as text, a click, typing, a key, scrolling, waiting) and draws the
// marks the member puts on the page. It talks to Spark's page alone, and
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
    if (el.labels && el.labels.length) return flat(el.labels[0].innerText);
    return '';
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
