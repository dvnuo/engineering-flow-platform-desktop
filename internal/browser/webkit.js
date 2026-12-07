// Spark's keys in a page of the browser on a Mac (webkit.go), in Spark's own
// content world of the page beside the helper (helper.js). A key event handed
// to WebKit's view is sent back to Spark's window when the page does not take
// it, where it would reach Spark's own page and its menu, so a key is pressed
// here instead: the page hears keydown, keypress and keyup as from a keyboard
// (made by a script: isTrusted is false), and what a browser does with the key
// when the page did not prevent it is done as a browser does it. Text goes in
// through the page's own editing (execCommand), which fires the input events
// a page listens to as typing does, and never through the member's input
// method. Copy, cut and paste do nothing more than the keys: they would reach
// the member's clipboard.
(function () {
  'use strict';
  if (globalThis.__sparkKeys) return;

  // The focused element, inside open shadow roots; the body when none is.
  function focused() {
    var el = document.activeElement;
    while (el && el.shadowRoot && el.shadowRoot.activeElement) el = el.shadowRoot.activeElement;
    if (!el || el === document.documentElement) el = document.body || document.documentElement;
    return el;
  }

  // What kind of field el is: input, textarea, editable, select or ''.
  function field(el) {
    if (!el || el.nodeType !== 1) return '';
    var tag = el.localName;
    if (tag === 'textarea') return 'textarea';
    if (tag === 'select') return 'select';
    if (tag === 'input') return /^(button|submit|reset|image|checkbox|radio|range|file|color|hidden)$/.test(el.type) ? '' : 'input';
    if (el.isContentEditable) return 'editable';
    return '';
  }

  function takesText(kind) {
    return kind === 'input' || kind === 'textarea' || kind === 'editable';
  }

  // A field for a password or a one-time code has the focus (the helper says).
  function secret() {
    return !!(globalThis.__spark && globalThis.__spark.active().secret);
  }

  var SECRET = 'spark:secret';

  function fire(type, el, k) {
    var code = k.keyCode || 0;
    var init = {
      key: k.key, code: k.code, location: 0, repeat: false, bubbles: true, cancelable: true, composed: true, view: window,
      ctrlKey: !!k.ctrl, altKey: !!k.alt, shiftKey: !!k.shift, metaKey: !!k.meta, keyCode: code, which: code, charCode: 0,
    };
    if (type === 'keypress') {
      init.charCode = init.keyCode = init.which = k.text.charCodeAt(0);
    }
    return el.dispatchEvent(new KeyboardEvent(type, init));
  }

  function edit(command, value) {
    try {
      return document.execCommand(command, false, value);
    } catch (e) {
      return false;
    }
  }

  // The element that scrolls under el: the nearest that can, or the page.
  function scroller(el) {
    for (var e = el; e && e.nodeType === 1 && e !== document.body && e !== document.documentElement; e = e.parentElement) {
      var s = getComputedStyle(e);
      if (/(auto|scroll|overlay)/.test(s.overflowY + ' ' + s.overflowX) &&
        (e.scrollHeight > e.clientHeight + 1 || e.scrollWidth > e.clientWidth + 1)) return e;
    }
    return document.scrollingElement || document.documentElement;
  }

  function move(alter, direction, granularity) {
    try {
      getSelection().modify(alter, direction, granularity);
    } catch (e) {
      // not in this page
    }
  }

  function shown(el) {
    if (el.checkVisibility) return el.checkVisibility({ visibilityProperty: true, checkVisibilityCSS: true });
    var s = getComputedStyle(el);
    return s.display !== 'none' && s.visibility !== 'hidden' && el.getClientRects().length > 0;
  }

  var TABBABLE = 'a[href],area[href],button,input,select,textarea,iframe,summary,[tabindex],[contenteditable=""],[contenteditable=true]';

  // Tab: the next element in the page's order of focus, or the one before.
  function tab(back) {
    var all = Array.prototype.filter.call(document.querySelectorAll(TABBABLE), function (e) {
      return !e.disabled && e.tabIndex >= 0 && !(e.localName === 'input' && e.type === 'hidden') && shown(e);
    });
    var order = all.filter(function (e) { return e.tabIndex > 0; })
      .sort(function (a, b) { return a.tabIndex - b.tabIndex; })
      .concat(all.filter(function (e) { return e.tabIndex === 0; }));
    if (!order.length) return;
    var at = order.indexOf(focused());
    var next = at < 0 ? order[back ? order.length - 1 : 0] : order[(at + (back ? -1 : 1) + order.length) % order.length];
    next.focus();
    if (field(next) === 'input' && next.select) {
      try {
        next.select();
      } catch (e) {
        // a field without a selection
      }
    }
  }

  // Enter in a field of a form submits it, as a browser does: with its first
  // submit button, or without one when the form has a single field.
  function submit(el) {
    var form = el.form;
    if (!form) return;
    var controls = Array.prototype.slice.call(form.elements);
    var button = controls.find(function (e) {
      return (e.localName === 'button' && e.type === 'submit') || (e.localName === 'input' && (e.type === 'submit' || e.type === 'image'));
    });
    if (button) {
      if (!button.disabled) button.click();
      return;
    }
    var fields = controls.filter(function (e) {
      return e.localName === 'input' && /^(text|search|url|tel|email|password|number|date|month|week|time|datetime-local)$/.test(e.type);
    });
    if (fields.length > 1) return;
    if (form.requestSubmit) form.requestSubmit();
    else form.submit();
  }

  function step(select, by) {
    var i = select.selectedIndex + by;
    while (i >= 0 && i < select.options.length && select.options[i].disabled) i += by;
    if (i < 0 || i >= select.options.length || i === select.selectedIndex) return;
    select.selectedIndex = i;
    select.dispatchEvent(new Event('input', { bubbles: true }));
    select.dispatchEvent(new Event('change', { bubbles: true }));
  }

  var ACTIVATES = 'a[href],area[href],button,summary,input[type=button],input[type=submit],input[type=reset],input[type=image]';
  var TOGGLES = 'button,summary,input[type=button],input[type=submit],input[type=reset],input[type=image],input[type=checkbox],input[type=radio]';

  // Control or Command with a letter: what only edits is done (select all,
  // undo, redo); the rest is the page's own.
  function shortcut(el, kind, k) {
    switch (k.key.toLowerCase()) {
      case 'a':
        if ((kind === 'input' || kind === 'textarea') && el.select) el.select();
        else edit('selectAll');
        return;
      case 'z':
        edit(k.shift ? 'redo' : 'undo');
        return;
      case 'y':
        edit('redo');
        return;
    }
  }

  // What a browser does with a key the page did not prevent.
  function act(el, kind, k, types) {
    if ((k.ctrl || k.meta) && !k.alt && k.key.length === 1) return shortcut(el, kind, k);
    if (k.ctrl || k.meta || k.alt) return;
    var text = takesText(kind);
    var page = innerHeight * 0.875;
    switch (k.key) {
      case 'Enter':
        if (kind === 'input') submit(el);
        else if (kind === 'textarea') edit('insertText', '\n');
        else if (kind === 'editable') edit('insertParagraph');
        else if (el.matches && el.matches(ACTIVATES)) el.click();
        return;
      case 'Tab':
        tab(k.shift);
        return;
      case 'Backspace':
        if (text) edit('delete');
        return;
      case 'Delete':
        if (text) edit('forwardDelete');
        return;
      case 'Escape':
        return;
      case 'F5':
        location.reload();
        return;
      case 'ArrowLeft':
      case 'ArrowRight':
      case 'ArrowUp':
      case 'ArrowDown': {
        var forward = k.key === 'ArrowRight' || k.key === 'ArrowDown';
        var line = k.key === 'ArrowUp' || k.key === 'ArrowDown';
        if (kind === 'select') step(el, forward ? 1 : -1);
        else if (text) move(k.shift ? 'extend' : 'move', forward ? 'forward' : 'backward', line ? 'line' : 'character');
        else if (line) scroller(el).scrollBy(0, forward ? 40 : -40);
        else scroller(el).scrollBy(forward ? 40 : -40, 0);
        return;
      }
      case 'Home':
      case 'End': {
        var end = k.key === 'End';
        if (text) {
          move(k.shift ? 'extend' : 'move', end ? 'forward' : 'backward', 'lineboundary');
        } else {
          var s = scroller(el);
          s.scrollTo(s.scrollLeft, end ? s.scrollHeight : 0);
        }
        return;
      }
      case 'PageUp':
      case 'PageDown':
        scroller(el).scrollBy(0, k.key === 'PageUp' ? -page : page);
        return;
      case ' ':
        if (text) edit('insertText', ' ');
        else if (el.matches && el.matches(TOGGLES)) el.click();
        else if (kind !== 'select') scroller(el).scrollBy(0, k.shift ? -page : page);
        return;
    }
    if (types && text) edit('insertText', k.text);
  }

  // press presses a key where the focus is: k is {key, code, keyCode, text,
  // ctrl, alt, shift, meta}, as the DevTools protocol has it (keys.go).
  function press(k) {
    var el = focused();
    var kind = field(el);
    var types = !!k.text && k.key !== 'Enter' && !k.ctrl && !k.meta && !k.alt;
    if ((types || k.key === 'Backspace' || k.key === 'Delete') && takesText(kind) && secret()) throw new Error(SECRET);
    var go = fire('keydown', el, k);
    if (go && k.text) go = fire('keypress', el, k);
    if (go) act(el, kind, k, types);
    fire('keyup', focused(), k);
    return true;
  }

  // insert types text where the focus is, in place of what is selected.
  function insert(text) {
    if (secret()) throw new Error(SECRET);
    if (!edit('insertText', String(text))) throw new Error('the focused element did not take the text');
    return true;
  }

  // wheel scrolls what scrolls at x, y of the view by dy, down when dy is more than 0.
  function wheel(x, y, dy) {
    scroller(document.elementFromPoint(x, y) || document.body).scrollBy(0, dy);
    return true;
  }

  // size is the page's whole size, in CSS pixels.
  function size() {
    var d = document.documentElement;
    var b = document.body;
    return { width: Math.max(d.scrollWidth, b ? b.scrollWidth : 0), height: Math.max(d.scrollHeight, b ? b.scrollHeight : 0) };
  }

  globalThis.__sparkKeys = { press: press, insert: insert, wheel: wheel, size: size };
})();
