'use strict';
/* Helm console: Home. It answers one question, "what needs me right now?", and puts the fix next to each answer. */

// One square per PC, lowest security score first. The square is Helm's signature: the same cell is used in lists.
function fleetCells(devs) {
  const list = devs.filter(d => d.approved).sort((x, y) => ((x.security && x.security.hasData ? x.security.score : 101) - (y.security && y.security.hasData ? y.security.score : 101)));
  const cls = d => { const s = d.security; return !s || !s.hasData || s.score == null ? 'none' : s.score >= 80 ? 'good' : s.score >= 50 ? 'fair' : 'poor'; };
  const cells = list.map(d => {
    const s = d.security, has = s && s.hasData && s.score != null;
    return h('a', { class: 'cell ' + cls(d) + (d.online ? '' : ' off'), href: '#/d/' + d.id, title: d.name + ' · ' + (has ? 'security score ' + s.score : 'not scanned') + ' · ' + (d.online ? 'online' : 'offline') }, has ? String(s.score) : '');
  });
  const key = (c, t, off) => h('span', null, h('i', { class: off ? 'off' : '', style: { '--c': c } }), t);
  return h('div', { class: 'fleet' }, h('div', { class: 'cells' }, cells),
    list.length ? h('div', { class: 'key' }, key('var(--ok)', '80 or more'), key('var(--sev-m)', '50 to 79'), key('var(--bad)', 'Under 50'), key('var(--line3)', 'Not scanned'), key('var(--text2)', 'Offline', true)) : null);
}


