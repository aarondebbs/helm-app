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
// Home is a set of widgets. Each person chooses which ones show, in what order and how wide; the layout is saved on the
// server with their account, so it follows them to any browser.
const DASH_WIDGETS = {
  needs: { title: 'Needs you', desc: 'Alerts, chats and PCs waiting for approval, with the fix next to each' },
  stats: { title: 'Key numbers', desc: 'PCs online, average security score, open alerts, PCs waiting for approval' },
  reach: { title: 'Reachability', desc: 'How many PCs were reachable, hour by hour, over the last day or week' },
  fleet: { title: 'Fleet', desc: 'One square per PC, lowest security score first' },
  offline: { title: 'Offline PCs', desc: 'The PCs that have been out of contact the longest' },
  disks: { title: 'Low disk space', desc: 'Drives under 15% free' },
  sessions: { title: 'Remote sessions', desc: 'The latest remote screen, terminal and file sessions' },
  activity: { title: 'Recent activity', desc: 'The latest scripts, scans and updates that ran' },
  makeup: { title: 'Makeup', desc: 'PCs by group and by operating system' },
};
const wd = (id, size) => ({ id, size: size || (['needs', 'stats', 'fleet', 'reach'].includes(id) ? 'full' : 'half') });
const DASH_TEMPLATES = [
  { id: 'uptime', name: 'Uptime', note: 'Key numbers, reachability over time, then what needs you', widgets: [wd('stats'), wd('reach'), wd('needs'), wd('fleet')] },
  { id: 'overview', name: 'Overview', note: 'What needs you, the fleet, recent activity', widgets: [wd('needs'), wd('fleet'), wd('activity'), wd('makeup')] },
  { id: 'helpdesk', name: 'Helpdesk', note: 'Chats, offline PCs and remote sessions up front', widgets: [wd('needs'), wd('offline'), wd('sessions'), wd('activity', 'full')] },
  { id: 'security', name: 'Security', note: 'Scores, findings and disk space', widgets: [wd('stats'), wd('fleet'), wd('needs'), wd('disks'), wd('makeup')] },
  { id: 'calm', name: 'Just the essentials', note: 'Only what needs you', widgets: [wd('needs')] },
];
function dashLayout() {
  const saved = S.prefs && S.prefs.dashboard;
  const ok = saved && Array.isArray(saved.widgets) ? saved.widgets.filter(x => DASH_WIDGETS[x.id]).map(x => ({ id: x.id, size: x.size === 'full' ? 'full' : 'half' })) : null;
  return ok && ok.length ? { template: saved.template || 'custom', widgets: ok } : { template: 'overview', widgets: DASH_TEMPLATES[0].widgets.map(x => ({ ...x })) };
}

