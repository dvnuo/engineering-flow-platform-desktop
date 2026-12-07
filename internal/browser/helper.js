// Spark's helper in a page of the browser beside a conversation. Spark puts it
// into a world of its own in the page (Page.createIsolatedWorld): it sees the
// page's elements, but the page's scripts never see it and cannot change what
// it does. It reads the page as text for the assistant, finds what the
// assistant names, says where to click it and whether the click sends
// something, and readies a field for typing. The clicks and keys themselves are
// the browser's own input, sent by Spark (internal/browser).
(function () {
  'use strict';
  if (globalThis.__spark) return;

  var MAX_LINES = 1500;
  var MAX_PAGE = 60000;

  function clip(text, n) {
    text = String(text);
    return text.length > n ? text.slice(0, n) + '…' : text;
  }

  function flat(text) {
    return String(text || '').replace(/\s+/g, ' ').trim();
  }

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
      if (!el || !el.isConnected) throw new Error('[' + m[1] + '] is not on the page any more: read it again with efp browser page');
      return el;
    }
    if (!target) throw new Error('name an element: [n] from efp browser page, or a CSS selector');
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

  var INTERACTIVE = 'a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=checkbox],[role=radio],' +
    '[role=tab],[role=menuitem],[role=option],[role=switch],[role=combobox],[role=searchbox],[role=textbox],' +
    '[contenteditable=""],[contenteditable=true],[tabindex]:not([tabindex="-1"]),[onclick]';

  // Pages made with scripts often make a plain element clickable: it shows a
  // hand over itself, and its parent does not.
  function pointer(el) {
    if (el.localName === 'html' || el.localName === 'body') return false;
    if (getComputedStyle(el).cursor !== 'pointer') return false;
    var up = el.parentElement;
    return !up || getComputedStyle(up).cursor !== 'pointer';
  }

  function interactive(el) {
    if (el.matches(INTERACTIVE)) return !(el.localName === 'input' && el.type === 'hidden');
    return pointer(el);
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
    if (el.labels && el.labels.length) {
      // A label around its field holds the field's own text too (a list's options).
      var parts = Array.prototype.filter.call(el.labels[0].childNodes, function (n) { return n !== el && !(n.contains && n.contains(el)); });
      return flat(parts.map(function (n) { return n.nodeType === 1 ? n.innerText : n.textContent; }).join(' '));
    }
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

  // A field for a password or a one-time code: Spark never types into one.
  var SECRET_NAME = /pass(word|code|wd)|one.?time|otp|verification.?code|security.?code|pin.?code|驗證碼|验证码|密碼|密码/i;

  function secret(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.localName === 'input' && el.type === 'password') return true;
    var auto = String(el.getAttribute('autocomplete') || '');
    if (/current-password|new-password|one-time-code/.test(auto)) return true;
    var said = [el.name, el.id, el.getAttribute('aria-label'), el.placeholder, labelOf(el)].join(' ');
    return (el.localName === 'input' || el.localName === 'textarea') && SECRET_NAME.test(said);
  }

  function describe(el) {
    var role = roleOf(el);
    var line = role + ' ' + JSON.stringify(nameOf(el));
    var tag = el.localName;
    if (role === 'textbox' || role === 'searchbox' || role === 'combobox') {
      var value = tag === 'input' || tag === 'textarea' ? el.value : flat(el.innerText);
      if (secret(el) && value) value = '•'.repeat(Math.min(value.length, 8));
      line += ' = ' + JSON.stringify(clip(value, 200));
      if (tag === 'input' && el.type !== 'text' && el.type) line += ' (' + el.type + ')';
      if (secret(el)) line += ' (secret: the member types it)';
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
      line += ' -> ' + clip(el.href || el.getAttribute('href'), 160);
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
  // or typed into carries a number for efp browser click / type.
  function page() {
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
        if (SKIP[tag] || !shown(el)) continue;
        if (tag === 'iframe' || tag === 'frame') {
          var title = el.getAttribute('title') || el.getAttribute('name') || '';
          add(depth, 'frame' + (title ? ' ' + JSON.stringify(clip(flat(title), 80)) : '') + ' (its content is not read; efp browser shot shows it)');
          continue;
        }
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
        if (!el.querySelector(INTERACTIVE) && !el.querySelector('h1,h2,h3,h4,h5,h6,img,table,ul,ol,iframe') && !el.shadowRoot) {
          var all = flat(el.innerText);
          if (all) add(depth, JSON.stringify(clip(all, 300)));
          continue;
        }
        if (el.shadowRoot) walk(el.shadowRoot, depth);
        walk(el, depth);
      }
    }
    if (document.body) walk(document.body, 0);
    var scroller = document.scrollingElement || document.documentElement;
    var head = [
      'page: ' + JSON.stringify(document.title || '') + ' at ' + location.href,
      'size: ' + innerWidth + '×' + innerHeight + (scroller.scrollHeight > innerHeight + 1 ? ', scrolled to ' + Math.round(scroller.scrollTop) + ' of ' + scroller.scrollHeight : ''),
    ];
    var active = document.activeElement;
    if (active && active !== document.body && active !== document.documentElement && active.localName !== 'iframe') {
      head.push('focus: [' + ref(active) + ']');
    }
    var text = head.join('\n') + '\n\n' + lines.join('\n');
    if (full) text += '\n… (the page goes on: efp browser page shows the first ' + lines.length + ' lines; scroll, or name an element with a CSS selector)';
    return text;
  }

  // --- what may send or change something: the member allows it first ---

  var RISKY = new RegExp('\\b(send|submit|post|publish|pay|payment|purchase|buy|place order|checkout|check out|delete|remove|discard|' +
    'confirm|approve|reject|merge|deploy|transfer|withdraw|accept|agree|reply|forward|share|invite|upload|unsubscribe|' +
    'terminate|revoke)\\b|发送|發送|提交|发布|發佈|發布|发表|發表|付款|支付|购买|購買|下单|下單|结账|結賬|结帐|結帳|删除|刪除|' +
    '移除|确认|確認|批准|同意|接受|合并|合併|部署|转账|轉賬|轉帳|回复|回覆|转发|轉發|分享|邀请|邀請|上传|上載|上傳', 'i');

  var SEARCH = /search|query|filter|find|lookup|搜索|搜尋|查找|查詢|查询|篩選|筛选/i;

  function searchField(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.localName === 'input' && el.type === 'search') return true;
    var role = el.getAttribute('role');
    if (role === 'searchbox' || role === 'combobox') return true;
    if (el.closest && el.closest('[role=search],form[role=search]')) return true;
    var said = [el.name, el.id, el.getAttribute('aria-label'), el.placeholder, el.getAttribute('title')].join(' ');
    return SEARCH.test(said) || el.name === 'q';
  }

  function field(el) {
    if (!el || el.nodeType !== 1) return '';
    var tag = el.localName;
    if (tag === 'textarea') return 'textarea';
    if (tag === 'select') return 'select';
    if (tag === 'input') return /^(button|submit|reset|image|checkbox|radio|range|file|color|hidden)$/.test(el.type) ? '' : 'input';
    if (el.isContentEditable) return 'editable';
    return '';
  }

  // Why a click on el may send or change something, or "".
  function clickRisk(el) {
    var control = el.closest ? (el.closest('button,input,a,[role=button],[role=menuitem],[role=link]') || el) : el;
    var tag = control.localName;
    if (tag === 'input' && /^(submit|image)$/.test(control.type) && control.form) return 'it submits a form';
    if (tag === 'button' && control.type === 'submit' && control.form) return 'it submits a form';
    var words = [nameOf(control), control.getAttribute('title'), control.value].join(' ');
    if (RISKY.test(words)) return 'it looks like it sends, submits or changes something';
    return '';
  }

  // Why Enter in el may send or change something, or "".
  function enterRisk(el) {
    var kind = field(el);
    if (!kind || kind === 'select' || searchField(el)) return '';
    if (kind === 'input' && el.form) return 'Enter submits the form';
    return 'Enter may send what was typed';
  }

  // --- what the assistant asks ---

  function point(target, force) {
    var el = find(target);
    if (!shown(el)) throw new Error('that element is not shown on the page');
    if (el.disabled) throw new Error('that element is disabled');
    el.scrollIntoView({ block: 'center', inline: 'center' });
    var r = el.getBoundingClientRect();
    var x = r.left + r.width / 2;
    var y = r.top + r.height / 2;
    if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) throw new Error('that element is outside the page\'s view and could not be scrolled to');
    var top = document.elementFromPoint(x, y);
    if (top && top !== el && !el.contains(top) && !force) {
      throw new Error('it is covered by ' + (interactive(top) ? describe(top) : '<' + top.localName + '> ' + JSON.stringify(clip(flat(top.innerText), 80))) +
        '; close what covers it, or click with --force');
    }
    return { x: x, y: y, line: describe(el), risk: clickRisk(el), secret: secret(el) };
  }

  function prepare(target) {
    var el = find(target);
    var kind = field(el);
    if (!kind) throw new Error('that element does not take text: ' + describe(el));
    if (secret(el)) return { secret: true, line: describe(el) };
    if (el.disabled || el.readOnly) throw new Error('that field does not take text: it is disabled or read-only');
    el.scrollIntoView({ block: 'center', inline: 'center' });
    if (el.focus) el.focus({ preventScroll: true });
    if (kind === 'input' || kind === 'textarea') {
      if (el.select) el.select();
    } else if (kind === 'editable') {
      var range = document.createRange();
      range.selectNodeContents(el);
      var sel = getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    }
    return { kind: kind, line: describe(el), enterRisk: enterRisk(el) };
  }

  function choose(target, text) {
    var el = find(target);
    if (el.localName !== 'select') throw new Error('that element is not a list');
    var option = Array.prototype.find.call(el.options, function (o) { return o.value === text || flat(o.text) === text; });
    if (!option) throw new Error('the list has no ' + JSON.stringify(text) + '; it has ' + Array.prototype.map.call(el.options, function (o) { return JSON.stringify(flat(o.text)); }).join(', '));
    el.value = option.value;
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    return { line: describe(el) };
  }

  // The focused element: what a key goes to. Enter or Space on a button does
  // what a click on it does.
  function active() {
    var el = document.activeElement;
    if (!el || el === document.body || el === document.documentElement) return { line: '', secret: false, enterRisk: '', clickRisk: '', field: '' };
    if (el.localName === 'iframe') return { line: 'a frame', secret: false, enterRisk: '', clickRisk: '', field: '' };
    var kind = field(el);
    return { line: describe(el), secret: secret(el), enterRisk: enterRisk(el), clickRisk: kind ? '' : clickRisk(el), field: kind };
  }

  function line(target) {
    return describe(find(target));
  }

  function scroll(to) {
    var scroller = document.scrollingElement || document.documentElement;
    if (to === 'top') scroller.scrollTo(0, 0);
    else if (to === 'bottom') scroller.scrollTo(0, scroller.scrollHeight);
    else if (to !== 'down' && to !== 'up') find(to).scrollIntoView({ block: 'center' });
    return 'scrolled to ' + Math.round(scroller.scrollTop) + ' of ' + scroller.scrollHeight;
  }

  function view() {
    return { width: innerWidth, height: innerHeight };
  }

  function has(text, selector, gone) {
    var there;
    if (selector) {
      var el;
      try {
        el = document.querySelector(selector);
      } catch (e) {
        throw new Error(JSON.stringify(selector) + ' is not a CSS selector');
      }
      there = !!el && shown(el);
    } else {
      there = !!document.body && document.body.innerText.indexOf(String(text)) >= 0;
    }
    return gone ? !there : there;
  }

  globalThis.__spark = { page: page, point: point, prepare: prepare, choose: choose, active: active, line: line, scroll: scroll, view: view, has: has };
})();