// ---------- customizable dashboard ----------
// Home is a set of dashboards (tabs). Each one is a list of widgets; every widget has a width, a height and its own
// options, and the same widget can be added more than once. It is saved on the server with the account, so it follows
// a person to any browser.
const DASH_WIDGETS = {
  needs: { title: 'Needs you', desc: 'Alerts, chats and PCs waiting for approval, with the fix next to each' },
  stats: { title: 'Key numbers', desc: 'PCs online, average security score, open alerts, PCs waiting for approval' },
  reach: { title: 'Reachability', desc: 'How many PCs were reachable, hour by hour, over the last day or week' },
  strips: { title: 'Uptime strips', desc: 'Thirty days of uptime for every PC, or for one group, worst first' },
  fleet: { title: 'Fleet', desc: 'One square per PC, lowest security score first' },
  pinned: { title: 'Pinned PCs', desc: 'The PCs you choose, with their last 30 days' },
  offline: { title: 'Offline PCs', desc: 'The PCs that have been out of contact the longest' },
  disks: { title: 'Low disk space', desc: 'Drives under 15% free' },
  sessions: { title: 'Remote sessions', desc: 'The latest remote screen, terminal and file sessions' },
  activity: { title: 'Recent activity', desc: 'The latest scripts, scans and updates that ran' },
  makeup: { title: 'Makeup', desc: 'PCs by group and by operating system' },
  actions: { title: 'Quick actions', desc: 'Buttons for the things you do most' },
  notes: { title: 'Notes', desc: 'A note to yourself or your team' },
};
const DASH_SIZES = [['third', 'One third'], ['half', 'Half'], ['twothirds', 'Two thirds'], ['full', 'Full width']];
const DASH_HEIGHTS = [['auto', 'Fit the content'], ['short', 'Short, scrolls'], ['tall', 'Tall']];
const _counts = (a) => a.map(n => [String(n), n + ' items']);
// Per-widget options. type: select | check | text | group (a group of PCs) | devices (a list of PCs)
const DASH_OPTS = {
  needs: [{ k: 'limit', label: 'Show', type: 'select', def: '0', choices: [['0', 'Everything'], ...(_counts([3, 5, 10]))] }],
  stats: [{ k: 'online', label: 'PCs online', type: 'check', def: true }, { k: 'score', label: 'Average security score', type: 'check', def: true }, { k: 'alerts', label: 'Open alerts', type: 'check', def: true }, { k: 'approval', label: 'Waiting for approval', type: 'check', def: true }],
  reach: [{ k: 'range', label: 'Time range', type: 'select', def: '24', choices: [['24', 'Last day'], ['168', 'Last week']] }],
  strips: [{ k: 'group', label: 'PCs', type: 'group' }, { k: 'count', label: 'Show', type: 'select', def: '10', choices: _counts([5, 10, 20, 50]) }],
  fleet: [{ k: 'group', label: 'PCs', type: 'group' }],
  pinned: [{ k: 'devs', label: 'Which PCs', type: 'devices' }],
  offline: [{ k: 'count', label: 'Show', type: 'select', def: '6', choices: _counts([3, 6, 10, 20]) }],
  disks: [{ k: 'count', label: 'Show', type: 'select', def: '8', choices: _counts([4, 8, 16]) }],
  sessions: [{ k: 'count', label: 'Show', type: 'select', def: '6', choices: _counts([3, 6, 12]) }],
  activity: [{ k: 'count', label: 'Show', type: 'select', def: '7', choices: _counts([4, 7, 15]) }],
  makeup: [{ k: 'show', label: 'Show', type: 'select', def: 'both', choices: [['both', 'Groups and systems'], ['groups', 'Groups only'], ['systems', 'Systems only']] }],
  actions: [{ k: 'scan', label: 'Scan all PCs', type: 'check', def: true }, { k: 'add', label: 'Add a PC', type: 'check', def: true }, { k: 'alerts', label: 'Open alerts', type: 'check', def: true }, { k: 'inbox', label: 'Open inbox', type: 'check', def: false }, { k: 'security', label: 'Review findings', type: 'check', def: false }, { k: 'settings', label: 'Settings', type: 'check', def: false }],
  notes: [{ k: 'text', label: 'Note', type: 'text', def: '' }],
};
const duid = () => Math.random().toString(36).slice(2, 8);
const wd = (id, size) => ({ uid: duid(), id, size: size || (['needs', 'stats', 'fleet', 'reach', 'strips'].includes(id) ? 'full' : 'half'), h: 'auto', o: {} });
const optv = (x, f) => (x.o && x.o[f.k] !== undefined ? x.o[f.k] : f.def);
const DASH_TEMPLATES = [
  { id: 'uptime', name: 'Uptime', note: 'What needs you, key numbers, then reachability over time', widgets: () => [wd('needs'), wd('stats'), wd('reach'), wd('fleet')] },
  { id: 'overview', name: 'Overview', note: 'What needs you, the fleet, recent activity', widgets: () => [wd('needs'), wd('fleet'), wd('activity'), wd('makeup')] },
  { id: 'helpdesk', name: 'Helpdesk', note: 'Chats, offline PCs and remote sessions up front', widgets: () => [wd('needs'), wd('offline'), wd('sessions'), wd('activity', 'full')] },
  { id: 'security', name: 'Security', note: 'Scores, findings and disk space', widgets: () => [wd('stats'), wd('fleet'), wd('needs'), wd('disks'), wd('makeup')] },
  { id: 'status', name: 'Status board', note: 'Thirty-day strips for every PC, with the numbers above', widgets: () => [wd('stats'), wd('strips'), wd('offline'), wd('disks')] },
  { id: 'calm', name: 'Just the essentials', note: 'Only what needs you', widgets: () => [wd('needs')] },
];
// Clean whatever came from the server: unknown widgets and options are dropped, values are kept to what each control allows.
function cleanWidget(x) {
  if (!x || !DASH_WIDGETS[x.id]) return null;
  const o = {};
  for (const f of DASH_OPTS[x.id] || []) {
    const v = x.o && x.o[f.k];
    if (v === undefined || v === null) continue;
    if (f.type === 'check') o[f.k] = !!v;
    else if (f.type === 'select') { if (f.choices.some(c => c[0] === String(v))) o[f.k] = String(v); }
    else if (f.type === 'text') o[f.k] = String(v).slice(0, 1000);
    else if (f.type === 'group') o[f.k] = String(v).slice(0, 60);
    else if (f.type === 'devices' && Array.isArray(v)) o[f.k] = v.slice(0, 24).map(s => String(s).slice(0, 40));
  }
  return { uid: String(x.uid || duid()).replace(/[^\w-]/g, '').slice(0, 12) || duid(), id: x.id, size: DASH_SIZES.some(s => s[0] === x.size) ? x.size : 'half', h: DASH_HEIGHTS.some(s => s[0] === x.h) ? x.h : 'auto', o };
}
function cleanDash(d) {
  if (!d || !Array.isArray(d.widgets)) return null;
  // The Uptime layout used to end with what needs you. One saved without changes gets the new order; a changed one is 'custom'.
  if (d.template === 'uptime' && d.widgets.map(x => x && x.id).join() === 'stats,reach,needs,fleet') d = Object.assign({}, d, { widgets: [2, 0, 1, 3].map(i => d.widgets[i]) });
  return { id: String(d.id || duid()).replace(/[^\w-]/g, '').slice(0, 12) || duid(), name: String(d.name || 'Home').slice(0, 30), template: String(d.template || 'custom').slice(0, 20), widgets: d.widgets.slice(0, 40).map(cleanWidget).filter(Boolean) };
}
function dashState() {
  const p = S.prefs || {}, sv = p.dashboards;
  let list = sv && Array.isArray(sv.list) ? sv.list.slice(0, 8).map(cleanDash).filter(Boolean) : [];
  // layouts saved before there were tabs: one dashboard
  if (!list.length && p.dashboard && Array.isArray(p.dashboard.widgets)) { const d = cleanDash({ id: 'main', name: 'Home', template: p.dashboard.template, widgets: p.dashboard.widgets }); if (d && d.widgets.length) list = [d]; }
  if (!list.length) list = [{ id: 'main', name: 'Home', template: 'uptime', widgets: DASH_TEMPLATES[0].widgets() }];
  return { active: list.some(d => d.id === (sv && sv.active)) ? sv.active : list[0].id, list };
}
const dashSave = st => api('PUT', '/api/prefs', { dashboards: st }).then(() => { S.prefs = Object.assign({}, S.prefs, { dashboards: st }); });

