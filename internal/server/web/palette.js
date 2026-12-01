'use strict';
/* Helm console: the command bar. Press Ctrl K (or Cmd K, or / outside a field) to jump to a PC or a page, or to run an action. */
(function () {
  let open = null;
  const ACTIONS = () => [
    { t: 'Scan all PCs', k: 'security scan all', run: async () => { const r = await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scanning ' + plural(r.results.length, 'PC'), 'ok'); } },
    { t: 'Switch to dark mode', k: 'theme dark night', show: () => currentTheme() !== 'dark', run: () => setTheme('dark') },
    { t: 'Switch to light mode', k: 'theme light day', show: () => currentTheme() === 'dark', run: () => setTheme('light') },
    { t: 'Customize Home', k: 'dashboard widgets layout', run: () => { location.hash = '#/'; setTimeout(() => { const b = [...document.querySelectorAll('button')].find(x => x.textContent === 'Customize'); if (b) b.click(); }, 400); } },
    { t: 'Look and animations', k: 'appearance theme motion colour settings', run: () => { location.hash = '#/settings'; } },
    { t: 'Add a PC', k: 'enroll install agent download', run: () => { location.hash = '#/enroll'; } },
  ];
  const norm = s => String(s || '').toLowerCase();
  // every word typed must appear somewhere in the item, so "acc 2" finds "Accounts 2"
  const hit = (q, hay) => q.split(/\s+/).filter(Boolean).every(w => hay.includes(w));
  async function build(q) {
    const rows = [];
    for (const a of ACTIONS()) if ((!a.show || a.show()) && (!q || hit(q, norm(a.t + ' ' + a.k)))) rows.push({ g: 'Actions', t: a.t, run: a.run });
    for (const [, links] of NAV) for (const [href, label] of links) if (!q || hit(q, norm(label))) rows.push({ g: 'Pages', t: label, sub: '', run: () => { location.hash = href; } });
    let devs = []; try { devs = await getDevices(); } catch (e) { /* the list stays empty */ }
    for (const d of devs) {
      const hay = norm([d.name, d.group, (d.tags || []).join(' '), d.hello && d.hello.hostname, d.hello && (d.hello.ips || []).join(' '), d.stats && d.stats.user, d.hello && d.hello.user].join(' '));
      if (q ? hit(q, hay) : true) rows.push({ g: 'PCs', t: d.name, sub: [d.group, d.approved ? (d.online ? 'online' : 'offline') : 'waiting for approval'].filter(Boolean).join(' · '), dot: d.approved ? (d.online ? 'ok' : 'off') : 'warn', run: () => { location.hash = '#/d/' + d.id; } });
    }
    return q ? rows.slice(0, 40) : [...rows.filter(r => r.g === 'Actions'), ...rows.filter(r => r.g === 'PCs').slice(0, 6), ...rows.filter(r => r.g === 'Pages')];
  }
  function close() { if (!open) return; const { root, back } = open; open = null; root.classList.remove('in'); setTimeout(() => root.remove(), 140); document.removeEventListener('keydown', open_keys, true); if (back && back.isConnected) back.focus(); }
  function open_keys(e) { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); } }
  async function show() {
    if (open) { close(); return; }
    if (!S.user) return; // not signed in
    const back = document.activeElement;
    const input = h('input', { type: 'text', placeholder: matchMedia('(pointer: fine)').matches ? 'Jump to a PC or page, or run an action' : 'Search or run an action', 'aria-label': 'Command bar', autocomplete: 'off', spellcheck: 'false' });
    const list = h('div', { class: 'cmdlist', role: 'listbox' });
    const root = h('div', { class: 'cmdback', onmousedown: e => { if (e.target === root) close(); } },
      h('div', { class: 'cmd', role: 'dialog', 'aria-label': 'Command bar' }, h('div', { class: 'cmdin' }, svg('svg', { viewBox: '0 0 24 24' }, svg('path', { d: ICON.search })), input, h('button', { type: 'button', class: 'cmdclose', onclick: () => close() }, matchMedia('(pointer: fine)').matches ? 'esc' : 'Close')), list,
        h('div', { class: 'cmdfoot muted small-text' }, h('span', null, '↑↓ to move'), h('span', null, 'Enter to open'))));
    document.body.append(root); requestAnimationFrame(() => root.classList.add('in'));
    open = { root, back }; document.addEventListener('keydown', open_keys, true);
    let rows = [], idx = 0, token = 0;
    const paint = () => {
      clear(list);
      if (!rows.length) { list.append(h('p', { class: 'muted', style: { padding: '14px 18px', margin: 0 } }, 'Nothing matches that.')); return; }
      let g = '';
      rows.forEach((r, i) => {
        if (r.g !== g) { g = r.g; list.append(h('div', { class: 'cmdgroup' }, g)); }
        list.append(h('button', { class: 'cmdrow' + (i === idx ? ' on' : ''), role: 'option', 'aria-selected': String(i === idx), onmousemove: () => { if (idx !== i) { idx = i; mark(); } }, onclick: () => pick(i) },
          r.dot ? h('span', { class: 'sdot ' + r.dot }) : null, h('span', { class: 'ct' }, r.t), r.sub ? h('span', { class: 'muted small-text' }, r.sub) : null));
      });
    };
    const mark = () => { [...list.querySelectorAll('.cmdrow')].forEach((b, i) => { b.classList.toggle('on', i === idx); b.setAttribute('aria-selected', String(i === idx)); if (i === idx) b.scrollIntoView({ block: 'nearest' }); }); };
    const pick = async i => { const r = rows[i]; if (!r) return; close(); try { await r.run(); } catch (e) { toast(e.message || 'That did not work', 'bad'); } };
    const refresh = async () => { const my = ++token; const r = await build(norm(input.value.trim())); if (my !== token || !open) return; rows = r; idx = 0; paint(); };
    input.addEventListener('input', refresh);
    input.addEventListener('keydown', e => {
      if (e.key === 'ArrowDown') { e.preventDefault(); idx = Math.min(rows.length - 1, idx + 1); mark(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); idx = Math.max(0, idx - 1); mark(); }
      else if (e.key === 'Enter') { e.preventDefault(); pick(idx); }
    });
    input.focus(); refresh();
  }
  document.addEventListener('keydown', e => {
    const k = e.key.toLowerCase(), typing = /^(input|textarea|select)$/i.test((e.target.tagName || '')) || e.target.isContentEditable;
    if ((e.ctrlKey || e.metaKey) && k === 'k') { e.preventDefault(); show(); }
    else if (k === '/' && !typing && !e.ctrlKey && !e.metaKey && !e.altKey && !document.querySelector('#modal-root > *')) { e.preventDefault(); show(); }
  });
  // on a phone, tapping the search box opens the full-screen command bar instead of a tiny dropdown
  document.addEventListener('focusin', e => { const t = e.target; if (t && t.matches && t.matches('.gsearch input') && matchMedia('(pointer: coarse)').matches) { t.blur(); show(); } });
  window.openCommandBar = show;
})();
