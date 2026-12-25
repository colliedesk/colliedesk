// Search suggestions (#733).
(function () {
'use strict';
var f = document.querySelector('form[role="search"][data-suggest]'), inp = f && f.querySelector('input[name="q"]');
if (!inp) return;
var url = f.getAttribute('data-suggest'), id = inp.id + '-suggest';
var cache = Object.create(null), rows = [], sel = -1, ctl, timer, until = 0, lifted;
function el(tag, cls, to, id) {
var e = document.createElement(tag);
if (cls) e.className = cls;
if (id) e.id = id;
if (to) to.appendChild(e);
return e;
}
function attrs(e, o) { for (var k in o) e.setAttribute(k, o[k]); }
var list = el('ul', 'suggest', 0, id), box = el('div', 'visually-hidden', 0, id + '-status');
list.hidden = true;
attrs(list, { role: 'listbox', 'aria-label': inp.labels[0].textContent });
box.setAttribute('role', 'status');
var host = f.querySelector('.search-field') || f;
host.append(list, box);
attrs(inp, { role: 'combobox', 'aria-autocomplete': 'list', 'aria-controls': id, 'aria-expanded': 'false' });
function norm() { return inp.value.replace(/\s+/g, ' ').trim(); }
function none() { sel = -1; inp.removeAttribute('aria-activedescendant'); }
function pick(n) {
if (sel >= 0) rows[sel].setAttribute('aria-selected', 'false');
if (n < 0) return none();
sel = n;
rows[n].setAttribute('aria-selected', 'true');
inp.setAttribute('aria-activedescendant', rows[n].id);
rows[n].scrollIntoView({ block: 'nearest' });
}
function close() {
clearTimeout(timer);
ctl && ctl.abort();
ctl = 0; rows = []; none(); list.hidden = true; list.textContent = box.textContent = '';
inp.setAttribute('aria-expanded', 'false');
}
function words(to, parts) {
parts.forEach(function (p) {
if (p.m) el('mark', 0, to).textContent = p.t;
else to.append(p.t);
});
}
function show(d) {
var r = d.results || [];
list.textContent = ''; rows = []; none();
box.textContent = d.label || '';
r.forEach(function (x, i) {
var li = el('li', 0, list, id + '-' + i), a = el('a', 'suggest-link', li), t = '';
x.title.forEach(function (p) { t += p.t; });
attrs(li, { role: 'option', 'aria-selected': 'false', 'aria-setsize': r.length, 'aria-posinset': i + 1, 'aria-label': t + (x.collection ? ', ' + x.collection : '') });
a.href = x.url; a.tabIndex = -1;
words(el('span', 'suggest-title', a), x.title);
if (x.collection) el('span', 'suggest-where', a).textContent = x.collection;
if (x.excerpt && x.excerpt.length) words(el('span', 'suggest-excerpt', a), x.excerpt);
rows.push(li);
});
list.hidden = !r.length;
inp.setAttribute('aria-expanded', r.length > 0);
if (r.length && !lifted && matchMedia('(pointer: coarse)').matches) inp.scrollIntoView(lifted = 1);
}
function ask(q) {
if (cache[q]) return show(cache[q]);
if (document.hidden || Date.now() < until) return;
ctl && ctl.abort();
var me = ctl = new AbortController();
fetch(url + '?q=' + encodeURIComponent(q), { signal: me.signal })
.then(function (r) {
if (r.status === 429) until = Date.now() + (parseInt(r.headers.get('Retry-After'), 10) || 60) * 1000;
if (!r.ok) throw 0;
return r.json();
})
.then(function (d) { if (me === ctl && norm() === q) show(cache[q] = d); })
.catch(function () { if (me === ctl) close(); });
}
inp.addEventListener('input', function () {
var q = norm();
clearTimeout(timer);
if (q.length < 2) return close();
timer = setTimeout(function () { ask(q); }, 200);
});
inp.addEventListener('keydown', function (e) {
var n = rows.length, k = e.key;
if (e.isComposing || e.keyCode === 229 || list.hidden || !n) return;
if (k === 'Escape') close();
else if (k === 'ArrowDown') pick((sel + 1) % n);
else if (k === 'ArrowUp') pick(sel < 0 ? n - 1 : sel - 1);
else if (k === 'Enter' && sel >= 0) rows[sel].firstChild.click();
else return;
e.preventDefault();
});
list.onmousedown = function (e) { e.preventDefault(); };
list.onmousemove = function (e) {
var n = rows.indexOf(e.target.closest('li'));
if (n >= 0 && n !== sel) pick(n);
};
inp.addEventListener('blur', function () { lifted = 0; close(); });
document.addEventListener('mousedown', function (e) { if (!f.contains(e.target)) close(); });
f.addEventListener('submit', close);
addEventListener('pageshow', close);
})();