// A line of how many PCs were reachable, hour by hour. The history builds up from the moment the server starts counting.
// Drawn at the width it is shown at (width, in pixels), so its labels keep their size on a phone.
function reachChart(u, hours, width) {
  const pts = (u.fleet || []).filter(p => p.t * 1000 >= Date.now() - hours * 3600e3);
  if (pts.length < 3) return h('p', { class: 'muted' }, 'The history is still building. A line appears after a few hours of counting.');
  const W = Math.max(200, Math.round(width || 1060) - 60), H = W < 520 ? 130 : 170, t0 = Date.now() - hours * 3600e3, tn = Date.now();
  const lo = Math.max(0, Math.floor((Math.min(...pts.map(p => p.pct)) - 3) / 5) * 5), span = 100 - lo;
  const X = p => (p.t * 1000 - t0) / (tn - t0) * W, Y = v => H - (v - lo) / span * H;
  const d = pts.map((p, i) => (i ? 'L' : 'M') + X(p).toFixed(1) + ',' + Y(p.pct).toFixed(1)).join(' ');
  const ns = 'http://www.w3.org/2000/svg', el = (n, a, t) => { const e = document.createElementNS(ns, n); for (const k in a) e.setAttribute(k, a[k]); if (t) e.textContent = t; return e; };
  const svg = el('svg', { class: 'rchart', viewBox: `-4 -8 ${W + 60} ${H + 38}`, role: 'img', 'aria-label': 'Share of PCs reachable over the last ' + (hours === 24 ? 'day' : 'week') });
  for (let k = 0; k <= 4; k++) { const v = 100 - span * k / 4, y = Y(v); svg.append(el('line', { class: 'gl', x1: 0, x2: W, y1: y, y2: y }), el('text', { x: W + 9, y: y + 4 }, Math.round(v) + '%')); }
  const a = el('path', { class: 'ar', d: d + ` L${X(pts[pts.length - 1]).toFixed(1)},${H} L${X(pts[0]).toFixed(1)},${H}Z` }), l = el('path', { class: 'ln', d, pathLength: 1 });
  svg.append(a, l);
  const fmt = ms => new Date(ms).toLocaleTimeString([], hours === 24 ? { hour: '2-digit', minute: '2-digit' } : { weekday: 'short' });
  [[0, t0], [W / 2, (t0 + tn) / 2], [W, tn]].forEach(([x, ms], i) => svg.append(el('text', { x, y: H + 22, 'text-anchor': i === 0 ? 'start' : i === 2 ? 'end' : 'middle' }, i === 2 ? 'now' : fmt(ms))));
  return svg;
}
function reachWidget(sec, start) {
  const box = h('div'), seg = h('div', { class: 'seg' });
  let range = start === 168 ? 168 : 24, u = null, width = 0;
  const draw = () => { if (!width) return; clear(box).append(u ? reachChart(u, range, width) : h('span', { class: 'spinner' })); [...seg.children].forEach((b, i) => b.classList.toggle('on', [24, 168][i] === range)); };
  [[24, '24 h'], [168, '7 d']].forEach(([n, t]) => seg.append(h('button', { type: 'button', onclick: () => { range = n; draw(); } }, t)));
  new ResizeObserver(([e]) => { const w = Math.round(e.contentRect.width); if (w && Math.abs(w - width) > 4) { width = w; draw(); } }).observe(box);
  loadUptime().then(x => { u = x; draw(); });
  return sec('Reachability', seg, box);
}
async function loadPrefs() {
  if (S.prefs) return;
  try { S.prefs = await api('GET', '/api/prefs'); adoptSavedLook(S.prefs); } catch (e) { S.prefs = {}; }
}

function kpiTile(label, value, sub, href) {
  const b = h('b', null, String(value));
  // "36" counts up; "36 of 42" counts its first number
  const m = /^(\d+)(.*)$/.exec(String(value));
  if (m && !m[2]) setTimeout(() => countUp(b, Number(m[1])), 0);
  else if (m) { const n = h('span', null, m[1]); b.textContent = ''; b.append(n, m[2]); setTimeout(() => countUp(n, Number(m[1])), 0); }
  return h('a', { class: 'kpi', href }, b, h('span', null, label), sub ? h('small', null, sub) : null);
}

