/* The help center's AI chat on a company's own site: <script src="<help center>/chat/widget.js"
   data-channel="<id>" data-lang="<locale>" async></script> (data-lang optional: a language the help center
   shows, else its primary one). It asks the help center whether this site may show the chat
   (widget-config; anything but 200 draws nothing), then draws one button in a closed shadow root and opens
   the help center's chat page in a frame on the first press. It reads nothing of the page, sets no cookie
   on the site and sends nothing before that press, except to go on with a live chat of this tab
   (sessionStorage 'colliedesk-live:<channel>', set while the frame says one runs): its frame then waits
   hidden, and the button shows the team's unread lines. It hears only its own frame, from the help
   center's origin, and tells it only whether the panel is open. docs/user/help-chat.md. */
(function () {
  'use strict';
  var me = document.currentScript;
  if (!me || !me.src) return;
  var base = new URL('.', me.src);
  var channel = me.getAttribute('data-channel'), lang = me.getAttribute('data-lang');
  var configURL = new URL('widget-config', base);
  var frameURL = new URL('../chat', base); frameURL.searchParams.set('embed', '1');
  if (channel) { configURL.searchParams.set('channel', channel); frameURL.searchParams.set('channel', channel); }
  if (lang) configURL.searchParams.set('lang', lang);
  fetch(configURL.href, { credentials: 'omit' }).then(function (response) { return response.ok ? response.json() : null; }).then(function (c) {
    if (c) draw(c);
  }, function () {});

  function draw(c) {
    // The labels and the chat come in the language the help center chose (c.lang).
    var brand = c.brand, label = c.label || 'AI chat: ask ' + c.name, closeLabel = c.close_label || 'Close chat';
    if (c.lang) frameURL.searchParams.set('lang', c.lang);
    var host = document.createElement('div');
    host.setAttribute('data-colliedesk-chat-root', '');
    var root = host.attachShadow({ mode: 'closed' });
    // The button sits on the company's page, whose colours are unknown: one fixed colour (the brand's
    // accent, else ink) with a white ring, whatever the visitor's scheme. Only the panel behind the frame
    // follows the scheme.
    var css = ':host{all:initial;--a:' + (brand ? brand.accent : '#171717') + ';--ai:' + (brand ? brand.accent_ink : '#fff') + ';--bg:' + (brand ? '#fff' : '#fafafa') + '}' +
      (brand ? '' : '@media (prefers-color-scheme:dark){:host{--bg:#0a0a0a}}') +
      '.l{position:fixed;right:20px;bottom:calc(20px + env(safe-area-inset-bottom));z-index:2147483000;width:56px;height:56px;border:0;border-radius:999px;cursor:pointer;display:grid;place-items:center;background:var(--a);color:var(--ai);box-shadow:0 0 0 2px #fff,0 1px 2px rgba(0,0,0,.08),0 10px 28px -6px rgba(0,0,0,.35);transition:transform .15s ease}' +
      '.l:hover{transform:translateY(-1px)}.l:focus-visible{outline:3px solid var(--a);outline-offset:3px}' +
      '.l svg{width:26px;height:26px;fill:none;stroke:currentColor;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round}' +
      '.p{position:fixed;right:20px;bottom:88px;z-index:2147483000;width:380px;height:min(560px,calc(100dvh - 108px));border-radius:12px;overflow:hidden;background:var(--bg);box-shadow:0 1px 2px rgba(0,0,0,.08),0 20px 48px -8px rgba(0,0,0,.38);display:none}' +
      '.p.o{display:block}.p iframe{border:0;width:100%;height:100%;display:block;color-scheme:normal}' +
      '@media (max-width:480px){.p{inset:0;width:100%;height:100dvh;border-radius:0}.p.o~.l{display:none}}' +
      '.c{position:absolute;top:-2px;right:-2px;min-width:20px;height:20px;padding:0 5px;box-sizing:border-box;border-radius:999px;background:#fff;color:#171717;font:600 12px/20px system-ui,sans-serif;text-align:center;box-shadow:0 0 0 2px var(--a)}' +
      '.c:empty{min-width:12px;width:12px;height:12px;padding:0;top:2px;right:2px}' +
      '.s{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}' +
      '@media (forced-colors:active){.c{border:1px solid CanvasText}}' +
      '@media (prefers-reduced-motion:reduce){.l{transition:none}}';
    var style = document.createElement('style'); style.textContent = css; root.appendChild(style);
    var panel = document.createElement('div'); panel.className = 'p'; panel.id = 'cd-panel';
    panel.setAttribute('role', 'dialog'); panel.setAttribute('aria-label', label);
    var btn = document.createElement('button'); btn.className = 'l'; btn.type = 'button';
    btn.setAttribute('aria-label', label); btn.setAttribute('aria-expanded', 'false'); btn.setAttribute('aria-controls', 'cd-panel');
    var NS = 'http://www.w3.org/2000/svg';
    function icon(paths) {
      while (btn.firstChild) btn.removeChild(btn.firstChild);
      var s = document.createElementNS(NS, 'svg'); s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true');
      paths.forEach(function (d) { var p = document.createElementNS(NS, 'path'); p.setAttribute('d', d); s.appendChild(p); });
      btn.appendChild(s);
    }
    var CHAT = ['M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12Z'], X = ['M18 6 6 18', 'M6 6l12 12'];
    icon(CHAT);
    var status = document.createElement('span'); status.className = 's'; status.setAttribute('role', 'status');
    root.appendChild(panel); root.appendChild(btn); root.appendChild(status);
    var frame = null, live = false, unread = 0, unreadLabel = '', key = 'colliedesk-live:' + (channel || '');
    function isOpen() { return panel.classList.contains('o'); }
    // tell says to the frame, and only to the help center's origin, whether its panel is open.
    function tell() { try { frame.contentWindow.postMessage({ colliedesk: 'visible', open: isOpen(), unread: unread }, frameURL.origin); } catch (e) {} }
    function make() {
      frame = document.createElement('iframe'); frame.title = label; frame.src = frameURL.href; frame.setAttribute('allow', 'clipboard-write');
      frame.addEventListener('load', function () { tell(); if (isOpen()) try { frame.contentWindow.focus(); } catch (e) {} });
      panel.appendChild(frame);
    }
    // badge: the unread count on the button (9+ past nine), a dot while a live chat runs with none.
    function badge() {
      var c = btn.querySelector('.c');
      if (isOpen() || (!live && !unread)) { if (c) c.remove(); }
      else { if (!c) { c = document.createElement('span'); c.className = 'c'; c.setAttribute('aria-hidden', 'true'); } c.textContent = unread ? (unread > 9 ? '9+' : String(unread)) : ''; btn.appendChild(c); }
      btn.setAttribute('aria-label', isOpen() ? closeLabel : unread && unreadLabel ? label + ', ' + unreadLabel : label);
    }
    function open() {
      if (!frame) make();
      panel.classList.add('o'); btn.setAttribute('aria-expanded', 'true'); icon(X); badge(); tell();
      try { frame.contentWindow.focus(); } catch (e) {}
    }
    function close() { panel.classList.remove('o'); btn.setAttribute('aria-expanded', 'false'); icon(CHAT); badge(); tell(); btn.focus(); }
    btn.addEventListener('click', function () { if (isOpen()) close(); else open(); });
    // Only the chat's own frame, from the help center's origin, may close the panel or change the button.
    window.addEventListener('message', function (e) {
      var d = e.data;
      if (!frame || e.source !== frame.contentWindow || e.origin !== frameURL.origin || !d) return;
      if (d.colliedesk === 'close') close();
      if (d.colliedesk === 'live') {
        live = d.on === true;
        try { if (live) sessionStorage.setItem(key, '1'); else { sessionStorage.removeItem(key); sessionStorage.removeItem(key + ':n'); } } catch (x) {}
        if (!live) unread = 0;
        badge();
      }
      if (d.colliedesk === 'unread') {
        var n = Math.max(0, Number(d.n) || 0);
        if (n > unread && !isOpen() && typeof d.say === 'string') status.textContent = d.say;
        unread = n; unreadLabel = typeof d.label === 'string' ? d.label : ''; badge();
        try { sessionStorage.setItem(key + ':n', String(n)); } catch (x) {}
      }
    });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && panel.classList.contains('o')) close(); });
    document.body.appendChild(host);
    var resume = false; try { resume = sessionStorage.getItem(key) === '1'; } catch (e) {}
    // A resumed chat shows the unread count of the page before at once; the frame goes on from it.
    if (resume) { live = true; try { unread = Number(sessionStorage.getItem(key + ':n')) || 0; } catch (e) {} make(); badge(); }
  }
})();
