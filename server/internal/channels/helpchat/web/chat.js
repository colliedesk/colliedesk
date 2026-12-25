/* The help center's AI chat for end users: the chat page (/chat), the widget frame (/chat?embed=1) and the
   chat box of an article page. It writes the page only with createElement and textContent (the page's
   Content-Security-Policy requires Trusted Types: no HTML string ever reaches the DOM) and talks only to
   its own help center (connect-src 'self'). docs/internals/ai-chat.md. */
(function () {
  'use strict';
  var LIMIT = 1000, LINE_LIMIT = 2000, POLL_EVERY = 2000, POLL_FOR = 60000, GROUP_MS = 60000, TYPED_MS = 6000;
  // The visual viewport shrinks when the on-screen keyboard opens; 100dvh does not on iOS. CSSOM is allowed.
  if (window.visualViewport) {
    var vv = function () { document.documentElement.style.setProperty('--vvh', Math.round(visualViewport.height) + 'px'); };
    visualViewport.addEventListener('resize', vv); vv();
  }

  /* ---------- the chat's words, in the language of the page around it (data-config text, or the
     article box's data-text; helpcenter.ChatText on the server) ---------- */
  var W = {}, LANG = document.documentElement.lang || 'en';
  function word(key, vars) {
    var s = W[key] || key;
    if (vars) Object.keys(vars).forEach(function (k) { s = s.split('{' + k + '}').join(vars[k]); });
    return s;
  }
  function num(n) { try { return n.toLocaleString(LANG); } catch (e) { return n.toLocaleString('en'); } }
  function clock(at) { var d = at ? new Date(at) : new Date(); try { return d.toLocaleTimeString(LANG, { hour: 'numeric', minute: '2-digit' }); } catch (e) { return d.toLocaleTimeString('en', { hour: 'numeric', minute: '2-digit' }); } }

  /* ---------- tiny DOM helpers ---------- */
  var SVGNS = 'http://www.w3.org/2000/svg';
  var ICONS = {
    send: ['M12 19V5', 'M5 12l7-7 7 7'], back: ['M19 12H5', 'M12 19l-7-7 7-7'], edit: ['M12 20h9', 'M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z'],
    person: ['M20 21a8 8 0 0 0-16 0', 'M12 13a4 4 0 1 0 0-8 4 4 0 0 0 0 8Z'], expand: ['M15 3h6v6', 'M9 21H3v-6', 'M21 3l-7 7', 'M3 21l7-7'],
    open: ['M14 3h7v7', 'M10 14 21 3', 'M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5'], close: ['M18 6 6 18', 'M6 6l12 12'],
    up: ['M7 10v11', 'M15 5.9 14 10h5.8a2 2 0 0 1 2 2.3l-1.4 7a2 2 0 0 1-2 1.7H7V10l4-8a3 3 0 0 1 4 3.9Z'],
    down: ['M17 14V3', 'M9 18.1 10 14H4.2a2 2 0 0 1-2-2.3l1.4-7A2 2 0 0 1 5.6 3H17v11l-4 8a3 3 0 0 1-4-3.9Z'],
    copy: ['M9 9h11v11H9z', 'M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1'],
    info: ['M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z', 'M12 11v5', 'M12 8h.01'], alert: ['M12 9v4', 'M12 17h.01', 'M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z'],
    check: ['M20 6 9 17l-5-5'], pause: ['M10 4H6v16h4z', 'M18 4h-4v16h4z'], search: ['M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14Z', 'M20 20l-3.5-3.5'],
    clock: ['M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z', 'M12 7v5l3 2']
  };
  function icon(name) {
    var s = document.createElementNS(SVGNS, 'svg');
    s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('class', 'i'); s.setAttribute('aria-hidden', 'true'); s.setAttribute('focusable', 'false');
    ICONS[name].forEach(function (d) { var p = document.createElementNS(SVGNS, 'path'); p.setAttribute('d', d); s.appendChild(p); });
    return s;
  }
  function el(tag, attrs, kids) {
    var n = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      if (k === 'text') n.textContent = attrs[k];
      else if (k === 'on') { if (attrs.on) Object.keys(attrs.on).forEach(function (e) { n.addEventListener(e, attrs.on[e]); }); }
      else if (attrs[k] !== false && attrs[k] != null) n.setAttribute(k, attrs[k] === true ? '' : attrs[k]);
    });
    (kids || []).forEach(function (c) { if (c) n.appendChild(typeof c === 'string' ? document.createTextNode(c) : c); });
    return n;
  }
  function iconBtn(name, label, on, extra) {
    var a = { type: 'button', 'class': 'icon-btn', 'aria-label': label, title: label, on: on ? { click: on } : null };
    for (var k in extra) a[k] = extra[k];
    return el('button', a, [icon(name)]);
  }
  function note(kind, iconName, strong, more, actions, role) {
    return el('div', { 'class': 'note' + (kind ? ' ' + kind : ''), role: role || null }, [icon(iconName), el('p', null, [el('strong', { text: strong }), more ? ' ' : '', more ? el('span', { 'class': 'more', text: more }) : '']),
      actions && actions.length ? el('div', { 'class': 'note-actions' }, actions) : null]);
  }

  /* ---------- the server ---------- */
  function Api(c) { this.c = c; }
  Api.prototype.url = function (path, query) {
    var u = new URL(this.c.api + path, location.href);
    if (query) Object.keys(query).forEach(function (k) { if (query[k] != null) u.searchParams.set(k, query[k]); });
    if (this.c.channel) u.searchParams.set('channel', this.c.channel);
    if (this.c.surface === 'embed') u.searchParams.set('surface', 'widget');
    // The language the reader reads: the chat page's own ?lang, or the help center page around the box.
    // The server keeps it only when it is a language the help center shows.
    var lang = new URLSearchParams(location.search).get('lang') || (this.c.surface !== 'embed' ? document.documentElement.lang : '');
    if (lang) u.searchParams.set('lang', lang);
    return u.href;
  };
  Api.prototype.call = function (method, path, body, query, signal) {
    var init = { method: method, credentials: 'same-origin', headers: {} };
    if (signal) init.signal = signal;
    if (body !== undefined) { init.headers['Content-Type'] = 'application/json'; init.body = JSON.stringify(body); }
    return fetch(this.url(path, query), init);
  };
  // code is an error answer's code (contracts: Error), '' when it has none.
  function code(response) { return response.json().then(function (b) { return (b && b.error && b.error.code) || ''; }, function () { return ''; }); }
  function retryMs(response, fallback) { var n = parseInt(response.headers.get('Retry-After'), 10); return n > 0 ? n * 1000 : fallback; }

  // fullPage is the chat page in the language of the page around an article's box (the server keeps
  // only a language the help center shows).
  function fullPage(page) {
    var u = new URL(page, location.href);
    if (document.documentElement.lang) u.searchParams.set('lang', document.documentElement.lang);
    return u.pathname + u.search;
  }

  /* ---------- an answer's text: **bold**, lines and lists, [#n] markers, the hidden-contact sentence ---------- */
  var HIDDEN = '[contact details hidden — not in the articles]';
  function unmark(t) { return t.replace(/\s*\[#\d+\]/g, '').replace(/\*\*/g, ''); }
  // spoken is a stretch of the answer as a screen reader hears it: no markers, no list marks, no asterisks.
  function spoken(t) { return unmark(t).replace(/^\s*(?:[-*•]|\d+[.)])\s+/gm, '').replace(/\*+/g, ''); }
  // whole: the stretch closes every mark it opens (a ** or a [#n] may arrive cut between two pieces of the stream).
  function whole(t) { return !/\[#?\d*$|\*$/.test(t) && (t.match(/\*\*/g) || []).length % 2 === 0; }
  function Writer(body) { this.body = body; this.block = null; this.list = null; this.text = []; this.atLineStart = true; }
  Writer.prototype.line = function () {
    this.block = null; this.atLineStart = true;
  };
  Writer.prototype.target = function (lead) {
    if (this.block) return this.block;
    var m = /^\s*(?:[-*•]|\d+[.)])\s+/.exec(lead);
    if (m) {
      if (!this.list || this.list.tagName !== (/\d/.test(m[0]) ? 'OL' : 'UL')) { this.list = el(/\d/.test(m[0]) ? 'ol' : 'ul'); this.body.appendChild(this.list); }
      this.block = el('li'); this.list.appendChild(this.block);
      return { block: this.block, skip: m[0].length };
    }
    if (lead.trim()) { this.list = null; this.block = el('p'); this.body.appendChild(this.block); }
    return { block: this.block, skip: 0 };
  };
  // add writes a piece of the answer (a checked sentence); fresh marks it for the fade-in.
  Writer.prototype.add = function (piece, fresh) {
    var self = this;
    piece.split('\n').forEach(function (part, i) {
      if (i > 0) self.line();
      if (!part) return;
      var skip = 0;
      if (self.atLineStart) {
        if (!part.trim()) return;
        var t = self.target(part); skip = t.skip;
        if (!t.block) return;
        self.atLineStart = false;
      }
      var span = el('span', { 'class': fresh ? 's-new' : null });
      // A marker before its punctuation moves after it ("depot [#3]." → "depot.[#3]").
      var text = part.slice(skip).replace(/\s+\[#/g, '[#').replace(/((?:\[#\d+\])+)([.,;:!?])/g, '$2$1');
      text.split(/(\*\*[^*]+\*\*|\[#\d+\])/).forEach(function (bit) {
        if (!bit) return;
        var m = /^\[#(\d+)\]$/.exec(bit);
        if (m) span.appendChild(el('span', { 'class': 'cite cite-wait', 'data-number': m[1], 'aria-hidden': 'true' }));
        else if (/^\*\*/.test(bit)) span.appendChild(el('strong', { text: bit.slice(2, -2) }));
        else if (bit.indexOf(HIDDEN) >= 0) bit.split(HIDDEN).forEach(function (rest, j) { if (j) span.appendChild(el('span', { 'class': 'redacted', text: HIDDEN })); if (rest) span.appendChild(document.createTextNode(rest)); });
        else span.appendChild(document.createTextNode(bit));
      });
      self.block.appendChild(span);
    });
    this.text.push(piece);
  };
  // plain is the answer as text (Copy answer): the marks come off the whole of it, never a piece, which may cut one.
  Writer.prototype.plain = function () { return unmark(this.text.join('')).trim(); };
  // links: only the article's own links become links (links_allowed); the rest stay text.
  function linkify(body, allowed) {
    if (!allowed || !allowed.length) return;
    var walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT), nodes = [], n;
    while ((n = walker.nextNode())) nodes.push(n);
    nodes.forEach(function (node) {
      allowed.forEach(function (link) {
        var at = node.nodeValue.indexOf(link);
        if (at < 0 || !/^https?:\/\//i.test(link)) return;
        var after = node.splitText(at); after.splitText(link.length);
        after.parentNode.replaceChild(el('a', { href: link, rel: 'noopener nofollow', target: '_blank', text: link }), after);
      });
    });
  }

  /* ---------- the chat frame ---------- */
  function Chat(host, c) {
    this.host = host; this.c = c; this.api = new Api(c); this.compact = c.surface !== 'page';
    this.article = c.article || null; this.busy = false; this.handed = false;
    // ai: the AI answers here (false: a person-first chat); live: a person of the team can answer in it.
    this.ai = c.ai !== false; this.liveOn = !!c.live; this.minutes = c.reply_minutes || null;
    this.tell = c.tell || function () {};
    this.reset(); this.build();
  }
  // reset forgets the live chat (state ls: waiting, live, email, ended; null before Talk to a person).
  Chat.prototype.reset = function () {
    if (this.ctl) this.ctl.abort();
    clearTimeout(this.timer);
    this.ls = null; this.ids = {}; this.pending = []; this.cursor = null; this.teamAt = null; this.seenAt = null;
    this.joined = false; this.email = null; this.unread = 0; this.polling = false; this.ctl = null; this.card = null;
  };
  Chat.prototype.name = function () { return this.c.name; };
  // person: the chat is with a person (the AI is off, or a person took over).
  Chat.prototype.person = function () { return !this.ai || !!this.ls; };
  Chat.prototype.build = function () {
    var self = this, c = this.c;
    var root = el('div', { 'class': 'chat' + (this.compact ? ' chat-compact' : '') });
    var top = el('header', { 'class': 'chat-top' });
    function title(tag, text, id, short) {
      self.titleName = short ? el('span', null, [el('span', { 'class': 't-long', text: text }), el('span', { 'class': 't-short', 'aria-hidden': 'true', text: short })]) : el('span', { text: text });
      self.aiTag = el('span', { 'class': 'ai-tag', text: word('aiTag'), title: word('aiTagTitle') });
      self.sub = el('span', { 'class': 'chat-sub', hidden: true });
      self.titleWords = self.titleName.cloneNode(true);
      return el(tag, { 'class': 'chat-title', id: id }, [self.titleName, self.aiTag, self.sub]);
    }
    if (c.surface === 'page') {
      top.appendChild(el('a', { 'class': 'icon-btn chat-back', href: c.home, 'aria-label': word('backToHelpCenter'), title: word('backToHelpCenter') }, [icon('back')]));
      top.appendChild(el('a', { 'class': 'brand', href: c.home, title: word('backToHelpCenter') }, [c.logo ? el('img', { 'class': 'brand-logo', src: c.logo.url, alt: c.logo.alt, width: c.logo.width || null, height: c.logo.height || null }) : c.siteTitle]));
      top.appendChild(title('h1', word('askName', { name: c.name })));
      this.personTop = el('button', { type: 'button', 'class': 'btn btn-quiet person', on: { click: function () { self.talk(); } } }, [icon('person'), el('span', { 'class': 'p-label', text: word('talkToPerson') })]);
      this.personIcon = iconBtn('person', word('talkToPerson'), function () { self.talk(); }, { 'class': 'icon-btn person-icon' });
      top.appendChild(el('div', { 'class': 'top-actions' }, [this.personTop, this.personIcon,
        el('button', { type: 'button', 'class': 'btn new', 'aria-label': word('newChat'), on: { click: function () { self.confirmNew(this); } } }, [icon('edit'), el('span', { 'class': 'label', text: word('newChat') })])]));
    } else {
      top.appendChild(title(c.surface === 'embed' ? 'h1' : 'h2', c.surface === 'article' ? word('askAboutArticle') : word('askName', { name: c.name }), 'chat-title', c.surface === 'article' ? word('thisArticle') : null));
      top.appendChild(iconBtn('edit', word('newChat'), function () { self.confirmNew(this); }));
      if (c.surface === 'article') top.appendChild(el('a', { 'class': 'icon-btn', href: fullPage(c.page), 'aria-label': word('openFullChat'), title: word('openFullChat') }, [icon('expand')]));
      else top.appendChild(iconBtn('open', word('openFullChatTab'), function () { self.openFull(); }));
      top.appendChild(iconBtn('close', word('closeChat'), function () { c.onClose && c.onClose(); }));
    }
    root.appendChild(top);
    if (c.surface === 'article' || this.article) { this.chipRow = el('div', { 'class': 'chip-row' }); root.appendChild(this.chipRow); this.renderChip(); }
    if (c.surface !== 'article') this.buildSearch(root);
    this.scroll = el('div', { 'class': 'chat-scroll' });
    this.thread = el('div', { 'class': 'thread' });
    this.scroll.appendChild(this.thread);
    root.appendChild(this.scroll);
    this.foot = el('div', { 'class': 'composer-wrap' });
    root.appendChild(this.foot);
    this.live = el('div', { 'class': 'sr-live', 'aria-live': 'polite', 'aria-atomic': 'false', 'aria-relevant': 'additions' });
    root.appendChild(this.live);
    this.host.appendChild(root);
    this.root = root;
    this.header();
    this.buildComposer();
  };
  /* ---------- Search articles (the site's frame and the chat page, not an article's box): the help
     center search's first three, as anyone reads them. Typing keeps nothing; Enter keeps the search
     once, as the help center's results page does. ---------- */
  Chat.prototype.buildSearch = function (root) {
    var self = this;
    this.searchInput = el('input', { type: 'search', placeholder: word('searchArticles'), 'aria-label': word('searchArticles'), maxlength: '200', autocomplete: 'off', enterkeyhint: 'search',
      'aria-controls': 'found', 'aria-describedby': 'found-count' });
    this.searchClear = iconBtn('close', word('clearSearch'), function () { self.clearSearch(true); }, { hidden: true });
    root.appendChild(el('div', { 'class': 'chat-search', role: 'search' }, [el('label', { 'class': 'chat-search-field' },
      [icon('search'), el('span', { 'class': 'visually-hidden', text: word('searchArticles') }), this.searchInput, this.searchClear])]));
    this.searchInput.addEventListener('input', function () { self.searchSoon(); });
    this.searchInput.addEventListener('keydown', function (e) {
      if (e.key === 'Enter') { e.preventDefault(); self.search(true); }
      else if (e.key === 'Escape' && self.searchInput.value) { e.preventDefault(); e.stopPropagation(); self.clearSearch(true); }
    });
  };
  Chat.prototype.searchSoon = function () {
    var self = this, q = this.searchInput.value.trim();
    clearTimeout(this.searchTimer);
    this.searchClear.hidden = !this.searchInput.value;
    if (q.length < 2) { this.closeFound(); return; }
    this.searchTimer = setTimeout(function () { self.search(false); }, 250);
  };
  // search asks the server; keep (Enter) keeps the search, once for the same words.
  Chat.prototype.search = function (keep) {
    var self = this, q = this.searchInput.value.trim();
    clearTimeout(this.searchTimer);
    // Enter again on the same words keeps no second search, whatever it found.
    if (q.length < 2 || keep && this.kept === q) return;
    if (this.searchCtl) this.searchCtl.abort();
    var ctl = this.searchCtl = new AbortController();
    this.openFound();
    this.found.setAttribute('aria-busy', 'true');
    if (this.foundCount) {
      this.foundCount.textContent = '';
      this.foundCount.appendChild(el('span', { 'class': 'spin', 'aria-hidden': 'true' }));
      this.foundCount.appendChild(document.createTextNode(' ' + word('searching')));
    }
    this.api.call('GET', '/search', undefined, { q: q, log: keep ? '1' : null }, ctl.signal).then(function (r) {
      if (!r.ok) throw new Error('search ' + r.status);
      return r.json();
    }).then(function (answer) {
      if (ctl !== self.searchCtl) return;
      if (keep) self.kept = q;
      self.renderFound(answer);
    }, function (e) {
      if (ctl === self.searchCtl && e.name !== 'AbortError') self.renderFoundError();
    });
  };
  // openFound shows the search's section in place of the thread, keeping the thread's place.
  Chat.prototype.openFound = function () {
    if (this.found) return;
    this.threadTop = this.scroll.scrollTop;
    this.found = el('section', { 'class': 'found', id: 'found', 'aria-label': word('searchArticles') });
    this.foundCount = null;
    this.thread.hidden = true;
    this.scroll.appendChild(this.found);
    this.scroll.scrollTop = 0;
  };
  Chat.prototype.closeFound = function () {
    clearTimeout(this.searchTimer);
    if (this.searchCtl) { this.searchCtl.abort(); this.searchCtl = null; }
    this.kept = null;
    if (!this.found) return;
    this.found.remove(); this.found = null; this.foundCount = null;
    this.thread.hidden = false;
    this.scroll.scrollTop = this.threadTop || 0;
  };
  // clearSearch empties the field (its clear button, Esc) and brings the thread back.
  Chat.prototype.clearSearch = function (focus) {
    this.searchInput.value = '';
    this.searchClear.hidden = true;
    this.closeFound();
    if (focus) this.searchInput.focus();
  };
  Chat.prototype.renderFound = function (answer) {
    var self = this, found = this.found, results = answer.results || [];
    found.removeAttribute('aria-busy');
    found.textContent = '';
    this.foundCount = null;
    if (!results.length) {
      found.appendChild(note('', 'search', word('noArticleMatches', { q: answer.query }), word('tryOtherWords'),
        [el('button', { type: 'button', 'class': 'btn', text: word('askAssistant'), on: { click: function () { self.askInstead(answer.query); } } })], 'status'));
      return;
    }
    this.foundCount = el('p', { 'class': 'found-count', id: 'found-count', role: 'status', text: results.length === 1 ? word('articlesOne') : word('articlesN', { n: num(results.length) }) });
    found.appendChild(this.foundCount);
    var list = el('ul', { 'class': 'tabs' });
    results.forEach(function (r) {
      list.appendChild(el('li', null, [el('a', { 'class': 'tab', href: self.c.surface === 'embed' ? r.frame : r.page },
        [r.folder ? el('span', { 'class': 'tab-folder', text: r.folder }) : null, el('span', { 'class': 'tab-title', text: r.title })])]));
    });
    found.appendChild(list);
    found.appendChild(el('div', { 'class': 'found-more' }, [el('a', { 'class': 'btn', href: answer.all, target: '_blank', rel: 'noopener' },
      [word('allResults'), el('span', { 'class': 'visually-hidden', text: ' ' + word('opensNewTab') }), icon('open')])]));
  };
  Chat.prototype.renderFoundError = function () {
    var self = this, found = this.found;
    found.removeAttribute('aria-busy');
    found.textContent = '';
    this.foundCount = null;
    found.appendChild(note('note-problem', 'alert', word('searchFailed'), word('wordsKept'),
      [el('button', { type: 'button', 'class': 'btn', text: word('tryAgain'), on: { click: function () { self.search(false); } } })], 'alert'));
  };
  // askInstead puts the words in the question box and leaves the search.
  Chat.prototype.askInstead = function (q) {
    this.clearSearch(false);
    if (!this.input) return;
    this.input.value = q;
    this.input.dispatchEvent(new Event('input', { bubbles: true }));
    this.input.focus();
  };
  // header: "Ask Acme AI" while the AI answers; "{name} support" and the expected reply time with a person.
  Chat.prototype.header = function () {
    var person = this.person(), ls = this.ls;
    var name = this.titleName; name.textContent = '';
    if (person) name.textContent = word('teamTitle', { name: this.c.name });
    else Array.prototype.slice.call(this.titleWords.cloneNode(true).childNodes).forEach(function (n) { name.appendChild(n); });
    this.aiTag.hidden = person;
    this.sub.hidden = !person || ls === 'ended';
    this.sub.textContent = ls === 'email' ? word('nobodyFreeShort') : this.minutes ? word('replyIn', { n: num(this.minutes) }) : word('asSoonAs');
    if (this.personTop) { this.personTop.hidden = !!ls; this.personIcon.hidden = !!ls; }
  };
  Chat.prototype.renderChip = function () {
    var self = this; this.chipRow.textContent = '';
    if (!this.article) { this.chipRow.hidden = true; return; }
    this.chipRow.hidden = false;
    this.chipRow.appendChild(el('span', { 'class': 'chip' }, [el('b', { text: word('askingAbout') }), el('span', { text: this.article.title, title: this.article.title }),
      iconBtn('close', word('stopAskingAbout', { title: this.article.title }), function () { self.article = null; self.renderChip(); self.focus(); self.say(word('noLongerAbout')); })]));
  };
  Chat.prototype.placeholder = function () { return this.person() ? word('writeMessage') : this.compact ? word('askQuestion') : word('askQuestionAbout', { name: this.c.name }); };
  Chat.prototype.limit = function () { return this.person() ? LINE_LIMIT : LIMIT; };
  Chat.prototype.buildComposer = function () {
    var self = this, person = this.person(), ls = this.ls; this.foot.textContent = '';
    var inner = el('div', { 'class': 'composer-in' });
    if (ls === 'ended') {
      // The chat ended: only a new one can start here (the thread stays above).
      this.input = null;
      this.startBtn = el('button', { type: 'button', 'class': 'btn btn-primary', on: { click: function () { self.startOver(); } } }, [icon('edit'), word('startNew')]);
      inner.classList.add('composer-end'); inner.appendChild(this.startBtn); this.foot.appendChild(inner);
      return;
    }
    this.waitLine = el('p', { 'class': 'wait-line', hidden: true, role: 'status' });
    inner.appendChild(this.waitLine);
    var id = 'q-' + this.c.surface;
    this.input = el('textarea', { id: id, rows: '1', placeholder: this.placeholder(), 'aria-describedby': id + '-note ' + id + '-count', autocomplete: 'off', enterkeyhint: 'send' });
    this.sendBtn = el('button', { type: 'submit', 'class': 'send', 'aria-label': person ? word('sendMessage') : word('sendQuestion'), disabled: true }, [icon('send')]);
    this.form = el('form', { 'class': 'composer', on: { submit: function (e) { e.preventDefault(); self.submit(); } } },
      [el('label', { 'for': id, 'class': 'visually-hidden', text: person ? word('yourMessage') : word('yourQuestion') }), this.input, this.sendBtn]);
    inner.appendChild(this.form);
    this.count = el('span', { 'class': 'count', id: id + '-count', hidden: true });
    var text = person ? word('liveNote', { name: this.c.name }) : this.compact ? word('noteShort') : word('noteLong', { name: this.c.name });
    // With a person: End chat once there is one to end; with the AI: Talk to a person.
    var action = ls ? el('button', { type: 'button', 'class': 'link end', text: word('endChat'), on: { click: function () { self.confirmEnd(this); } } })
      : person ? null : el('button', { type: 'button', 'class': 'link person', text: this.personLabel(), on: { click: function () { self.talk(); } } });
    inner.appendChild(el('div', { 'class': 'composer-meta' }, [el('p', { id: id + '-note', text: text }), action, this.count]));
    this.foot.appendChild(inner);
    this.input.addEventListener('input', function () { self.onInput(); self.typing(); });
    this.input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); self.submit(); }
    });
    // Warm the AI's cache of the articles as the end user starts: the first answer comes sooner.
    if (!person) this.input.addEventListener('focus', function () { if (!self.warmed) { self.warmed = true; self.api.call('POST', '/prewarm').catch(function () {}); } }, { once: true });
    if (this.locked) { this.input.disabled = true; this.input.placeholder = this.lockText; }
  };
  Chat.prototype.onInput = function () {
    if (!this.input) return;
    var limit = this.limit(), n = this.input.value.length, over = n > limit;
    this.count.hidden = n < limit * 0.9;
    this.count.textContent = num(n) + ' / ' + num(limit);
    this.count.classList.toggle('over', over);
    this.form.classList.toggle('too-long', over);
    this.input.setAttribute('aria-invalid', over ? 'true' : 'false');
    if (!this.waiting) {
      this.waitLine.hidden = !over;
      if (over) { this.waitLine.textContent = ''; this.waitLine.appendChild(icon('alert')); this.waitLine.appendChild(document.createTextNode(word('shorten', { limit: num(limit) }))); }
    }
    this.sendBtn.disabled = !this.input.value.trim() || over || this.busy || !!this.waiting || !!this.locked;
  };
  Chat.prototype.lock = function (text) { this.locked = true; this.lockText = text; if (!this.input) return; this.input.disabled = true; this.input.placeholder = text; this.onInput(); };
  Chat.prototype.unlock = function () { this.locked = false; if (!this.input) return; this.input.disabled = false; this.input.placeholder = this.placeholder(); this.onInput(); };
  Chat.prototype.focus = function () { var n = this.input || this.startBtn; if (n) n.focus(); };
  Chat.prototype.say = function (t) { var l = this.live; setTimeout(function () { l.appendChild(el('p', { text: t })); }, 30); };
  Chat.prototype.hush = function () { this.live.textContent = ''; };
  Chat.prototype.bottom = function () { this.scroll.scrollTop = this.scroll.scrollHeight; };
  Chat.prototype.clear = function () { this.thread.textContent = ''; };

  Chat.prototype.welcome = function () {
    // The visitor may have asked for a person before the chat finished loading: no welcome under it.
    if (this.thread.querySelector('.group, .turn')) return;
    var self = this, ai = this.ai, list = el('ul', { 'class': 'suggest', 'aria-label': word('suggested') });
    if (ai) (this.c.suggestions || []).forEach(function (s) { list.appendChild(el('li', null, [el('button', { type: 'button', text: s, on: { click: function () { self.ask(s); } } })])); });
    // The AI off: a person answers, so nothing here speaks of the AI.
    this.thread.appendChild(el('section', { 'class': 'welcome', 'aria-labelledby': 'w-' + this.c.surface }, [
      el('h2', { id: 'w-' + this.c.surface, text: this.compact && ai ? word('askName', { name: this.c.name }) : word('howCanWeHelp') }),
      ai ? el('p', { 'class': 'who' }, [el('span', { 'class': 'ai-tag', text: word('aiTag') }), word('assistant', { name: this.c.name })]) : null,
      this.c.greeting ? el('p', { 'class': 'greet', text: this.c.greeting }) : null, list.firstChild ? list : null]));
  };

  /* ---------- a turn ---------- */
  Chat.prototype.turnEl = function (q, at) {
    var t = el('article', { 'class': 'turn', 'aria-label': word('questionAndAnswer') });
    t.appendChild(el('p', { 'class': 'q' }, [el('span', { 'class': 'visually-hidden', text: word('youAsked') + ' ' }), q]));
    var a = el('div', { 'class': 'a' }), body = el('div', { 'class': 'a-body' });
    a.appendChild(el('p', { 'class': 'a-meta' }, [el('span', { 'class': 'ai-tag', text: word('aiTag'), title: word('aiTagTitle') }), ' · ' + clock(at)]));
    a.appendChild(body); t.appendChild(a); this.thread.appendChild(t);
    return { t: t, a: a, body: body, q: q, w: new Writer(body), id: null };
  };
  // sources: numbered 1..k in their order; a marker becomes the source's link, one of no source goes.
  // A source with no address is one of the team's help notes: it is named so, and never linked.
  Chat.prototype.finishSources = function (turn, sources) {
    var self = this, nums = {}, list = el('ul', { 'class': 'tabs' });
    sources.forEach(function (s, i) { nums[s.number] = { n: i + 1, s: s }; });
    Array.prototype.slice.call(turn.body.querySelectorAll('.cite-wait')).forEach(function (cite) {
      var hit = nums[cite.getAttribute('data-number')];
      if (!hit) { cite.remove(); return; }
      if (!hit.s.url) { cite.replaceWith(el('span', { 'class': 'cite', 'aria-label': word('sourceOf', { n: hit.n, title: word('helpNotes') }), text: String(hit.n) })); return; }
      cite.replaceWith(el('a', { 'class': 'cite', href: hit.s.url, tabindex: '-1', target: self.c.surface === 'embed' ? '_blank' : null, 'aria-label': word('sourceOf', { n: hit.n, title: hit.s.title }), text: String(hit.n) }));
    });
    if (!sources.length) return;
    sources.forEach(function (s, i) {
      if (!s.url) {
        list.appendChild(el('li', null, [el('span', { 'class': 'tab' }, [el('span', { 'class': 'cite', 'aria-hidden': 'true', text: String(i + 1) }),
          el('span', { 'class': 'tab-title', text: word('helpNotes') })])]));
        return;
      }
      list.appendChild(el('li', null, [el('a', { 'class': 'tab', href: s.url, title: s.title, target: self.c.surface === 'embed' ? '_blank' : null }, [
        el('span', { 'class': 'cite', 'aria-hidden': 'true', text: String(i + 1) }), el('span', { 'class': 'tab-folder', text: s.folder }), el('span', { 'class': 'tab-title', text: s.title })])]));
    });
    turn.a.appendChild(el('div', { 'class': 'sources' }, [el('h3', { 'class': 'sources-label', text: word('learnMore') }), list]));
  };
  // older: only the last answer asks "Did this answer your question?" and offers a person; the ones
  // before keep Copy and the thanks they got.
  Chat.prototype.older = function () {
    Array.prototype.forEach.call(this.thread.querySelectorAll('.check .ask, .a > .person-cta'), function (n) { n.remove(); });
  };
  // check ends an answer: Did this answer your question? Yes / No (Yes thanks, No hands it to a person), Copy.
  Chat.prototype.check = function (turn, feedback, person) {
    var self = this, done = el('span', { 'class': 'done', role: 'status' }), row = el('div', { 'class': 'check' });
    function thanks() {
      Array.prototype.forEach.call(row.querySelectorAll('.ask'), function (n) { n.remove(); });
      var line = el('p', { 'class': 'check-done', tabindex: '-1', role: 'status' }, [icon('check'), word('thanks')]);
      row.parentNode.insertBefore(line, row); return line;
    }
    function rate(rating) {
      return function () {
        self.api.call('PUT', '/turns/' + encodeURIComponent(turn.id) + '/feedback', { rating: rating }).catch(function () {});
        var line = thanks();
        if (rating === 'helpful') line.focus(); else self.talk(true);
      };
    }
    var copy = iconBtn('copy', word('copyAnswer'), function () { try { navigator.clipboard.writeText(turn.w.plain()); } catch (e) {} done.textContent = word('copied'); setTimeout(function () { done.textContent = ''; }, 2000); });
    turn.a.appendChild(row);
    if (turn.id && !feedback && !this.ls) {
      var id = 'c-' + turn.id;
      row.setAttribute('role', 'group'); row.setAttribute('aria-labelledby', id);
      row.appendChild(el('p', { 'class': 'ask', id: id, text: word('didThisAnswer') }));
      row.appendChild(el('button', { type: 'button', 'class': 'btn ask', text: word('yes'), on: { click: rate('helpful') } }));
      row.appendChild(el('button', { type: 'button', 'class': 'btn ask', text: word('no'), on: { click: rate('not_helpful') } }));
    } else if (feedback) thanks();
    row.appendChild(copy); row.appendChild(done);
    if (person && !this.ls) turn.a.appendChild(this.personBtn('person-cta'));
  };
  Chat.prototype.personLabel = function () { return this.handed ? word('messageAgain') : word('talkToPerson'); };
  Chat.prototype.personBtn = function (kind) { var self = this; return el('button', { type: 'button', 'class': 'btn' + (kind ? ' ' + kind : ''), on: { click: function () { self.talk(); } } }, [icon('person'), this.personLabel()]); };
  // The end of an answer, streamed or read back.
  Chat.prototype.outcome = function (turn, status, sources, redacted, feedback) {
    var self = this;
    this.older();
    if (status === 'over_limit') {
      var list = el('ul', { 'class': 'index' });
      sources = sources.filter(function (s) { return s.url; });
      sources.forEach(function (s) { list.appendChild(el('li', null, [el('a', { href: s.url, target: self.c.surface === 'embed' ? '_blank' : null }, [s.title, el('small', { text: s.folder })])])); });
      var paused = note('', 'pause', word('paused'), sources.length ? word('pausedMatches') : word('stillRead'), null);
      if (sources.length) paused.appendChild(list);
      paused.appendChild(el('div', { 'class': 'note-actions' }, [self.personBtn('person-cta btn-primary')]));
      turn.a.appendChild(paused);
      return;
    }
    this.finishSources(turn, sources);
    // No article covers it: a person is the answer's main action, with no Yes / No to ask.
    if (status === 'no_source') {
      turn.a.appendChild(note('note-inline', 'search', word('notInArticles'), redacted ? word('teamContacts') : '', this.ls ? null : [self.personBtn('person-cta btn-primary')]));
      return;
    }
    if (redacted) turn.a.appendChild(note('note-inline', 'search', word('contactsMissing'), word('teamContacts'), null));
    this.check(turn, feedback, true);
  };
  Chat.prototype.failed = function (turn) {
    var self = this;
    turn.a.appendChild(note('note-problem', 'alert', word('wentWrong'), word('didNotFinish'), [
      el('button', { type: 'button', 'class': 'btn btn-primary', text: word('tryAgain'), on: { click: function () { this.closest('.note').remove(); self.ask(turn.q); } } }), self.personBtn()], 'alert'));
    this.busy = false; this.onInput(); this.bottom();
  };

  // ask sends a question and draws the answer as its events arrive (NDJSON).
  Chat.prototype.ask = function (q) {
    var self = this;
    if (this.busy || this.locked || !q) return;
    var welcome = this.thread.querySelector('.welcome'); if (welcome) welcome.hidden = true;
    var turn = this.turnEl(q);
    var dots = el('div', { 'class': 'typing', role: 'img', 'aria-label': word('onItsWay') }, [el('i'), el('i'), el('i')]);
    turn.a.appendChild(dots);
    this.busy = true; this.input.value = ''; this.onInput(); this.bottom();
    this.hush(); this.say(word('onItsWay'));
    var body = { question: q, surface: this.c.surface === 'article' ? 'article' : this.c.surface === 'embed' ? 'widget' : 'help_center' };
    if (this.article) body.viewing_article_number = this.article.number;
    var sources = [], ended = false, unsaid = '';
    // Not sent: the question goes back in the box, and a new chat shows its welcome again.
    function back(problem) {
      turn.t.remove(); self.busy = false; self.input.value = q; self.onInput();
      var old = self.thread.querySelector('.note-sent-back'); if (old) old.remove();
      problem.classList.add('note-sent-back');
      if (welcome && !self.thread.querySelector('.turn')) welcome.hidden = false;
      self.thread.appendChild(problem); self.bottom();
    }
    this.api.call('POST', '/turns', body).then(function (response) {
      if (response.status === 404) { turn.t.remove(); self.busy = false; return self.unavailable(); }
      if (response.status === 429) { back(note('', 'clock', word('tooMany'), word('notSent'), null, 'status')); return self.wait(response.headers.get('Retry-After')); }
      // 409: the chat is full, or a person of the team answers it live now (the line goes to them).
      if (response.status === 409) return code(response).then(function (why) { turn.t.remove(); self.busy = false; if (why !== 'live_chat') return self.chatFull(); self.resumeLive().then(function () { if (self.ls) self.send(q); }); });
      if (!response.ok || !response.body) return back(note('note-problem', 'alert', word('couldNotSend'), word('checkConnection'), null, 'alert'));
      var reader = response.body.getReader(), decoder = new TextDecoder(), buffer = '';
      function handle(event) {
        if (event.type === 'turn') { turn.id = event.turn_id; return; }
        if (event.type === 'delta') {
          if (dots.parentNode) dots.remove();
          turn.w.add(event.text, true);
          var last = turn.body.lastElementChild; Array.prototype.forEach.call(turn.body.querySelectorAll('.caret'), function (n) { n.classList.remove('caret'); }); if (last) last.classList.add('caret');
          unsaid += event.text; if (whole(unsaid)) { self.say(spoken(unsaid)); unsaid = ''; }
          self.bottom(); return;
        }
        if (event.type === 'sources') { sources = event.sources || []; return; }
        if (event.type === 'done' || event.type === 'error') {
          ended = true; if (dots.parentNode) dots.remove();
          if (unsaid.trim()) { self.say(spoken(unsaid)); unsaid = ''; }
          Array.prototype.forEach.call(turn.body.querySelectorAll('.caret'), function (n) { n.classList.remove('caret'); });
          if (event.type === 'error') return self.failed(turn);
          linkify(turn.body, event.links_allowed);
          self.outcome(turn, event.status, sources, event.redacted);
          self.busy = false; self.onInput(); self.bottom();
          self.say(event.status === 'answered' ? (sources.length === 1 ? word('readyOne') : word('readyN', { n: sources.length })) : event.status === 'over_limit' ? word('pausedShort') : word('readyNotFound'));
        }
      }
      function pump() {
        return reader.read().then(function (part) {
          if (part.done) { if (!ended) throw new Error('cut'); return; }
          buffer += decoder.decode(part.value, { stream: true });
          var lines = buffer.split('\n'); buffer = lines.pop();
          lines.forEach(function (line) { if (line.trim()) handle(JSON.parse(line)); });
          return pump();
        });
      }
      return pump().catch(function () { if (!ended) self.reconnect(turn, dots); });
    }, function () { back(note('note-problem', 'alert', word('couldNotSend'), word('checkConnection'), null, 'alert')); });
  };
  // reconnect reads the stored answer back every 2 s for a minute once a stream breaks.
  Chat.prototype.reconnect = function (turn, dots) {
    var self = this, started = Date.now();
    if (dots && dots.parentNode) dots.remove();
    var line = el('p', { 'class': 'status-line', role: 'status' }, [el('span', { 'class': 'spin', 'aria-hidden': 'true' }), word('reconnecting')]);
    turn.a.appendChild(line); this.bottom();
    function poll() {
      if (!turn.id || Date.now() - started > POLL_FOR) { line.remove(); return self.failed(turn); }
      self.api.call('GET', '/turns/' + encodeURIComponent(turn.id)).then(function (response) {
        if (!response.ok) throw new Error('not yet');
        return response.json();
      }).then(function (stored) {
        if (stored.status === 'streaming') return setTimeout(poll, POLL_EVERY);
        line.remove(); turn.body.textContent = ''; turn.w = new Writer(turn.body);
        self.drawStored(turn, stored); self.busy = false; self.onInput(); self.say(word('reconnected'));
      }).catch(function () { setTimeout(poll, POLL_EVERY); });
    }
    setTimeout(poll, POLL_EVERY);
  };
  Chat.prototype.drawStored = function (turn, stored) {
    turn.id = stored.id;
    turn.a.querySelector('.a-meta').lastChild.textContent = ' · ' + clock(stored.created_at);
    if (stored.status === 'failed') { if (stored.answer) turn.w.add(stored.answer, false); return this.failed(turn); }
    if (stored.answer) turn.w.add(stored.answer, false);
    this.outcome(turn, stored.status, stored.sources || [], stored.redacted, stored.feedback);
  };
  Chat.prototype.submit = function () {
    var q = this.input.value.trim();
    if (!q || q.length > this.limit() || this.busy || this.waiting || this.locked || this.busyTalk) return;
    if (!this.person()) return this.ask(q);
    this.input.value = ''; this.onInput();
    // With the AI off, the first line is the hand-off itself; the next ones go to the person.
    if (this.ls) this.send(q); else this.handOff({ note: q }, this.mine(q, true));
  };

  /* ---------- states ---------- */
  Chat.prototype.wait = function (retryAfter) {
    var self = this, left = Math.max(1, parseInt(retryAfter, 10) || 60);
    this.waiting = true; this.waitLine.hidden = false;
    function tick() {
      self.waitLine.textContent = ''; self.waitLine.appendChild(icon('clock'));
      self.waitLine.appendChild(document.createTextNode(word('askAgainIn', { time: Math.floor(left / 60) + ':' + String(left % 60).padStart(2, '0') })));
      if (left-- <= 0) { self.waiting = false; self.waitLine.hidden = true; self.onInput(); self.say(word('askAgain')); return; }
      setTimeout(tick, 1000);
    }
    tick(); this.onInput();
  };
  Chat.prototype.unavailable = function () {
    this.thread.appendChild(note('note-problem', 'pause', word('unavailable'), word('stillRead'),
      [el('a', { 'class': 'btn', href: this.c.home, text: word('goToHelpCenter') })], 'alert'));
    this.lock(word('unavailable'));
  };
  Chat.prototype.chatFull = function () {
    var self = this;
    this.thread.appendChild(note('', 'info', word('chatLong'), word('startNewToKeep'),
      [el('button', { type: 'button', 'class': 'btn btn-primary', on: { click: function () { self.confirmNew(this); } } }, [icon('edit'), word('newChat')])], 'status'));
    this.lock(word('startNewToKeep'));
  };
  Chat.prototype.history = function (turns) {
    var self = this;
    turns.forEach(function (stored) { var turn = self.turnEl(stored.question || ''); self.drawStored(turn, stored); });
  };
  // resume: a chat idle more than a day shows nothing of itself until the end user chooses Continue.
  Chat.prototype.resume = function (session) {
    var self = this, n = session.turns.length, days = Math.max(1, Math.round(session.idle_hours / 24));
    var ghost = el('div', { 'class': 'ghost', 'aria-hidden': 'true' }, [el('i'), el('i'), el('i'), el('i')]);
    this.thread.appendChild(el('section', { 'class': 'resume', 'aria-labelledby': 'resume-' + this.c.surface }, [
      el('h2', { id: 'resume-' + this.c.surface, text: word('continueTitle') }),
      el('p', { text: word('resume', { questions: n === 1 ? word('questionsOne') : word('questionsN', { n: n }), active: days === 1 ? word('activeOne') : word('activeN', { n: days }) }) }), ghost,
      el('div', { 'class': 'resume-actions' }, [
        el('button', { type: 'button', 'class': 'btn btn-primary', text: word('continue'), on: { click: function () { self.clear(); self.unlock(); self.history(session.turns); self.bottom(); self.focus(); self.say(word('previousOpened')); } } }),
        el('button', { type: 'button', 'class': 'btn', text: word('newChat'), on: { click: function () { self.startOver(); } } })])]));
    this.lock(word('chooseFirst'));
  };
  Chat.prototype.load = function () {
    var self = this;
    return this.api.call('GET', '/session').then(function (response) {
      if (response.status === 404) return self.unavailable();
      if (response.status !== 200) return self.welcome();
      return response.json().then(function (session) {
        if (!session.turns.length) return self.welcome();
        if (session.idle_hours >= 24) return self.resume(session);
        self.history(session.turns); requestAnimationFrame(function () { self.bottom(); });
      });
    }).catch(function () { self.welcome(); }).then(function () { return self.resumeLive(); });
  };
  // resumeLive picks up this browser's live chat (a reload, the next page of the site): its lines, then on.
  Chat.prototype.resumeLive = function () {
    var self = this;
    if (!this.liveOn || this.ls || this.locked) return Promise.resolve();
    return this.api.call('GET', '/live').then(function (response) {
      if (response.status !== 200) return self.tell({ cd: 'live', on: false });
      return response.json().then(function (d) {
        if (d.state === 'ended') return self.tell({ cd: 'live', on: false });
        var welcome = self.thread.querySelector('.welcome'); if (welcome) welcome.remove();
        self.handed = true; self.ls = d.state; self.apply(d, true); self.startLive(d.state); self.teamAt && self.seeable() && self.looked();
        // A visitor back without an email can still give one, so a reply after they leave reaches them.
        if (!self.email && !self.card) { self.botLine(word('leaveEmail')); self.emailCard(false); }
        self.bottom();
      });
    }).catch(function () {});
  };
  Chat.prototype.startOver = function () {
    var self = this;
    var live = !!this.ls;
    this.reset();
    this.api.call('POST', '/session/end').catch(function () {}).then(function () {
      self.clear(); self.handed = false; self.waiting = false; self.busy = false; self.locked = false;
      self.header(); self.buildComposer(); self.welcome(); self.focus(); self.say(word('newStarted'));
      if (live) self.tell({ cd: 'live', on: false });
    });
  };
  // confirm asks once before a step that clears or ends the chat.
  Chat.prototype.confirm = function (opener, title, text, ok, then) {
    var self = this;
    var d = el('dialog', { 'class': 'confirm', 'aria-labelledby': 'cn-t', 'aria-describedby': 'cn-d' }, [
      el('h2', { id: 'cn-t', text: title }), el('p', { id: 'cn-d', text: text }),
      el('div', { 'class': 'handoff-actions' }, [el('button', { type: 'button', 'class': 'btn', text: word('cancel'), on: { click: function () { d.close(); } } }),
        el('button', { type: 'button', 'class': 'btn btn-primary', text: ok, on: { click: function () { d.close(); then(); } } })])]);
    d.addEventListener('close', function () { d.remove(); if (document.contains(opener) && !self.root.contains(document.activeElement)) opener.focus(); });
    this.root.appendChild(d); d.showModal();
    d.querySelector('.btn').focus();
  };
  Chat.prototype.confirmNew = function (opener) {
    var self = this;
    this.confirm(opener, word('startNewTitle'), word('clearedHere'), word('startNew'), function () { self.startOver(); });
  };
  // openFull moves the chat from a site's frame to the help center's own chat page, in a new tab.
  Chat.prototype.openFull = function () {
    var self = this;
    this.api.call('POST', '/transfer', {}).then(function (response) { return response.ok ? response.json() : { url: self.c.page }; })
      .catch(function () { return { url: self.c.page }; }).then(function (to) {
        window.open(to.url, '_blank', 'noopener');
        // The chat moves to the new tab: this frame starts over.
        if (/[?&]t=/.test(to.url)) {
          self.clear(); self.welcome();
          self.thread.appendChild(note('', 'info', word('continuesInTab'), '', null, 'status'));
        }
      });
  };

  /* ---------- Talk to a person, in the thread ---------- */
  // talk: the visitor asks for a person (fromNo: after No on an answer, which already said so).
  Chat.prototype.talk = function (fromNo) {
    if (this.ls) return this.focus();
    // The card is already in the thread: its first field, not a second card.
    if (this.card) return this.card.querySelector('input').focus();
    if (this.busyTalk) return;
    if (fromNo !== true) this.mine(this.personLabel());
    if (!this.liveOn) return this.replyCard();
    this.handOff({});
  };
  // mine draws one of the visitor's own lines; with sending, it says so under it until the server has it.
  Chat.prototype.mine = function (text, sending) {
    var welcome = this.thread.querySelector('.welcome'); if (welcome) welcome.remove();
    var g = this.group('me'), q = el('p', { 'class': 'q', text: text });
    g.appendChild(q);
    if (this.typer) this.thread.appendChild(this.typer);
    this.bottom();
    if (!sending) return { g: g, q: q };
    var line = { g: g, q: q, text: text, id: null, meta: el('p', { 'class': 'q-meta', text: word('sending') }) };
    g.appendChild(line.meta); this.pending.push(line);
    return line;
  };
  Chat.prototype.botLine = function (text, kids) { var p = el('p', { 'class': 'bot' }, [text].concat(kids || [])); this.thread.appendChild(p); this.bottom(); return p; };
  // handOff sends the chat to the team without an email (a live channel): who is around decides what follows.
  Chat.prototype.handOff = function (body, line) {
    var self = this;
    if (this.article) body.article_number = this.article.number;
    this.busyTalk = true;
    return this.api.call('POST', '/handoff', body).then(function (response) {
      self.busyTalk = false;
      if (response.status === 422) { if (line) self.unsend(line); return self.replyCard(body.note); }
      if (response.status === 201) return response.json().then(function (sent) {
        self.handed = true; if (line) self.sent(line);
        if (!sent.live) return self.replyCard(body.note);
        self.startLive(sent.live);
        if (sent.live === 'waiting') { self.botLine(word('connecting', { name: self.c.name })); self.emailCard(false); self.say(word('connecting', { name: self.c.name })); }
        else { self.nobodyFree(); self.say(word('nobodyFree')); }
      });
      throw new Error('not sent');
    }).catch(function () {
      self.busyTalk = false;
      if (line) return self.notSent(line, function () { self.unsend(line); self.handOff(body, self.mine(line.text, true)); });
      self.thread.appendChild(note('note-problem', 'alert', word('couldNotSend'), word('checkConnection'), [self.personBtn()], 'alert')); self.bottom();
    });
  };
  Chat.prototype.nobodyFree = function () {
    this.botLine(word('nobodyFree')); this.emailCard(true);
    var meanwhile = this.botLine(word('meanwhile') + ' ', [el('a', { 'class': 'link', href: this.c.search || this.c.home, target: this.c.surface === 'embed' ? '_blank' : null, text: word('searchArticles') })]);
    meanwhile.classList.add('meanwhile');
  };
  // replyCard is the hand-off of a channel that does not answer live: an email to reply to, in the thread.
  Chat.prototype.replyCard = function (noteText) {
    var self = this, id = 'h-' + this.c.surface;
    if (this.card) this.card.remove();
    var email = el('input', { id: id + '-email', type: 'email', autocomplete: 'email', inputmode: 'email', required: true, maxlength: '254', 'aria-describedby': id + '-email-err' });
    var name = el('input', { id: id + '-name', type: 'text', autocomplete: 'name', maxlength: '120' });
    // A second hand-off of this page keeps what was typed the first time (in memory only).
    email.value = this.sentEmail || ''; name.value = this.sentName || '';
    var text = el('textarea', { id: id + '-note', rows: '3', maxlength: '2000', 'aria-describedby': id + '-note-hint' });
    if (noteText) text.value = noteText;
    var hint = el('p', { 'class': 'field-hint', id: id + '-note-hint', text: num(text.value.length) + ' / ' + num(2000) });
    text.addEventListener('input', function () { hint.textContent = num(text.value.length) + ' / ' + num(2000); });
    var f = this.form4([el('div', { 'class': 'field' }, [el('label', { 'for': email.id, text: word('email') }), email]),
      el('div', { 'class': 'field' }, [el('label', { 'for': name.id }, [word('name') + ' ', el('span', { text: word('optional') })]), name]),
      el('div', { 'class': 'field' }, [el('label', { 'for': text.id }, [word('anythingToAdd') + ' ', el('span', { text: word('optional') })]), text, hint])],
    word('replyWhere'), email, word('sendTo', { name: this.c.name }), true, function (address) {
      return self.api.call('POST', '/handoff', { email: address, name: name.value.trim() || undefined, note: text.value.trim() || undefined, article_number: self.article ? self.article.number : undefined }).then(function (response) {
        if (response.status !== 201) return response;
        return response.json().then(function (sent) {
          self.sentEmail = address; self.sentName = name.value.trim(); self.card.remove(); self.card = null; self.handedOff(sent);
          if (sent.live) { self.email = address; self.startLive(sent.live); }
        });
      });
    });
    f.actions.className = 'handoff-actions';
    f.form.appendChild(f.actions);
  };
  // emailCard asks where to reply if the visitor leaves: one field, optional while someone may answer here.
  Chat.prototype.emailCard = function (required, value) {
    var self = this, id = 'e-' + this.c.surface;
    if (this.card) this.card.remove();
    var email = el('input', { id: id, type: 'email', autocomplete: 'email', inputmode: 'email', required: required, maxlength: '254', placeholder: 'name@example.com', 'aria-describedby': id + '-hint ' + id + '-err' });
    email.value = value || '';
    var f = this.form4([el('div', { 'class': 'field' }, [el('label', { 'for': id }, required ? [word('email')] : [word('email') + ' ', el('span', { text: word('optional') })])])],
      word('reachYou'), email, word('send'), required, function (address) {
        return self.api.call('POST', '/live/email', { email: address }).then(function (response) {
          // email_set: the contact has an address already, which only the team changes; the card says so and keeps it.
          if (response.status === 409) return response.json().then(function (b) { var e = (b && b.error) || {}; if (e.code === 'email_set') return { problem: e.message }; self.end(); }, function () { self.end(); });
          if (response.status !== 200) return response;
          return response.json().then(function (saved) { self.email = saved.email || address; self.willEmail(); self.focus(); });
        });
      });
    var field = f.form.querySelector('.field');
    f.actions.className = 'row'; f.actions.insertBefore(email, f.actions.firstChild);
    field.appendChild(f.actions); field.appendChild(el('p', { 'class': 'field-hint', id: id + '-hint', text: word('onlyToReply') })); field.appendChild(f.err);
  };
  // willEmail folds the card into one line that says where the reply goes, with Change.
  Chat.prototype.willEmail = function () {
    var self = this, line = el('p', { 'class': 'bot' }, [word('willEmail', { email: this.email }) + ' ',
      el('button', { type: 'button', 'class': 'link', text: word('change'), on: { click: function () { line.remove(); self.emailCard(self.ls === 'email', self.email); self.card.querySelector('input').focus(); } } })]);
    if (this.card) { this.card.replaceWith(line); this.card = null; } else this.thread.appendChild(line);
    this.bottom();
  };
  // form4 is a card in the thread: a title, fields, an email checked before it is sent, one button.
  Chat.prototype.form4 = function (fields, title, email, label, required, send) {
    var self = this, tid = email.id + '-t';
    var err = el('p', { 'class': 'field-error', id: email.id + '-err', hidden: true });
    var formErr = el('div', { 'class': 'form-error', role: 'alert', hidden: true });
    var btn = el('button', { type: 'submit', 'class': 'btn btn-primary', text: label });
    function fieldError(message) { err.hidden = false; err.textContent = ''; err.appendChild(icon('alert')); err.appendChild(document.createTextNode(message)); email.setAttribute('aria-invalid', 'true'); email.focus(); }
    function formError(message) { formErr.hidden = false; formErr.textContent = ''; formErr.appendChild(icon('alert')); formErr.appendChild(document.createTextNode(message)); }
    var form = el('form', { 'class': 'handoff handoff-inline', novalidate: true, 'aria-labelledby': tid, on: { submit: function (e) {
      e.preventDefault();
      var address = email.value.trim();
      if (!address && !required) return;
      if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(address)) return fieldError(word('emailInvalid'));
      err.hidden = true; email.setAttribute('aria-invalid', 'false'); formErr.hidden = true;
      btn.disabled = true; btn.textContent = word('sending');
      send(address).then(function (response) {
        btn.disabled = false; btn.textContent = label;
        if (!response) return;
        if (response.problem) return formError(response.problem);
        if (response.status === 422) return fieldError(word('emailInvalid'));
        if (response.status === 429) return formError(word('tooManyRequests'));
        formError(word('couldNotSendLater'));
      }, function () { btn.disabled = false; btn.textContent = label; formError(word('couldNotSendConnection')); });
    } } }, [el('h2', { id: tid, text: title }), formErr].concat(fields));
    if (fields.length > 1) fields[0].appendChild(err);
    this.card = form; this.thread.appendChild(form); this.bottom();
    // A card the visitor must fill takes the focus; an optional one leaves it in the composer.
    if (required) setTimeout(function () { email.focus(); });
    return { form: form, actions: el('div', null, [btn]), err: err };
  };
  // handedOff: the email hand-off went, with a reference to quote.
  Chat.prototype.handedOff = function (sent) {
    this.handed = true; this.buildComposer(); this.onInput();
    var label = this.root.querySelector('.top-actions .p-label'); if (label) label.textContent = this.personLabel();
    var message = this.c.trial ? word('sentHas', { name: this.c.name }) : word('sentReply', { name: this.c.name });
    var ref = word('reference').split('{ref}');
    this.thread.appendChild(el('div', { 'class': 'note note-ok', role: 'status' }, [icon('check'), el('p', null, [el('strong', { text: message }), ' ',
      el('span', { 'class': 'more' }, [ref[0], el('span', { 'class': 'ref', text: '#' + sent.reference }), ref[1] || ''])])]));
    this.bottom(); this.focus();
  };

  /* ---------- the live chat: a person answers here ---------- */
  Chat.prototype.startLive = function (state) {
    var first = !this.polling;
    this.ls = state; this.older();
    Array.prototype.forEach.call(this.thread.querySelectorAll('.check .ask, .person-cta'), function (n) { n.remove(); });
    this.header(); this.buildComposer(); this.onInput();
    if (first) { this.tell({ cd: 'live', on: true }); this.poll(); }
  };
  // seeable: the visitor can see this chat now (its tab shows, and the panel or box around it is open).
  Chat.prototype.seeable = function () {
    if (document.visibilityState === 'hidden') return false;
    var s = this.c.surface;
    return s === 'page' || (s === 'article' ? this.host.classList.contains('open') : !!this.shown);
  };
  // poll holds one GET /chat/live at a time: what the team wrote, their typing and the state come back.
  Chat.prototype.poll = function () {
    var self = this;
    if (this.polling) return;
    this.polling = true;
    var backoff = 0;
    function again(ms) { self.timer = setTimeout(step, Math.max(250, ms)); }
    function step() {
      if (!self.ls || self.ls === 'ended') { self.polling = false; return; }
      var ctl = self.ctl = new AbortController();
      self.api.call('GET', '/live', undefined, self.query(true), ctl.signal).then(function (response) {
        if (ctl !== self.ctl) return;
        if (response.status === 200) return response.json().then(function (d) { backoff = 0; self.apply(d); again(d.retry_ms); });
        if (response.status === 204 || response.status === 404) { self.polling = false; return self.leave(); }
        if (response.status === 429 || response.status === 503) return again(retryMs(response, 5000));
        throw new Error('poll');
      }).catch(function () {
        if (ctl !== self.ctl) return;
        backoff = Math.min(30000, backoff ? backoff * 2 : 1000); again(backoff);
      });
    }
    step();
  };
  Chat.prototype.query = function (wait) {
    var q = { since: this.cursor, wait: wait ? '1' : null };
    if (this.teamAt && this.seeable()) { q.seen = this.teamAt; this.seenAt = this.teamAt; }
    return q;
  };
  // looked: the chat became visible; what it shows counts as seen at once (one quick GET, not a second wait).
  Chat.prototype.looked = function () {
    var self = this;
    if (!this.seeable()) return;
    if (this.unread) { this.unread = 0; this.badge(); }
    if (!this.ls || this.ls === 'ended' || !this.teamAt || this.teamAt === this.seenAt) return;
    this.api.call('GET', '/live', undefined, this.query(false)).then(function (response) {
      if (response.status === 200) return response.json().then(function (d) { self.apply(d); });
    }).catch(function () {});
  };
  Chat.prototype.badge = function () {
    var n = this.unread, who = this.lastName || this.c.name;
    this.tell({ cd: 'unread', n: n, label: n ? (n === 1 ? word('newMessage') : word('newMessages', { n: num(n) })) : '', say: n ? word('newMessageFrom', { name: who }) : '' });
  };
  // apply draws what changed since the last answer of GET /chat/live.
  Chat.prototype.apply = function (d, quiet) {
    var self = this, was = this.ls, seen = this.seeable(), added = 0;
    if (d.cursor) this.cursor = d.cursor;
    if (d.reply_minutes !== undefined) this.minutes = d.reply_minutes;
    if (d.email) this.email = d.email;
    this.typingOff();
    (d.messages || []).forEach(function (m) {
      if (self.ids[m.id]) return;
      self.ids[m.id] = true;
      if (m.from === 'visitor') {
        // The visitor's own line may come back before its POST answered.
        for (var i = 0; i < self.pending.length; i++) if (!self.pending[i].id && self.pending[i].text === m.text) { self.sent(self.pending[i], m.id); return; }
        return self.line(m);
      }
      var who = m.author_name || (d.agent && d.agent.name) || self.c.name;
      if (!self.joined) self.join(who);
      self.line(m, who); self.lastName = who; self.teamLineAt = Date.now();
      if (!self.teamAt || m.at > self.teamAt) self.teamAt = m.at;
      if (!quiet) { self.say(who + ': ' + m.text); if (!seen) added++; }
    });
    if (d.agent && d.state === 'live' && !this.joined) this.join(d.agent.name);
    if (d.state && d.state !== was) {
      this.ls = d.state;
      if (d.state === 'ended') return this.end(true);
      if (d.state === 'email' && was === 'waiting' && !quiet) {
        if (this.email) this.botLine(word('nobodyYet', { email: this.email }));
        else { this.botLine(word('leaveEmail')); this.emailCard(false); }
      }
    }
    this.header();
    // The server says typing for a few seconds after the person's last keystroke: their reply that just came ends it.
    if (d.agent_typing && this.ls !== 'ended' && Date.now() - (this.teamLineAt || 0) > TYPED_MS) this.typingOn((d.agent && d.agent.name) || this.lastName || this.c.name);
    if (added) { this.unread += added; this.badge(); }
    else if (seen && this.unread) { this.unread = 0; this.badge(); }
    if (added || d.agent_typing) this.bottom();
  };
  Chat.prototype.join = function (who) {
    this.joined = true;
    this.thread.appendChild(el('p', { 'class': 'event-line', text: word('joined', { name: who }) }));
    this.say(word('joined', { name: who }));
  };
  // group is the run of lines a line joins: the same side (and person), within a minute.
  Chat.prototype.group = function (side, who, at) {
    var last = this.thread.lastElementChild, t = at ? Date.parse(at) : Date.now();
    if (last && last.classList.contains('group') && last.getAttribute('data-side') === side && (side === 'me' || last.getAttribute('data-who') === who) && t - Number(last.getAttribute('data-at')) < GROUP_MS) {
      last.setAttribute('data-at', t); return last;
    }
    var g = el('div', { 'class': 'group' + (side === 'me' ? ' me' : ''), 'data-side': side, 'data-who': who || null, 'data-at': t });
    if (side === 'team') g.appendChild(el('p', { 'class': 'p-who', text: who }));
    this.thread.appendChild(g);
    return g;
  };
  Chat.prototype.line = function (m, who) {
    if (m.from === 'visitor') { this.group('me', null, m.at).appendChild(el('p', { 'class': 'q', text: m.text })); return; }
    var g = this.group('team', who, m.at);
    g.appendChild(el('p', { 'class': 'p', text: m.text }));
    if (m.delivered_by_email) g.appendChild(el('p', { 'class': 'also', text: word('alsoEmailed') }));
  };
  Chat.prototype.typingOn = function (who) {
    var dots = el('span', { 'class': 'typing' }, [el('i'), el('i'), el('i')]);
    this.typer = el('div', { 'class': 'group typer' }, [el('p', { 'class': 'p', role: 'img', 'aria-label': word('isTyping', { name: who }) }, [dots])]);
    this.thread.appendChild(this.typer);
    if (!this.typed) this.say(word('isTyping', { name: who }));
    this.typed = true;
  };
  Chat.prototype.typingOff = function () { if (this.typer) { this.typer.remove(); this.typer = null; } };
  // typing tells the team the visitor is writing, at most once in 2 seconds.
  Chat.prototype.typing = function () {
    if (!this.ls || this.ls === 'ended' || !this.input.value.trim() || Date.now() - (this.typedAt || 0) < 2000) return;
    this.typedAt = Date.now();
    this.api.call('POST', '/live/typing', {}).catch(function () {});
  };
  // send writes one of the visitor's lines: it shows at once, "Sending…" until the server has it.
  Chat.prototype.send = function (text, press, line) {
    var self = this;
    line = line || this.mine(text, true);
    press = press || Math.random().toString(36).slice(2) + Date.now().toString(36);
    this.api.call('POST', '/live/messages', { text: text, press: press }).then(function (response) {
      if (response.status === 201) return response.json().then(function (m) { self.ids[m.id] = true; self.sent(line, m.id); });
      if (response.status === 409) { self.unsend(line); self.input && (self.input.value = text); return self.end(); }
      throw new Error('not sent');
    }).catch(function () { self.notSent(line, function () { line.meta.textContent = word('sending'); line.meta.className = 'q-meta'; line.meta.removeAttribute('role'); self.send(text, press, line); }); });
  };
  Chat.prototype.sent = function (line, id) { line.id = id || true; if (line.meta) line.meta.remove(); };
  Chat.prototype.unsend = function (line) { line.q.remove(); if (line.meta) line.meta.remove(); this.pending = this.pending.filter(function (p) { return p !== line; }); };
  Chat.prototype.notSent = function (line, retry) {
    line.meta.textContent = ''; line.meta.className = 'q-meta q-error'; line.meta.setAttribute('role', 'alert');
    line.meta.appendChild(icon('alert'));
    line.meta.appendChild(document.createTextNode(word('notSentShort') + ' '));
    line.meta.appendChild(el('button', { type: 'button', 'class': 'link', text: word('tryAgain'), on: { click: retry } }));
  };
  // leave: the server has no live chat for this browser (it ended long ago): back to where it was.
  Chat.prototype.leave = function () {
    this.ls = null; this.typingOff(); this.tell({ cd: 'live', on: false }); this.header(); this.buildComposer(); this.onInput();
  };
  // end: the chat ended (here, by the team, or the server says there is none to write to).
  Chat.prototype.end = function () {
    if (this.ctl) this.ctl.abort();
    clearTimeout(this.timer);
    this.ctl = null; this.polling = false; this.typingOff();
    var had = this.ls === 'ended' && this.thread.querySelector('.event-line.ended');
    this.ls = 'ended';
    if (this.card) { this.card.remove(); this.card = null; }
    if (!had) {
      this.thread.appendChild(el('p', { 'class': 'event-line ended', text: word('ended') }));
      if (this.email) this.botLine(word('repliesByEmail', { email: this.email }));
      this.say(word('ended'));
    }
    this.header(); this.buildComposer(); this.bottom();
    this.tell({ cd: 'live', on: false });
    if (this.root.contains(document.activeElement) || document.activeElement === document.body) this.focus();
  };
  Chat.prototype.confirmEnd = function (opener) {
    var self = this;
    this.confirm(opener, word('endTitle'), this.email ? word('endBody') : word('endBodyNoEmail'), word('endChat'), function () {
      self.api.call('POST', '/session/end').catch(function () {}).then(function () { self.end(); self.focus(); });
    });
  };

  /* ---------- where it runs ---------- */
  function config(node) { try { return JSON.parse(node.getAttribute('data-config') || '{}'); } catch (e) { return {}; } }

  var page = document.getElementById('chat');
  if (page) {
    var c = config(page);
    W = c.text || {};
    var chat;
    if (c.surface === 'embed') {
      // The site's frame talks only to the page around it: widget.js says first whether its panel is open
      // ({cd:'visible'}); the frame answers to that origin alone, never '*' (frame-ancestors lets only
      // the channel's widget_origins frame it). Until then what it has to say waits.
      var site = null, queue = [];
      // A site's page may still run the widget.js of before the upgrade (cached for an hour, or a tab left
      // open), which speaks an older key: until a current one has greeted, every message carries both.
      var oldKey = 'colliedesk'; // #944
      var current = false;
      var post = function (m, to) { if (!current) m[oldKey] = m.cd; parent.postMessage(m, to); };
      c.tell = function (m) { if (site) post(m, site); else queue.push(m); };
      // Close may come before the greeting (a site still on the cached widget.js of an hour ago, which sends
      // none): it goes to the page that loaded the frame (its referrer), which frame-ancestors allows.
      c.onClose = function () {
        var to = site; try { to = to || new URL(document.referrer).origin; } catch (e) {}
        if (to) post({ cd: 'close' }, to);
      };
      window.addEventListener('message', function (e) {
        if (e.source !== parent || !e.data || (e.data.cd !== 'visible' && e.data[oldKey] !== 'visible')) return;
        if (e.data.cd === 'visible') current = true;
        site = e.origin;
        // The site's page before counted lines not read yet: a resumed chat goes on from that count.
        var before = Number(e.data.unread) || 0;
        if (!e.data.open && before > chat.unread) { chat.unread = before; chat.badge(); }
        queue.splice(0).forEach(c.tell);
        var first = !chat.shown && e.data.open;
        chat.shown = !!e.data.open; chat.looked();
        if (first && !chat.locked && !document.querySelector('dialog[open]')) chat.focus();
      });
      document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && !e.defaultPrevented && !document.querySelector('dialog[open]')) c.onClose(); });
    }
    chat = new Chat(page, c);
    document.addEventListener('visibilitychange', function () { chat.looked(); });
    // With the chat drawn, the skip link leads to its question box.
    var skip = document.querySelector('.skip'); if (skip && chat.input) skip.setAttribute('href', '#' + chat.input.id);
    // The site's frame takes the focus when its panel opens, not while it waits hidden.
    chat.load().then(function () { if (!chat.locked && (c.surface !== 'embed' || chat.shown)) chat.focus(); });
    return;
  }

  // An article page: the button opens the chat beside the article (≥ 768 px) or as a sheet over it.
  var launch = document.getElementById('ask-launch'), box = document.getElementById('chatbox');
  if (!launch || !box) return;
  var bc = config(box), wide = matchMedia('(min-width: 48rem)'), boxChat = null;
  bc.surface = 'article';
  try { W = JSON.parse(box.getAttribute('data-text') || '{}'); } catch (e) { W = {}; }
  bc.article = { number: Number(box.getAttribute('data-article-number')), title: box.getAttribute('data-article-title') };
  var outside = [document.querySelector('.masthead'), document.getElementById('main'), document.querySelector('.foot'), document.querySelector('.skip')].filter(Boolean);
  function mode() {
    var open = box.classList.contains('open'), sheet = open && !wide.matches;
    document.body.classList.toggle('docked', open && wide.matches);
    // Docked beside the article it is a landmark, not a dialog; under 768 px it is a modal sheet.
    if (wide.matches) { box.setAttribute('role', 'complementary'); box.removeAttribute('aria-modal'); launch.removeAttribute('aria-haspopup'); }
    else { box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); launch.setAttribute('aria-haspopup', 'dialog'); }
    outside.forEach(function (n) { if (sheet) n.setAttribute('inert', ''); else n.removeAttribute('inert'); });
  }
  // restored: the box opens again by itself on the next article, docked only and without taking the
  // focus (the reader starts at the page, its skip link first).
  function open(restored) {
    if (!boxChat) { bc.onClose = close; boxChat = new Chat(box, bc); boxChat.load(); document.addEventListener('visibilitychange', function () { boxChat.looked(); }); }
    box.classList.add('open'); launch.setAttribute('aria-expanded', 'true'); mode(); boxChat.looked();
    try { sessionStorage.setItem('cd_chat_open', '1'); } catch (e) {}
    if (restored !== true && !document.querySelector('dialog[open]')) boxChat.focus();
  }
  function close() {
    box.classList.remove('open'); launch.setAttribute('aria-expanded', 'false'); mode();
    try { sessionStorage.removeItem('cd_chat_open'); } catch (e) {}
    launch.focus();
  }
  launch.hidden = false; mode();
  launch.addEventListener('click', function () { open(); });
  box.addEventListener('keydown', function (e) { if (e.key === 'Escape' && !e.defaultPrevented && !box.querySelector('dialog[open]')) { e.preventDefault(); close(); } });
  wide.addEventListener('change', mode);
  var reopen = false; try { reopen = sessionStorage.getItem('cd_chat_open') === '1'; } catch (e) {}
  // Under 768 px the box is a sheet over the article: a source opened from it shows the article.
  if (reopen && wide.matches) open(true);
})();