let dashOpen = new Set(); // widgets whose options are showing in the panel
function dashOptControl(x, f, ctx, onChange) {
  const set = v => { x.o = x.o || {}; x.o[f.k] = v; onChange(); };
  const v = optv(x, f);
  if (f.type === 'check') return h('label', { class: 'dopt check' }, h('input', { type: 'checkbox', checked: !!v, onchange: e => set(e.target.checked) }), f.label);
  if (f.type === 'select') return h('label', { class: 'dopt' }, h('span', null, f.label), h('select', { onchange: e => set(e.target.value) }, f.choices.map(c => h('option', { value: c[0], selected: c[0] === String(v) }, c[1]))));
  if (f.type === 'group') return h('label', { class: 'dopt' }, h('span', null, f.label), h('select', { onchange: e => set(e.target.value) }, h('option', { value: '', selected: !v }, 'All PCs'), ctx.groups.map(g => h('option', { value: g, selected: g === v }, 'Group: ' + g))));
  if (f.type === 'text') { const t = h('textarea', { rows: 4, maxlength: 1000, placeholder: 'Write anything. It shows on this dashboard.', 'aria-label': f.label }, v || ''); t.addEventListener('change', () => set(t.value)); return h('label', { class: 'dopt wide' }, h('span', null, f.label), t); }
  if (f.type === 'devices') {
    const sel = new Set(v || []);
    return h('div', { class: 'dopt wide' }, h('span', null, f.label), ctx.devs.length ? h('div', { class: 'dpick' }, ctx.devs.map(d => h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: sel.has(d.id), onchange: e => { e.target.checked ? sel.add(d.id) : sel.delete(d.id); set([...sel].slice(0, 24)); } }), d.name))) : h('span', { class: 'muted small-text' }, 'No PCs yet.'));
  }
  return null;
}