// A line of how many PCs were reachable, hour by hour. The history builds up from the moment the server starts counting.
function reachChart(u, hours) {
  const pts = (u.fleet || []).filter(p => p.t * 1000 >= Date.now() - hours * 3600e3);
  if (pts.length < 3) return h('p', { class: 'muted' }, 'The history is still building. A line appears after a few hours of counting.');
  const W = 1000, H = 170, t0 = Date.now() - hours * 3600e3, tn = Date.now();
  const lo = Math.max(0, Math.floor((Math.min(...pts.map(p => p.pct)) - 3) / 5) * 5), span = 100 - lo;
  const X = p => (p.t * 1000 - t0) / (tn - t0) * W, Y = v => H - (v - lo) / span * H;
  const d = pts.map((p, i) => (i ? 'L' : 'M') + X(p).toFixed(1) + ',' + Y(p.pct).toFixed(1)).join(' ');
  const ns = 'http://www.w3.org/2000/svg', el = (n, a, t) => { const e = document.createElementNS(ns, n); for (const k in a) e.setAttribute(k, a[k]); if (t) e.textContent = t; return e; };
  const svg = el('svg', { class: 'rchart', viewBox: `-4 -6 ${W + 64} ${H + 34}`, role: 'img', 'aria-label': 'Share of PCs reachable over the last ' + (hours === 24 ? 'day' : 'week') });
  for (let k = 0; k <= 4; k++) { const v = 100 - span * k / 4, y = Y(v); svg.append(el('line', { class: 'gl', x1: 0, x2: W, y1: y, y2: y }), el('text', { x: W + 10, y: y + 4 }, Math.round(v) + '%')); }
  const a = el('path', { class: 'ar', d: d + ` L${X(pts[pts.length - 1]).toFixed(1)},${H} L${X(pts[0]).toFixed(1)},${H}Z` }), l = el('path', { class: 'ln', d, pathLength: 1 });
  svg.append(a, l);
  const fmt = ms => new Date(ms).toLocaleTimeString([], hours === 24 ? { hour: '2-digit', minute: '2-digit' } : { weekday: 'short' });
  [[0, t0], [W / 2, (t0 + tn) / 2], [W, tn]].forEach(([x, ms], i) => svg.append(el('text', { x, y: H + 22, 'text-anchor': i === 0 ? 'start' : i === 2 ? 'end' : 'middle' }, i === 2 ? 'now' : fmt(ms))));
  return svg;
}
function reachWidget(sec) {
  const box = h('div'), seg = h('div', { class: 'seg' });
  let range = 24, u = null;
  const draw = () => { clear(box).append(u ? reachChart(u, range) : h('span', { class: 'spinner' })); [...seg.children].forEach((b, i) => b.classList.toggle('on', [24, 168][i] === range)); };
  [[24, '24 h'], [168, '7 d']].forEach(([n, t]) => seg.append(h('button', { type: 'button', onclick: () => { range = n; draw(); } }, t)));
  draw(); loadUptime().then(x => { u = x; draw(); });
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

function dashPanel(edit, onChange, onSave, onCancel) {
  const ids = edit.widgets.map(x => x.id), hidden = Object.keys(DASH_WIDGETS).filter(k => !ids.includes(k));
  const move = (i, by) => { const j = i + by; if (j < 0 || j >= edit.widgets.length) return; [edit.widgets[i], edit.widgets[j]] = [edit.widgets[j], edit.widgets[i]]; edit.template = 'custom'; onChange(); };
  const row = (x, i) => h('div', { class: 'dwrow' },
    h('div', { class: 'dwname' }, h('b', null, DASH_WIDGETS[x.id].title), h('span', { class: 'muted small-text' }, DASH_WIDGETS[x.id].desc)),
    h('div', { class: 'row tight' },
      h('button', { class: 'small', title: 'Move up', 'aria-label': 'Move ' + DASH_WIDGETS[x.id].title + ' up', disabled: i === 0, onclick: () => move(i, -1) }, '↑'),
      h('button', { class: 'small', title: 'Move down', 'aria-label': 'Move ' + DASH_WIDGETS[x.id].title + ' down', disabled: i === edit.widgets.length - 1, onclick: () => move(i, 1) }, '↓'),
      (() => { const sel = h('select', { 'aria-label': 'Width of ' + DASH_WIDGETS[x.id].title }, h('option', { value: 'full', selected: x.size === 'full' }, 'Full width'), h('option', { value: 'half', selected: x.size !== 'full' }, 'Half width')); sel.addEventListener('change', () => { x.size = sel.value; edit.template = 'custom'; onChange(); }); return sel; })(),
      h('button', { class: 'small', onclick: () => { edit.widgets.splice(i, 1); edit.template = 'custom'; onChange(); } }, 'Hide')));
  return h('div', { class: 'panel dcustom stack' },
    h('div', null, h('h3', { style: { margin: '0 0 4px' } }, 'Customize your Home'), h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Pick a starting layout, then show, hide, reorder and resize. The page below updates as you go. Your layout is saved with your account.')),
    h('div', { class: 'dtemplates' }, DASH_TEMPLATES.map(t => h('button', { class: 'dtpl' + (edit.template === t.id ? ' on' : ''), onclick: () => { edit.template = t.id; edit.widgets = t.widgets.map(x => ({ ...x })); onChange(); } }, h('b', null, t.name), h('span', { class: 'muted small-text' }, t.note)))),
    h('div', { class: 'dwlist' }, edit.widgets.map(row)),
    hidden.length ? h('div', { class: 'row' }, h('span', { class: 'muted' }, 'Add:'), hidden.map(k => h('button', { class: 'small', title: DASH_WIDGETS[k].desc, onclick: () => { edit.widgets.push(wd(k)); edit.template = 'custom'; onChange(); } }, '+ ' + DASH_WIDGETS[k].title))) : null,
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
    const layout = editing ? edit : dashLayout();
    let sessions = [];
    if (layout.widgets.some(x => x.id === 'sessions') || editing) { try { sessions = await api('GET', '/api/sessions?limit=6'); } catch (e) { /* optional */ } }
    if (my !== routeToken) return;
    const work = [];
    for (const c of chat.conversations || []) if (c.unread) work.push({ rank: 2, tone: 'info', title: c.name + ' wrote to you', detail: c.last.text, acts: [h('a', { class: 'btn small primary', href: '#/inbox/' + c.deviceId }, 'Reply')], when: c.last.at });
    for (const p of devs.filter(x => !x.approved)) work.push({ rank: 2, tone: 'warn', title: p.name + ' is waiting for approval', detail: 'Enrolled via "' + (p.via || '?') + '" from ' + p.lastIp,
      acts: [actionButton('Approve', async () => { await api('POST', `/api/devices/${p.id}/approve`, {}); toast('Approved ' + p.name, 'ok'); S.devices = null; draw(); }, 'small primary'), h('a', { class: 'btn small', href: '#/devices' }, 'Review')] });
    for (const a of d.alerts) work.push({ rank: a.severity === 'critical' ? 4 : a.severity === 'warning' ? 3 : 1, tone: a.severity === 'critical' ? 'bad' : a.severity === 'warning' ? 'warn' : 'info', title: a.title,
      detail: [a.deviceName, fmtAgo(a.opened)].filter(Boolean).join(' · '), when: a.opened,
      acts: [a.deviceId ? h('a', { class: 'btn small', href: '#/d/' + a.deviceId }, 'Open PC') : null, actionButton('Dismiss', async () => { await api('POST', `/api/alerts/${a.id}/ack`, {}); draw(); refreshAlertCount(); }, 'small ghost')] });
    work.sort((x, y) => y.rank - x.rank || new Date(y.when || 0) - new Date(x.when || 0));
    const urgent = work.filter(w => w.tone === 'bad').length;
    clear(lead).append(
      d.total === 0 ? h('h1', null, 'Add your first PC.') : work.length ? h('h1', null, h('span', { class: 'sdot ' + (urgent ? 'bad' : 'warn') }), work.length === 1 ? 'One thing needs you.' : work.length + ' things need you.') : h('h1', null, h('span', { class: 'sdot ok' }), 'Nothing needs you.'),
      h('p', { class: 'leadsub' }, d.total ? [plural(d.total, 'PC'), d.online + ' online', d.scored ? 'average security score ' + d.avgScore : 'not scanned yet'].join(' · ') + (urgent ? '. ' + urgent + ' urgent.' : '.') : 'Create an enrollment token, install the agent on a PC, and this page shows how the fleet is doing.'),
      h('div', { class: 'row', style: { marginTop: '14px' } }, d.total ? actionButton('Scan all PCs', async () => { const r = await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scanning ' + plural(r.results.length, 'PC'), 'ok'); }) : h('a', { class: 'btn primary', href: '#/enroll' }, icon('download'), 'Download agent'),
        d.scored ? h('a', { class: 'btn', href: '#/security' }, 'Review findings') : null));
    const runs = d.runs || [];
    const groups = Object.entries(d.groups).sort((a, b) => b[1] - a[1]), oses = Object.entries(d.os).sort((a, b) => b[1] - a[1]);
    const sec = (title, link, body) => h('section', { class: 'sec' }, h('h2', null, title, link || null), body);
    const R = {
      needs: () => work.length ? sec('Needs you', null, h('div', null, h('div', { class: 'work' }, work.map(w => h('div', { class: 'wrow ' + w.tone },
        h('span', { class: 'edge' }), h('div', { class: 'wmain' }, h('b', null, w.title), w.detail ? h('span', { class: 'muted small-text' }, w.detail) : null), h('div', { class: 'wacts' }, w.acts)))),
        d.lowDisks.length ? h('p', { class: 'muted small-text', style: { marginTop: '10px' } }, plural(d.lowDisks.length, 'drive') + ' under 15% free: ' + d.lowDisks.slice(0, 4).map(x => (x.name || '') + (x.drive ? ' ' + x.drive : '')).filter(Boolean).join(', ')) : null))
        : sec('Needs you', null, h('p', { class: 'muted' }, d.total ? 'Nothing needs you right now.' : 'Add your first PC to get started.')),
      stats: () => sec('Key numbers', null, h('div', { class: 'kpis' },
        kpiTile('PCs online', d.online + ' of ' + d.total, null, '#/devices'),
        kpiTile('Average security score', d.scored ? d.avgScore : 'not scanned', d.scored ? plural(d.scored, 'PC') + ' scanned' : null, '#/security'),
        kpiTile('Open alerts', d.alerts.length, urgent ? urgent + ' urgent' : null, '#/alerts'),
        kpiTile('Waiting for approval', devs.filter(x => !x.approved).length, null, '#/devices'))),
      reach: () => d.total ? reachWidget(sec) : sec('Reachability', null, h('p', { class: 'muted' }, 'Add a PC to see how often it is reachable.')),
      fleet: () => d.total ? sec('Fleet', h('small', null, 'lowest security score first'), fleetCells(devs)) : sec('Fleet', null, h('p', { class: 'muted' }, 'No PCs yet.')),
      offline: () => { const off = devs.filter(x => x.approved && !x.online).sort((x, y) => new Date(x.lastSeen || 0) - new Date(y.lastSeen || 0)).slice(0, 6);
        return sec('Offline PCs', h('a', { href: '#/devices' }, 'All PCs'), off.length ? h('div', { class: 'feed' }, off.map(x => h('a', { class: 'feeditem', href: '#/d/' + x.id }, h('span', { class: 'fwhen' }, x.lastSeen ? fmtAgo(x.lastSeen) : 'never'), h('span', { class: 'ftitle' }, x.name)))) : h('p', { class: 'muted' }, 'Every PC is online.')); },
      disks: () => sec('Low disk space', null, d.lowDisks.length ? h('div', { class: 'feed' }, d.lowDisks.slice(0, 8).map(x => h('a', { class: 'feeditem', href: x.deviceId ? '#/d/' + x.deviceId : '#/devices' }, h('span', { class: 'fwhen' }, x.drive || ''), h('span', { class: 'ftitle' }, x.name || '')))) : h('p', { class: 'muted' }, 'Every drive has enough room.')),
      sessions: () => sec('Remote sessions', h('a', { href: '#/sessions' }, 'All sessions'), sessions.length ? h('div', { class: 'feed' }, sessions.map(x => h('a', { class: 'feeditem', href: '#/sessions' }, h('span', { class: 'fwhen' }, fmtAgo(x.started)), h('span', { class: 'ftitle' }, x.deviceName + ' · ' + ({ screen: 'Remote screen', term: 'Terminal', file: 'Files', rdp: 'RDP' }[x.kind] || x.kind)), h('span', { class: 'badge ' + (x.result === 'refused' ? 'critical' : x.result === 'active' ? 'running' : 'done') }, x.result)))) : h('p', { class: 'muted' }, 'No remote sessions yet.')),
      activity: () => sec('Recent activity', h('a', { href: '#/automation/runs' }, 'All runs'),
        runs.length ? h('div', { class: 'feed' }, runs.slice(0, 7).map(r => h('a', { class: 'feeditem', href: '#/automation/runs' }, h('span', { class: 'fwhen' }, fmtAgo(r.started)), h('span', { class: 'ftitle' }, r.title), h('span', { class: 'badge ' + (r.status === 'done' ? 'done' : 'running') }, r.status)))) : h('p', { class: 'muted' }, 'Nothing has run yet.')),
      makeup: () => sec('Makeup', null, h('div', { class: 'makeup' }, h('div', null, h('h4', null, 'Groups'), groups.length ? hbars(groups.map(([k, v]) => ({ label: k, v }))) : h('p', { class: 'muted' }, 'No groups yet')),
        h('div', null, h('h4', null, 'Systems'), oses.length ? hbars(oses.map(([k, v]) => ({ label: k, v, color: 'var(--text2)' }))) : h('p', { class: 'muted' }, 'No data yet')))),
    };
    const grid = h('div', { class: 'dgrid' }, layout.widgets.map(x => h('div', { class: 'dw ' + (x.size === 'full' ? 'w-full' : 'w-half') }, R[x.id]())));
    const custom = editing ? dashPanel(edit, () => draw(), async () => {
      await api('PUT', '/api/prefs', { dashboard: { template: edit.template, widgets: edit.widgets } });
      S.prefs = Object.assign({}, S.prefs, { dashboard: { template: edit.template, widgets: edit.widgets } }); editing = false; edit = null; toast('Layout saved', 'ok'); draw();
    }, () => { editing = false; edit = null; draw(); }) : null;
    const openCustom = h('button', { class: 'small ghost customize', onclick: () => { editing = true; edit = JSON.parse(JSON.stringify(dashLayout())); draw(); } }, 'Customize');
    clear(host).append(
      cveNotice(d.cve) ? h('div', { style: { marginBottom: '18px' } }, cveNotice(d.cve)) : null,
      editing ? custom : h('div', { class: 'dbar' }, openCustom),
      grid);
  };
  // a render error must never leave the page spinning
  const safe = () => (editing ? Promise.resolve() : draw()).catch(e => { clear(host).append(h('div', { class: 'notice bad' }, 'Could not draw this page: ' + e.message)); });
  safe(); every(15000, safe);
}