function dashPanel(edit, ctx, onChange, onSave, onCancel) {
  const cur = edit.list.find(d => d.id === edit.active) || edit.list[0];
  const ws = cur.widgets;
  const touch = () => { cur.template = 'custom'; onChange(); };
  const reorder = (from, to) => { if (from === to || to < 0 || to >= ws.length) return; ws.splice(to, 0, ws.splice(from, 1)[0]); touch(); };
  let dragFrom = null;
  const row = (x, i) => {
    const spec = DASH_OPTS[x.id] || [], open = dashOpen.has(x.uid);
    const r = h('div', { class: 'dwrow', draggable: 'true' },
      h('span', { class: 'dgrip', title: 'Drag to move', 'aria-hidden': 'true' }, '⠿'),
      h('div', { class: 'dwname' }, h('b', null, DASH_WIDGETS[x.id].title), h('span', { class: 'muted small-text' }, DASH_WIDGETS[x.id].desc)),
      h('div', { class: 'row tight' },
        h('button', { class: 'small', title: 'Move up', 'aria-label': 'Move ' + DASH_WIDGETS[x.id].title + ' up', disabled: i === 0, onclick: () => reorder(i, i - 1) }, '↑'),
        h('button', { class: 'small', title: 'Move down', 'aria-label': 'Move ' + DASH_WIDGETS[x.id].title + ' down', disabled: i === ws.length - 1, onclick: () => reorder(i, i + 1) }, '↓'),
        h('select', { 'aria-label': 'Width of ' + DASH_WIDGETS[x.id].title, onchange: e => { x.size = e.target.value; touch(); } }, DASH_SIZES.map(s => h('option', { value: s[0], selected: x.size === s[0] }, s[1]))),
        h('select', { 'aria-label': 'Height of ' + DASH_WIDGETS[x.id].title, onchange: e => { x.h = e.target.value; touch(); } }, DASH_HEIGHTS.map(s => h('option', { value: s[0], selected: x.h === s[0] }, s[1]))),
        spec.length ? h('button', { class: 'small' + (open ? ' on' : ''), 'aria-expanded': String(open), onclick: () => { open ? dashOpen.delete(x.uid) : dashOpen.add(x.uid); onChange(); } }, 'Options') : null,
        h('button', { class: 'small', onclick: () => { ws.splice(i, 1); dashOpen.delete(x.uid); touch(); } }, 'Remove')));
    r.addEventListener('dragstart', e => { dragFrom = i; r.classList.add('drag'); e.dataTransfer.effectAllowed = 'move'; try { e.dataTransfer.setData('text/plain', String(i)); } catch (_) { /* some browsers */ } });
    r.addEventListener('dragend', () => { dragFrom = null; r.classList.remove('drag'); document.querySelectorAll('.dwrow.over').forEach(n => n.classList.remove('over')); });
    r.addEventListener('dragover', e => { if (dragFrom === null) return; e.preventDefault(); e.dataTransfer.dropEffect = 'move'; r.classList.add('over'); });
    r.addEventListener('dragleave', () => r.classList.remove('over'));
    r.addEventListener('drop', e => { e.preventDefault(); r.classList.remove('over'); if (dragFrom !== null) reorder(dragFrom, i); });
    return h('div', { class: 'dwitem' }, r, open ? h('div', { class: 'dwopts' }, spec.map(f => dashOptControl(x, f, ctx, onChange))) : null);
  };
  const nameIn = h('input', { type: 'text', value: cur.name, maxlength: 30, 'aria-label': 'Dashboard name' });
  nameIn.addEventListener('input', () => { cur.name = nameIn.value.trim().slice(0, 30) || 'Home'; [...document.querySelectorAll('.dtab.edit.on')].forEach(b => { b.textContent = cur.name; }); });
  const addDash = (name, widgets) => { edit.list.push({ id: duid(), name, template: 'custom', widgets }); edit.active = edit.list[edit.list.length - 1].id; onChange(); };
  return h('div', { class: 'panel dcustom stack' },
    h('div', null, h('h3', { style: { margin: '0 0 4px' } }, 'Customize your Home'), h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Keep several dashboards, each with its own widgets. Drag a row to move it, choose its width and height, and open Options to change what it shows. The page below updates as you go. Your layout is saved to your account, so it follows you to other browsers.')),
    h('div', { class: 'dtabs', role: 'tablist' },
      edit.list.map(d => h('button', { class: 'dtab edit' + (d.id === edit.active ? ' on' : ''), role: 'tab', 'aria-selected': String(d.id === edit.active), onclick: () => { edit.active = d.id; onChange(); } }, d.name)),
      edit.list.length < 8 ? h('button', { class: 'dtab add', onclick: () => addDash('Dashboard ' + (edit.list.length + 1), DASH_TEMPLATES[1].widgets()) }, '+ New dashboard') : null),
    h('div', { class: 'row' }, h('label', { class: 'dopt' }, h('span', null, 'Name'), nameIn),
      h('button', { class: 'small', disabled: edit.list.length >= 8, onclick: () => addDash((cur.name + ' copy').slice(0, 30), JSON.parse(JSON.stringify(ws)).map(w => Object.assign(w, { uid: duid() }))) }, 'Duplicate'),
      h('button', { class: 'small', disabled: edit.list.length < 2, title: edit.list.length < 2 ? 'Keep at least one dashboard' : '', onclick: () => { edit.list = edit.list.filter(d => d.id !== cur.id); edit.active = edit.list[0].id; onChange(); } }, 'Delete dashboard')),
    h('div', { class: 'dtemplates' }, DASH_TEMPLATES.map(t => h('button', { class: 'dtpl' + (cur.template === t.id ? ' on' : ''), onclick: () => { cur.template = t.id; cur.widgets = t.widgets(); onChange(); } }, h('b', null, t.name), h('span', { class: 'muted small-text' }, t.note)))),
    h('div', { class: 'dwlist' }, ws.length ? ws.map(row) : h('p', { class: 'muted', style: { margin: 0, padding: '14px' } }, 'This dashboard is empty. Add a widget below.')),
    h('div', { class: 'row' }, h('span', { class: 'muted' }, 'Add:'), Object.keys(DASH_WIDGETS).map(k => h('button', { class: 'small', title: DASH_WIDGETS[k].desc, disabled: ws.length >= 40, onclick: () => { const w = wd(k); ws.push(w); if (DASH_OPTS[k]) dashOpen.add(w.uid); touch(); } }, '+ ' + DASH_WIDGETS[k].title))),
    h('div', { class: 'row', style: { justifyContent: 'flex-end' } }, h('button', { onclick: onCancel }, 'Cancel'), actionButton('Save layout', onSave, 'primary')));
}

route(/^\/$/, viewDashboard);
async function viewDashboard() {
  const now = new Date();
  const lead = h('div', { class: 'lead' });
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('dashboard', [h('div', { class: 'today' }, h('div', { class: 'todaydate' }, now.toLocaleDateString([], { weekday: 'long', day: 'numeric', month: 'long' })), lead), host]);
  const my = routeToken;
  let editing = false, edit = null;
  const draw = async () => {
    let d, devs = [], chat = { conversations: [] };
    try { [d, devs] = await Promise.all([api('GET', '/api/dashboard'), getDevices(true)]); } catch (e) { clear(host).append('Could not load: ' + e.message); return; }
    try { chat = await api('GET', '/api/chat'); } catch (e) { /* optional */ }
    await loadPrefs();
    const st = editing ? edit : dashState();
    const layout = st.list.find(z => z.id === st.active) || st.list[0];
    let sessions = [];
    if (st.list.some(z => z.widgets.some(x => x.id === 'sessions')) || editing) { try { sessions = await api('GET', '/api/sessions?limit=12'); } catch (e) { /* optional */ } }
    if (my !== routeToken) return;
    const work = [];
    for (const c of chat.conversations || []) if (c.unread) work.push({ rank: 2, tone: 'info', title: c.name + ' wrote to you', detail: await chatPeek(c.last), acts: [h('a', { class: 'btn small primary', href: '#/inbox/' + c.deviceId }, 'Reply')], when: c.last.at });
    for (const p of devs.filter(x => !x.approved)) work.push({ rank: 2, tone: 'warn', title: p.name + ' is waiting for approval', detail: 'Enrolled via "' + (p.via || '?') + '" from ' + p.lastIp,
      acts: [actionButton('Approve', async () => { await api('POST', `/api/devices/${p.id}/approve`, {}); toast('Approved ' + p.name, 'ok'); S.devices = null; draw(); }, 'small primary'), h('a', { class: 'btn small', href: '#/devices' }, 'Review')] });
    for (const a of d.alerts) work.push({ rank: a.severity === 'critical' ? 4 : a.severity === 'warning' ? 3 : 1, tone: a.severity === 'critical' ? 'bad' : a.severity === 'warning' ? 'warn' : 'info', title: a.title,
      detail: [a.deviceName, fmtAgo(a.opened)].filter(Boolean).join(' · '), when: a.opened,
      acts: [a.deviceId ? h('a', { class: 'btn small', href: '#/d/' + a.deviceId }, 'Open PC') : null, actionButton('Dismiss', async () => { await api('POST', `/api/alerts/${a.id}/ack`, {}); draw(); refreshAlertCount(); }, 'small ghost')] });
    work.sort((x, y) => y.rank - x.rank || new Date(y.when || 0) - new Date(x.when || 0));
    const urgent = work.filter(w => w.tone === 'bad').length;
    const now = new Date(), greet = now.getMonth() === 11 && now.getDate() <= 26 ? 'Merry Christmas' : 'Happy New Year';
    clear(lead).append(
      h('p', { class: 'xgreet' }, greet + (S.user ? ', ' + S.user : '')),
      d.total === 0 ? h('h1', null, 'Add your first PC.') : work.length ? h('h1', null, h('span', { class: 'sdot ' + (urgent ? 'bad' : 'warn') }), work.length === 1 ? 'One thing needs you.' : work.length + ' things need you.') : h('h1', null, h('span', { class: 'sdot ok' }), 'Nothing needs you.'),
      h('p', { class: 'leadsub' }, d.total ? [plural(d.total, 'PC'), d.online + ' online', d.scored ? 'average security score ' + d.avgScore : 'not scanned yet'].join(' · ') + (urgent ? '. ' + urgent + ' urgent.' : '.') : 'Create an enrollment token, install the agent on a PC, and this page shows how the fleet is doing.'),
      h('div', { class: 'row', style: { marginTop: '14px' } }, d.total ? actionButton('Scan all PCs', async () => { const r = await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scanning ' + plural(r.results.length, 'PC'), 'ok'); }) : h('a', { class: 'btn primary', href: '#/enroll' }, icon('download'), 'Download agent'),
        d.scored ? h('a', { class: 'btn', href: '#/security' }, 'Review findings') : null,
        editing ? null : h('button', { class: 'ghost customize', onclick: () => { editing = true; edit = JSON.parse(JSON.stringify(dashState())); draw(); } }, 'Customize')));
    const runs = d.runs || [];
    const groups = Object.entries(d.groups).sort((a, b) => b[1] - a[1]), oses = Object.entries(d.os).sort((a, b) => b[1] - a[1]);
    const sec = (title, link, body) => h('section', { class: 'sec' }, h('h2', null, title, link || null), body);
    const optn = (x, k, f) => { const spec = (DASH_OPTS[x.id] || []).find(s => s.k === k); return Number(optv(x, spec || { k, def: f })); };
    const inGroup = (x, list) => { const g = optv(x, { k: 'group', def: '' }); return g ? list.filter(p => p.group === g) : list; };
    const R = {
      needs: x => { const lim = optn(x, 'limit'), shown = lim ? work.slice(0, lim) : work; return work.length ? sec('Needs you', null, h('div', null, h('div', { class: 'work' }, shown.map(w => h('div', { class: 'wrow ' + w.tone },
        h('span', { class: 'edge' }), h('div', { class: 'wmain' }, h('b', null, w.title), w.detail ? h('span', { class: 'muted small-text' }, w.detail) : null), h('div', { class: 'wacts' }, w.acts)))),
        shown.length < work.length ? h('p', { class: 'muted small-text', style: { marginTop: '10px' } }, 'and ' + (work.length - shown.length) + ' more. ', h('a', { href: '#/alerts' }, 'Open alerts')) : null,
        d.lowDisks.length ? h('p', { class: 'muted small-text', style: { marginTop: '10px' } }, plural(d.lowDisks.length, 'drive') + ' under 15% free: ' + d.lowDisks.slice(0, 4).map(y => (y.name || '') + (y.drive ? ' ' + y.drive : '')).filter(Boolean).join(', ')) : null))
        : sec('Needs you', null, h('p', { class: 'muted' }, d.total ? 'Nothing needs you right now.' : 'Add your first PC to get started.')); },
      stats: x => { const t = k => optv(x, { k, def: true }); return sec('Key numbers', null, h('div', { class: 'kpis' },
        t('online') ? kpiTile('PCs online', d.online + ' of ' + d.total, null, '#/devices') : null,
        t('score') ? kpiTile('Average security score', d.scored ? d.avgScore : 'not scanned', d.scored ? plural(d.scored, 'PC') + ' scanned' : null, '#/security') : null,
        t('alerts') ? kpiTile('Open alerts', d.alerts.length, urgent ? urgent + ' urgent' : null, '#/alerts') : null,
        t('approval') ? kpiTile('Waiting for approval', devs.filter(y => !y.approved).length, null, '#/devices') : null)); },
      reach: x => d.total ? reachWidget(sec, optn(x, 'range', 24)) : sec('Reachability', null, h('p', { class: 'muted' }, 'Add a PC to see how often it is reachable.')),
      strips: x => { const dn = id => { const s = (S.uptime && S.uptime.strips && S.uptime.strips[id]) || ''; return [...s].filter(c => c === 'd').length; };
        const list = inGroup(x, devs.filter(y => y.approved)).sort((a, b) => dn(b.id) - dn(a.id) || a.name.localeCompare(b.name)), n = optn(x, 'count', 10);
        return sec('Uptime, last 30 days', list.length > n ? h('small', null, 'worst ' + n + ' of ' + list.length) : null, list.length ? h('div', { class: 'pins' }, list.slice(0, n).map(y => h('a', { class: 'pinrow', href: '#/d/' + y.id }, h('span', { class: 'sdot' + (y.online ? ' ok' : ' off') }), h('span', { class: 'pname' }, y.name), ustrip(y.id)))) : h('p', { class: 'muted' }, 'No PCs here yet.')); },
      fleet: x => { const list = inGroup(x, devs); return list.length ? sec('Fleet', h('small', null, 'lowest security score first'), fleetCells(list)) : sec('Fleet', null, h('p', { class: 'muted' }, 'No PCs yet.')); },
      pinned: x => { const ids = optv(x, { k: 'devs', def: [] }), list = ids.map(id => devs.find(y => y.id === id)).filter(Boolean);
        return sec('Pinned PCs', null, list.length ? h('div', { class: 'pins' }, list.map(y => h('a', { class: 'pinrow', href: '#/d/' + y.id }, h('span', { class: 'sdot' + (y.online ? ' ok' : ' off') }), h('span', { class: 'pname' }, y.name), ustrip(y.id)))) : h('p', { class: 'muted' }, 'No PCs pinned. Press Customize, then Options on this widget to choose some.')); },
      offline: x => { const off = devs.filter(y => y.approved && !y.online).sort((p, q) => new Date(p.lastSeen || 0) - new Date(q.lastSeen || 0)).slice(0, optn(x, 'count', 6));
        return sec('Offline PCs', h('a', { href: '#/devices' }, 'All PCs'), off.length ? h('div', { class: 'feed' }, off.map(y => h('a', { class: 'feeditem', href: '#/d/' + y.id }, h('span', { class: 'fwhen' }, y.lastSeen ? fmtAgo(y.lastSeen) : 'never'), h('span', { class: 'ftitle' }, y.name)))) : h('p', { class: 'muted' }, 'Every PC is online.')); },
      disks: x => sec('Low disk space', null, d.lowDisks.length ? h('div', { class: 'feed' }, d.lowDisks.slice(0, optn(x, 'count', 8)).map(y => h('a', { class: 'feeditem', href: y.deviceId ? '#/d/' + y.deviceId : '#/devices' }, h('span', { class: 'fwhen' }, y.drive || ''), h('span', { class: 'ftitle' }, y.name || '')))) : h('p', { class: 'muted' }, 'Every drive has enough room.')),
      sessions: x => { const list = sessions.slice(0, optn(x, 'count', 6)); return sec('Remote sessions', h('a', { href: '#/sessions' }, 'All sessions'), list.length ? h('div', { class: 'feed' }, list.map(y => h('a', { class: 'feeditem', href: '#/sessions' }, h('span', { class: 'fwhen' }, fmtAgo(y.started)), h('span', { class: 'ftitle' }, y.deviceName + ' · ' + ({ screen: 'Remote screen', term: 'Terminal', file: 'Files', rdp: 'RDP' }[y.kind] || y.kind)), h('span', { class: 'badge ' + (y.result === 'refused' ? 'critical' : y.result === 'active' ? 'running' : 'done') }, y.result)))) : h('p', { class: 'muted' }, 'No remote sessions yet.')); },
      activity: x => sec('Recent activity', h('a', { href: '#/automation/runs' }, 'All runs'),
        runs.length ? h('div', { class: 'feed' }, runs.slice(0, optn(x, 'count', 7)).map(r => h('a', { class: 'feeditem', href: '#/automation/runs' }, h('span', { class: 'fwhen' }, fmtAgo(r.started)), h('span', { class: 'ftitle' }, r.title), h('span', { class: 'badge ' + (r.status === 'done' ? 'done' : 'running') }, r.status)))) : h('p', { class: 'muted' }, 'Nothing has run yet.')),
      makeup: x => { const m = optv(x, { k: 'show', def: 'both' }); return sec('Makeup', null, h('div', { class: 'makeup' + (m === 'both' ? '' : ' one') }, m !== 'systems' ? h('div', null, h('h4', null, 'Groups'), groups.length ? hbars(groups.map(([k, v]) => ({ label: k, v }))) : h('p', { class: 'muted' }, 'No groups yet')) : null,
        m !== 'groups' ? h('div', null, h('h4', null, 'Systems'), oses.length ? hbars(oses.map(([k, v]) => ({ label: k, v, color: 'var(--text2)' }))) : h('p', { class: 'muted' }, 'No data yet')) : null)); },
      actions: x => { const on = k => optv(x, (DASH_OPTS.actions || []).find(s => s.k === k)); const b = [];
        if (on('scan') && d.total) b.push(actionButton('Scan all PCs', async () => { const r = await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scanning ' + plural(r.results.length, 'PC'), 'ok'); }));
        if (on('add')) b.push(h('a', { class: 'btn', href: '#/enroll' }, icon('download'), 'Add a PC'));
        if (on('alerts')) b.push(h('a', { class: 'btn', href: '#/alerts' }, 'Open alerts'));
        if (on('inbox')) b.push(h('a', { class: 'btn', href: '#/inbox' }, 'Open inbox'));
        if (on('security')) b.push(h('a', { class: 'btn', href: '#/security' }, 'Review findings'));
        if (on('settings')) b.push(h('a', { class: 'btn', href: '#/settings' }, 'Settings'));
        return sec('Quick actions', null, b.length ? h('div', { class: 'row wrap' }, b) : h('p', { class: 'muted' }, 'No buttons chosen. Press Customize, then Options on this widget.')); },
      notes: x => { const t = optv(x, { k: 'text', def: '' }); return sec('Notes', null, t ? h('p', { class: 'dnote' }, t) : h('p', { class: 'muted' }, 'Empty. Press Customize, then Options on this widget to write a note.')); },
    };
    const cur = st.list.find(z => z.id === st.active) || st.list[0];
    const grid = h('div', { class: 'dgrid' }, cur.widgets.length ? cur.widgets.filter(x => x.id !== 'needs' || work.length || !d.total || editing).map(x => h('div', { class: 'dw w-' + x.size + ' h-' + x.h }, R[x.id](x))) : h('p', { class: 'muted' }, 'This dashboard is empty. Press Customize to add widgets.'));
    const ctx = { groups: [...new Set(devs.map(y => y.group).filter(Boolean))].sort(), devs: devs.filter(y => y.approved).sort((a, b) => a.name.localeCompare(b.name)) };
    const custom = editing ? dashPanel(edit, ctx, () => draw(), async () => {
      const clean = { active: edit.active, list: edit.list.map(cleanDash).filter(Boolean) };
      await dashSave(clean); editing = false; edit = null; toast('Layout saved', 'ok'); draw();
    }, () => { editing = false; edit = null; draw(); }) : null;
    const tabs = st.list.length > 1 && !editing ? h('div', { class: 'dtabs', role: 'tablist' }, st.list.map(z => h('button', { class: 'dtab' + (z.id === cur.id ? ' on' : ''), role: 'tab', 'aria-selected': String(z.id === cur.id),
      onclick: () => { const ns = { active: z.id, list: st.list }; S.prefs = Object.assign({}, S.prefs, { dashboards: ns }); draw(); dashSave(ns).catch(() => {}); } }, z.name))) : null;
    clear(host).append(
      cveNotice(d.cve) ? h('div', { style: { marginBottom: '18px' } }, cveNotice(d.cve)) : null,
      editing ? custom : tabs ? h('div', { class: 'dbar' }, tabs) : null,
      grid);
  };
  // a render error must never leave the page spinning
  const safe = () => (editing ? Promise.resolve() : draw()).catch(e => { clear(host).append(h('div', { class: 'notice bad' }, 'Could not draw this page: ' + e.message)); });
  safe(); every(15000, safe);
}
