'use strict';
/* Modules (remote management, antivirus, threat detection), device onboarding, the device side pane and the antivirus page.
   Loaded after device.js. */

const MODULES = [
  { key: 'rmm', name: 'Remote management', tag: 'Also called RMM', text: 'Remote screen, files, terminal, software and system updates, services and chat with the person at the PC.' },
  { key: 'av', name: 'Antivirus', tag: 'Malware protection', text: 'Scans, daily threat-intelligence updates, threat history. Uses Microsoft Defender, ClamAV or XProtect and keeps them current.' },
  { key: 'edr', name: 'Threat detection', tag: 'Also called EDR', text: 'Watches programs, connections and start-up items, flags what looks suspicious, and has one-click network isolation.' },
];
const PRESETS = [['Remote management only', ['rmm']], ['Remote management + Antivirus', ['rmm', 'av']], ['Antivirus + Threat detection', ['av', 'edr']], ['Everything', ['rmm', 'av', 'edr']]];
const modName = k => (MODULES.find(x => x.key === k) || {}).name || k;
const hasMod = (d, m) => (d.modules || []).includes(m);

// A pick-your-plan control: three cards that switch on and off. get() returns the chosen module keys.
function modulePicker(initial) {
  const on = new Set(initial || ['rmm']);
  const wrap = h('div', { class: 'stack' });
  const cards = h('div', { class: 'modgrid' });
  const draw = () => {
    clear(cards).append(MODULES.map(m => {
      const box = h('input', { type: 'checkbox', checked: on.has(m.key), onchange: e => { e.target.checked ? on.add(m.key) : on.delete(m.key); draw(); } });
      return h('label', { class: 'modcard' + (on.has(m.key) ? ' on' : '') }, box,
        h('span', { class: 'modname' }, h('b', null, m.name), h('span', { class: 'muted small-text' }, m.tag)),
        h('span', { class: 'modtext' }, m.text), h('span', { class: 'modtick', 'aria-hidden': 'true' }, on.has(m.key) ? '✓' : ''));
    }));
  };
  draw();
  wrap.append(h('div', { class: 'row tight' }, h('span', { class: 'muted small-text' }, 'Quick pick:'), PRESETS.map(([l, v]) => h('button', { type: 'button', class: 'small ghost', onclick: () => { on.clear(); v.forEach(x => on.add(x)); draw(); } }, l))), cards);
  return { node: wrap, get: () => MODULES.map(m => m.key).filter(k => on.has(k)) };
}

// ---------- onboarding ----------
function onboardPanel(dev, onDone) {
  const hello = dev.hello || {};
  const name = h('input', { type: 'text', value: dev.name, maxLength: 80 });
  const group = h('input', { type: 'text', value: dev.group || '', maxLength: 40, placeholder: 'e.g. Reception' });
  const tags = h('input', { type: 'text', value: (dev.tags || []).join(', '), placeholder: 'laptop, vip' });
  let planId = 'rmm';
  const pick = { node: h('div', null, h('span', { class: 'spinner' })) };
  api('GET', '/api/plans').then(r => { clear(pick.node).append(planPicker(r.plans, planId, p => { planId = p.id; })); }).catch(e => { clear(pick.node).append(h('div', { class: 'notice bad' }, e.message)); });
  const go = actionButton('Finish setup', async () => {
    if (!planId) throw new Error('Choose a plan.');
    await api('POST', `/api/devices/${dev.id}/onboard`, { planId, name: name.value, group: group.value, tags: parseTags(tags.value) });
    S.devices = null; toast(name.value.trim() + ' is set up', 'ok'); onDone();
  }, 'primary');
  return h('div', { class: 'onboard stack' },
    h('div', { class: 'row', style: { gap: '14px' } }, deviceArt(dev, 56), h('div', null, h('h2', { style: { margin: 0 } }, 'A new PC has connected'),
      h('div', { class: 'muted' }, [hello.hostname || dev.name, osText(dev), dev.lastIp].filter(Boolean).join(' · ')))),
    h('div', { class: 'notice' }, 'This PC is connected but cannot be managed until you choose a plan. You can change the plan, or any of its settings for this PC, later.'),
    h('h3', { style: { margin: '6px 0 0' } }, '1. Choose a plan'), pick.node,
    h('h3', { style: { margin: '6px 0 0' } }, '2. Name it (optional)'),
    h('div', { class: 'row' }, h('label', { class: 'field', style: { flex: 2 } }, h('span', null, 'Display name'), name), h('label', { class: 'field' }, h('span', null, 'Group'), group), h('label', { class: 'field' }, h('span', null, 'Tags'), tags)),
    h('div', { class: 'row' }, go, actionButton('Not mine: remove it', async () => {
      if (!(await confirmDialog('Remove ' + dev.name + '? The agent on it loses access to this console.', 'Remove', true))) return;
      await api('DELETE', '/api/devices/' + dev.id); S.devices = null; location.hash = '#/devices';
    }, 'danger')));
}

// ---------- the device side pane ----------
// The first group has no heading: it holds what is used most. A third entry names the modules that unlock an item (any of them).
const SECTIONS = [
  ['', [['overview', 'Overview'], ['screen', 'Remote screen', ['rmm']], ['chat', 'Chat', ['rmm']], ['files', 'Files', ['rmm']]]],
  ['Manage', [['terminal', 'Terminal', ['rmm']], ['software', 'Software', ['rmm']], ['updates', 'Updates', ['rmm']], ['services', 'Services', ['rmm']], ['processes', 'Processes', ['rmm', 'edr']], ['events', 'Event logs', ['rmm', 'edr']], ['tools', 'Tools', ['rmm']]]],
  ['Protect', [['security', 'Findings'], ['antivirus', 'Antivirus', ['av']], ['edr', 'Threat detection', ['edr']], ['control', 'USB and programs']]],
  ['This PC', [['jobs', 'History'], ['plan', 'Plan']]],
];
function sectionsFor(dev) {
  if (!dev.approved || !dev.onboarded) return [['', [['overview', 'Choose a plan']]]];
  const unix = isLinux(dev);
  return SECTIONS.map(([g, items]) => [g, items.filter(([k, , need]) => (!need || need.some(m => hasMod(dev, m))) && !(k === 'screen' && osKey(dev) === 'linux')).map(([k, l]) => [k, unix && k === 'events' ? 'Logs' : l])]).filter(([, items]) => items.length);
}

// Terminal and remote screen run in a browser tab of their own, so the pane stays usable next to them.
const SESSION_TABS = ['terminal', 'screen'];
function sessionLauncher(body, dev, id, kind) {
  const label = kind === 'screen' ? 'remote screen' : 'terminal';
  body.append(h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, kind === 'screen' ? 'Remote screen' : 'Terminal'),
    h('p', { class: 'muted', style: { margin: 0 } }, 'The ' + label + ' opens in its own browser tab, so you can keep this pane open beside it.'),
    h('div', null, h('a', { class: 'btn primary', href: `#/session/${id}/${kind}`, target: '_blank', rel: 'noopener' }, 'Open ' + label + ' in a new tab ↗'))));
}

// The status bar at the bottom of a PC's pane: the app in use there. Helm asks only while this pane is open and visible.
// Linux does not say which app is in use, and an older agent does not know the question; then there is no bar.
function appInUse(dev, id) {
  const text = h('b'), bar = h('div', { class: 'dstatus hidden' }, h('span', { class: 'dsico', 'aria-hidden': 'true' }), h('span', { class: 'dslabel' }, 'Active app'), text);
  if (S.role === 'viewer') return bar;
  let timer = 0, over = false;
  const ask = async () => {
    const d = dev(); let wait = 2500;
    if (!d.online || !d.approved || !d.onboarded || !hasMod(d, 'rmm') || osKey(d) === 'linux') bar.classList.add('hidden');
    else if (!document.hidden) {
      try {
        const { res, data } = await rawFetch('POST', `/api/devices/${id}/focus`, {});
        if (over) return;
        if (res.ok) {
          const t = data.secure ? 'Sign-in or lock screen' : data.app || 'No app';
          if (text.textContent !== t) text.textContent = text.title = t;
          bar.classList.toggle('quiet', data.secure || !data.app); bar.classList.remove('hidden');
        } else { bar.classList.add('hidden'); if (res.status === 401 || res.status === 403) return; wait = 20000; }
      } catch (e) { bar.classList.add('hidden'); wait = 10000; }
    }
    if (!over) timer = setTimeout(ask, wait);
  };
  onLeave(() => { over = true; clearTimeout(timer); });
  ask();
  return bar;
}

// The buttons of a PC's page that do not fit on a phone.
async function moreDialog(dev, acts) {
  const fn = await modal(dev.name, close => h('div', { class: 'stack morelist' }, acts.map(([l, f]) => h('button', { type: 'button', onclick: () => close(f) }, l))), [{ label: 'Close', value: null }]);
  if (fn) { try { await fn(); } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); } }
}

let PANE = null; // { id, tab, dev, base }

const TAB_FN = () => ({ overview: tabOverview, updates: tabUpdates, processes: tabProcesses, services: tabServices, terminal: (b, d, i) => sessionLauncher(b, d, i, 'terminal'), files: tabFiles, chat: tabChat, screen: (b, d, i) => sessionLauncher(b, d, i, 'screen'),
  events: tabEvents, tools: tabTools, jobs: tabJobs, security: tabSecurity, software: tabSoftware, antivirus: tabAntivirus, edr: tabEdr, plan: tabPlan, control: tabControl });

// Called by the router on a hash change: when the pane for this PC is already open, only the section changes.
window.paneSwitch = (id, tab) => {
  if (!PANE || PANE.id !== id || !document.querySelector('.dpane')) return false;
  PANE.tab = tab; PANE.redraw(true);
  return true;
};

async function openDevicePane(id, tab) {
  tab = tab || 'overview';
  viewDevices(); // the PC list stays behind the pane
  const root = $('#app');
  const scrim = h('div', { class: 'dscrim', onclick: () => { location.hash = '#/devices'; } });
  const pane = h('aside', { class: 'dpane', role: 'dialog', 'aria-label': 'PC details', 'data-id': id }, h('div', { class: 'dloading' }, h('span', { class: 'spinner' })));
  root.append(scrim, pane);
  const onKey = e => { if (e.key === 'Escape' && !document.querySelector('#modal-root > *')) location.hash = '#/devices'; };
  document.addEventListener('keydown', onKey);
  const my = routeToken;
  let dev;
  try { dev = await api('GET', '/api/devices/' + id); } catch (e) { clear(pane).append(h('div', { class: 'panel' }, 'Could not load this PC: ' + e.message)); return; }
  if (my !== routeToken) return;

  const head = h('div', { class: 'dhead' }), nav = h('nav', { class: 'dnav', 'aria-label': 'Sections' }), main = h('div', { class: 'dmain' });
  const st = { id, tab, dev, base: 0 };
  PANE = st;
  const reload = async () => { st.dev = await api('GET', '/api/devices/' + id); drawHead(); if (st.tab === 'overview') st.redraw(true); };
  const drawHead = () => {
    const s = st.dev, may = s.approved && S.role !== 'viewer';
    // buttons in a wide pane; on a phone they are behind More
    const acts = [
      may && s.online ? ['Scan now', async () => { await api('POST', `/api/devices/${id}/scan`, {}); toast('Security scan started', 'ok'); location.hash = `#/d/${id}/security`; }] : null,
      may ? [s.maintenance ? 'End maintenance' : 'Maintenance', async () => { if (await maintenanceDialog(st.dev)) await reload(); }] : null,
      may ? ['Edit', async () => { if (await editDialog(st.dev)) await reload(); }] : null].filter(Boolean);
    clear(head).append(
      h('div', { class: 'row spread', style: { flexWrap: 'nowrap', alignItems: 'flex-start' } },
        h('div', { class: 'row', style: { gap: '12px', flexWrap: 'nowrap', minWidth: 0 } }, deviceArt(s, 44),
          h('div', { style: { minWidth: 0 } }, h('h2', { class: 'dtitle' }, s.name),
            h('div', { class: 'row tight' }, deviceChip(s), vendorChip(s), scoreBadge(s.security), s.group ? h('span', { class: 'tag group' }, s.group) : null, tagNodes(s.tags)))),
        h('div', { class: 'row tight', style: { flexWrap: 'nowrap' } },
          acts.map(([l, fn]) => actionButton(l, fn, 'small dact')),
          s.approved && s.onboarded && (hasMod(s, 'rmm') || !s.online) && S.role !== 'viewer' ? h('button', { class: 'small dpower', 'aria-label': 'Power', title: 'Restart, shut down, sleep and more', onclick: () => powerDialog(st.dev) }, icon('power'), h('span', null, 'Power')) : null,
          acts.length ? h('button', { class: 'dmore', 'aria-label': 'More', title: 'More', onclick: () => moreDialog(st.dev, acts) }, icon('more')) : null,
          h('button', { class: 'ghost icon', 'aria-label': 'Close', title: 'Close (Esc)', onclick: () => { location.hash = '#/devices'; } }, '✕'))),
      awayNotice(s), maintenanceNotice(s.maintenance));
  };
  const drawNav = () => {
    clear(nav).append(sectionsFor(st.dev).map(([g, items]) => h('div', { class: 'dgroup' }, g ? h('div', { class: 'dgname' }, g) : null,
      items.map(([k, l]) => SESSION_TABS.includes(k)
        ? h('a', { href: `#/session/${id}/${k}`, target: '_blank', rel: 'noopener', class: 'newtab' }, l, h('span', { class: 'ext', 'aria-hidden': 'true' }, '↗'))
        : h('a', { href: `#/d/${id}/${k}`, class: st.tab === k ? 'active' : '', 'aria-current': st.tab === k ? 'page' : null }, l)))));
    // on a phone the menu is one row that scrolls sideways: keep the open section in view
    const on = nav.querySelector('.active');
    if (on && nav.scrollWidth > nav.clientWidth) nav.scrollLeft = on.offsetLeft - nav.offsetLeft - (nav.clientWidth - on.offsetWidth) / 2;
  };
  const drawBody = () => {
    const fresh = h('div', { class: 'dbody-in' });
    main.replaceChildren(fresh);
    if (!st.dev.approved || !st.dev.onboarded) { fresh.append(onboardPanel(st.dev, async () => { st.dev = await api('GET', '/api/devices/' + id); st.tab = 'overview'; location.hash = `#/d/${id}`; st.redraw(true); })); return; }
    const sec = sectionsFor(st.dev).flatMap(([, items]) => items.map(([k]) => k));
    if (!sec.includes(st.tab)) { fresh.append(h('div', { class: 'panel' }, emptyState('🔒', 'Not part of this PC’s plan', 'Add the module under Plan & modules to use it.', h('a', { class: 'btn', href: `#/d/${id}/plan` }, 'Plan & modules')))); return; }
    const fn = TAB_FN()[st.tab];
    if (!fn) { fresh.append('Unknown section'); return; }
    fn(fresh, st.dev, id);
  };
  st.redraw = tabOnly => {
    if (tabOnly) { cleanups.splice(st.base).forEach(f => { try { f(); } catch (e) { /* ignore */ } }); }
    drawNav(); drawBody();
    if (!tabOnly) drawHead();
    main.scrollTop = 0;
  };
  clear(pane).append(head, h('div', { class: 'dbody' }, nav, main), appInUse(() => st.dev, id));
  requestAnimationFrame(() => pane.classList.add('in'));

  const t = setInterval(async () => {
    try {
      const d = await api('GET', '/api/devices/' + id);
      const flip = d.online !== st.dev.online || d.approved !== st.dev.approved || JSON.stringify([d.modules, d.maintenance, d.away]) !== JSON.stringify([st.dev.modules, st.dev.maintenance, st.dev.away]);
      st.dev = d; if (flip) { drawHead(); drawNav(); }
    } catch (e) { /* ignore */ }
  }, 6000);
  onLeave(() => { clearInterval(t); document.removeEventListener('keydown', onKey); PANE = null; });
  st.base = cleanups.length; // everything registered after this belongs to the open section
  drawHead(); drawNav(); drawBody();
}

// Replace the top-tab device page with the side pane.
route(/^\/d\/([^/]+)(?:\/([a-z]+))?$/, (id, tab) => openDevicePane(id, tab));
routes.splice(routes.findIndex(r => r[1] === viewDevice), 1); // the old full-page route goes away

// ---------- Antivirus tab ----------
// Installs whatever the PC's plan needs (antivirus engine, firewall tool) and shows what happened.
function setupButton(dev, id, mods, after) {
  const out = h('pre', { class: 'out hidden' });
  const btn = actionButton('Set up components', async () => {
    if (!dev.online) throw new Error('This PC is offline.');
    out.classList.remove('hidden'); out.textContent = 'Working… installing can take a few minutes.';
    let r; try { r = await runCmd(id, 'module.install', { modules: mods, fastStartupOff: !!(dev.opts && dev.opts.fastStartupOff), linuxRealtime: !!(dev.opts && dev.opts.linuxRealtime) }, { wait: 3000, onProgress: j => { out.textContent = (j.progress || []).slice(-4).join('\n') || 'Working…'; }, keepAlive: true }); } catch (e) { out.textContent = /unknown command/i.test(e.message) ? 'This PC runs an older agent that cannot install components yet. Update it first (Settings → Updates → Update PCs now), then try again.' : e.message; return; }
    const comps = ((r && r.result) || r || {}).components || [];
    out.textContent = comps.map(c => (c.ok ? 'Ready: ' : 'Problem: ') + modName(c.module) + '\n  ' + (c.steps || []).join('\n  ') + (c.note ? '\n  ' + c.note : '')).join('\n') || 'Nothing to do.';
    if (after) after();
  });
  return h('div', { class: 'stack' }, h('div', { class: 'row tight' }, btn, h('span', { class: 'muted' }, 'Helm does this by itself when a plan is chosen. Use this to retry.')), out);
}

async function tabAntivirus(body, dev, id) {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  body.append(box);
  if (dev.online) body.append(setupButton(dev, id, ['av'], () => setTimeout(() => load(), 1500)));
  const load = async () => {
    let rows; try { rows = (await api('GET', '/api/av')).rows; } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const row = rows.find(r => r.id === id) || {};
    if (row.setupLeft && row.setupLeft.length && row.setupFails >= 5) body.prepend(h('div', { class: 'notice bad' }, 'Automatic setup of ' + row.setupLeft.map(modName).join(', ') + ' failed ' + row.setupFails + ' times and Helm has stopped retrying. Open Plan & modules and press Set up components to see why.'));
    const sigLine = [row.engine, row.signatures && row.signatures.slice(0, 60)].filter(Boolean).join(' · ') || 'not read yet';
    const chip = { current: ['ok', 'Up to date'], stale: ['bad', 'Out of date'], missing: ['bad', 'No engine'], unknown: ['warn', 'Checking'], error: ['bad', 'Error'] }[row.state || 'unknown'];
    const threats = h('div'), out = h('pre', { class: 'out hidden' });
    const scanBtn = (label, kind, cls) => actionButton(label, async () => {
      if (!dev.online) throw new Error('This PC is offline.');
      out.classList.remove('hidden'); out.textContent = 'Scanning… this can take a while.';
      try { const r = await runCmd(id, 'av.scan', { kind }, { wait: 80, onProgress: j => { out.textContent = (j.progress || []).slice(-3).join('\n') || 'Scanning…'; }, keepAlive: true });
        out.textContent = r && r.infected ? (r.infected.length ? r.infected.join('\n') : 'Scan finished. No threats found.') : 'Scan finished.' + (r && r.recent && r.recent.length ? ' Recent detections are listed below.' : ' No threats found.'); loadThreats(); }
      catch (e) { out.textContent = e.message; throw e; }
    }, cls);
    const path = h('input', { type: 'text', placeholder: isLinux(dev) ? '/home/user/Downloads' : 'C:\\Users\\Public\\Downloads', style: { flex: 1, minWidth: '14em', fontFamily: 'var(--mono)' } });
    const loadThreats = async () => {
      if (!dev.online) { clear(threats).append(h('p', { class: 'muted' }, 'Offline.')); return; }
      try { const r = await runCmd(id, 'av.threats', {}, { wait: 40 }); const l = Array.isArray(r) ? r : (r ? [r] : []);
        clear(threats).append(table(['When', 'Threat', 'Where', 'Result'].map(x => ({ label: x })), l.map(t => h('tr', null, h('td', null, t.InitialDetectionTime ? fmtTime(t.InitialDetectionTime) : ''), h('td', null, String(t.ThreatID || '')), h('td', null, [].concat(t.Resources || []).join(', ').slice(0, 120)), h('td', null, t.ActionSuccess ? 'Cleaned' : 'Needs attention'))), { empty: isLinux(dev) && row.engine !== 'Microsoft Defender' ? 'ClamAV reports threats when a scan finds them (shown above).' : 'No threats recorded.' })); }
      catch (e) { clear(threats).append(h('p', { class: 'muted' }, e.message)); }
    };
    clear(box).append(
      h('div', { class: 'panel stack' }, h('div', { class: 'row spread' }, h('h3', { style: { margin: 0 } }, 'Protection'), h('span', { class: 'chip ' + chip[0] }, chip[1])),
        h('dl', { class: 'kv' }, h('dt', null, 'Engine'), h('dd', null, sigLine),
          h('dt', null, 'Real-time protection'), h('dd', null, row.enabled ? (row.realtime ? 'On' : 'Off') : 'Not available', !row.realtime && row.enabled ? h('span', { class: 'muted' }, /clam/i.test(row.engine || '') ? '  ClamAV only scans when asked. Run a scan, or ask for real-time protection to be added.' : '  Helm turns it back on at every update. If it stays off, Windows or another security product is blocking it.') : null),
          h('dt', null, 'Intelligence updated'), h('dd', null, row.updatedAt && row.updatedAt.indexOf('0001') !== 0 ? fmtAgo(row.updatedAt) + ' (Helm updates it every day)' : 'Not yet'),
          row.hint ? [h('dt', null, 'Note'), h('dd', null, row.hint)] : null),
        row.err ? h('div', { class: 'notice bad' }, row.err) : null,
        h('div', { class: 'row' }, actionButton('Update intelligence now', async () => { await runCmd(id, 'av.update', {}, { wait: 80, keepAlive: true }); await runCmd(id, 'av.status', {}, { wait: 40 }); toast('Updated', 'ok'); load(); }, 'primary'), actionButton('Recheck', async () => { await runCmd(id, 'av.status', {}, { wait: 40 }); load(); }))),
      h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Scan'),
        h('div', { class: 'row' }, scanBtn('Quick scan', 'quick', 'primary'), scanBtn('Full scan', 'full')),
        h('div', { class: 'row', style: { flexWrap: 'nowrap' } }, path, actionButton('Scan this folder', async () => { if (!path.value.trim()) throw new Error('Type a folder first.'); const r = await runCmd(id, 'av.scan', { kind: 'path', path: path.value.trim() }, { wait: 80, keepAlive: true }); out.classList.remove('hidden'); out.textContent = r && r.infected ? (r.infected.join('\n') || 'No threats found.') : 'Scan finished.'; })),
        out),
      h('div', { class: 'panel' }, h('h3', null, 'Threat history'), threats));
    loadThreats();
  };
  load();
}

// ---------- threat detection tab ----------
function tabEdr(body, dev, id) {
  if (!needOnline(dev, body)) return;
  body.append(setupButton(dev, id, ['edr']));
  const iso = h('div'), view = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const mins = h('select', null, [[30, '30 minutes'], [120, '2 hours'], [480, '8 hours'], [1440, '24 hours']].map(([v, l]) => h('option', { value: v, selected: v === 120 }, l)));
  const snap = async () => {
    clear(view).append(h('span', { class: 'spinner' }));
    try {
      const r = await runCmd(id, 'edr.snapshot', {}, { wait: 80, keepAlive: true });
      const flagged = (r.processes || []).filter(p => p.flags && p.flags.length), conns = (r.connections || []);
      const listen = conns.filter(c => c.state === 'Listen'), est = conns.filter(c => c.state !== 'Listen');
      clear(iso).append(r.isolated ? h('div', { class: 'notice bad row spread' }, h('span', null, h('b', null, 'This PC is isolated.'), ' It can only reach the Helm server.'), actionButton('Release now', async () => { await runCmd(id, 'edr.release', {}, { wait: 60 }); toast('Released', 'ok'); snap(); }, 'primary'))
        : h('div', { class: 'row' }, h('label', null, 'Isolate for ', mins), actionButton('Isolate this PC', async () => {
          if (!(await confirmDialog('Cut ' + dev.name + ' off from every network except this console? Use this when it may be infected. It releases itself after the time you chose.', 'Isolate', true))) return;
          await ensureStepUp(); await runCmd(id, 'edr.isolate', { minutes: Number(mins.value) }, { wait: 80 }); toast('Isolated', 'ok'); snap();
        }, 'danger')));
      clear(view).append(
        h('div', { class: 'row' }, h('span', { class: 'chip ' + (flagged.length ? 'bad' : 'ok') }, flagged.length ? flagged.length + (flagged.length === 1 ? ' process' : ' processes') + ' flagged' : 'Nothing suspicious found'), h('span', { class: 'muted small-text' }, `${r.total} processes · ${listen.length} listening ports · ${est.length} connections · checked just now`), actionButton('Check again', async () => snap(), 'small')),
        h('div', { class: 'panel flush' }, h('div', { class: 'phead' }, h('h3', null, 'Flagged processes')),
          table(['Process', 'PID', 'Why', 'Path'].map(x => ({ label: x })), flagged.map(p => h('tr', null, h('td', null, p.name), h('td', { class: 'num' }, p.pid), h('td', null, p.flags.join('; ')), h('td', { title: p.cmdline || '' }, (p.path || '').slice(0, 90)))), { empty: 'No flags. Flags cover programs running from temp or download folders, deleted executables, look-alike system names, encoded PowerShell and reverse-shell patterns.' })),
        h('div', { class: 'panel flush' }, h('div', { class: 'phead' }, h('h3', null, 'Network')),
          table(['Process', 'Local', 'Remote', 'State'].map(x => ({ label: x })), conns.slice(0, 200).map(c => h('tr', null, h('td', null, c.proc || c.pid || ''), h('td', null, c.local), h('td', null, c.remote || ''), h('td', null, c.state))), { empty: 'No connections' })),
        h('div', { class: 'panel flush' }, h('div', { class: 'phead' }, h('h3', null, 'Start-up and persistence'), h('span', { class: 'sub' }, 'Things that run again after a restart')),
          table([{ label: 'Entry' }], (r.persistence || []).slice(0, 300).map(x => h('tr', null, h('td', null, x))), { empty: 'Nothing found' })));
    } catch (e) { clear(view).append(h('div', { class: 'notice bad' }, e.message)); }
  };
  body.append(h('div', { class: 'stack' }, iso, view));
  snap();
}

// ---------- Plan & modules tab ----------
function tabPlan(body, dev, id) {
  const host = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  body.append(host);
  const legacyPanels = body => {
  {
    const os = String((dev.hello && dev.hello.os) || '').toLowerCase(), o = Object.assign({}, dev.opts || {});
    const fs = h('input', { type: 'checkbox', checked: !!o.fastStartupOff }), rt = h('input', { type: 'checkbox', checked: !!o.linuxRealtime });
    if (os === 'windows' || os === 'linux') body.append(h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'PC options'),
      os === 'windows' ? h('label', { class: 'row', style: { flexWrap: 'nowrap', alignItems: 'flex-start' } }, fs, h('span', null, h('b', null, 'Turn Windows Fast Startup off'), h('span', { class: 'muted' }, '  Lets Wake-on-LAN wake this PC from a full shutdown. Start-up can be a little slower.'))) : null,
      os === 'linux' ? h('label', { class: 'row', style: { flexWrap: 'nowrap', alignItems: 'flex-start' } }, rt, h('span', null, h('b', null, 'Real-time antivirus (ClamAV on-access)'), h('span', { class: 'muted' }, '  Scans files in /home and /tmp when they are opened. Uses about 1 GB of memory, so leave it off on small PCs; scheduled scans cover those.'))) : null,
      actionButton('Save options', async () => { await api('POST', `/api/devices/${id}/options`, { fastStartupOff: fs.checked, linuxRealtime: rt.checked }); dev.opts = { fastStartupOff: fs.checked, linuxRealtime: rt.checked }; S.devices = null; toast(dev.online ? 'Saved. Applying it on the PC now.' : 'Saved. It is applied when the PC next connects.', 'ok'); })));
  }
  {
    // The installer's tray and support settings, for a PC that is already onboarded. The look comes from the console's branding.
    const pr = dev.profile || {};
    const sup = h('input', { type: 'text', maxLength: 200, value: pr.supportText || '', placeholder: 'e.g. IT desk: it@example.com, ext 4400' });
    const tray = h('input', { type: 'checkbox', checked: !pr.hideTray }), btn = h('input', { type: 'checkbox', checked: !pr.noSupportBtn });
    body.append(h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Agent settings'),
      h('p', { class: 'muted', style: { margin: 0 } }, 'The settings you can also choose in the installer. The colour comes from Settings > Look > Brand colour. Changes reach this PC right away when it is online, or when it next connects.'),
      h('label', { class: 'field' }, h('span', null, 'Support contact'), sup, h('span', { class: 'hint' }, 'Shown in the tray menu and flyout on the PC.')),
      h('label', { class: 'row', style: { flexWrap: 'nowrap', alignItems: 'flex-start' } }, tray, h('span', null, h('b', null, 'Show the Helm icon in the tray'), h('span', { class: 'muted' }, '  The icon next to the clock, with the connection status and the support contact.'))),
      h('label', { class: 'row', style: { flexWrap: 'nowrap', alignItems: 'flex-start' } }, btn, h('span', null, h('b', null, 'Show the Request support button'), h('span', { class: 'muted' }, '  Lets the person at the PC ask you for help from the tray.'))),
      actionButton('Save agent settings', async () => {
        const r = await api('POST', `/api/devices/${id}/agent-settings`, { supportText: sup.value.trim(), hideTray: !tray.checked, noSupportBtn: !btn.checked });
        dev.profile = r.profile || undefined; S.devices = null;
        toast(r.applied ? 'Saved and sent to the PC.' : 'Saved. The PC gets it when it next connects.', 'ok');
      }, 'primary')));
  }
  };
  const setupPanel = () => { const w = h('div', { class: 'stack' }); const body = w;
    if (dev.online) w.append(h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Set up this PC'), h('p', { class: 'muted', style: { margin: 0 } }, 'Installs what the plan needs (antivirus engine, firewall tool) and turns on Wake-on-LAN on the network card so Helm can wake this PC. Runs by itself when a plan is saved.'), setupButton(dev, id, dev.modules || ['rmm'])));
    return w; };
  const removePanel = () => h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Remove this PC'),
      h('p', { class: 'muted', style: { margin: 0 } }, 'Uninstalls the agent when the PC is online, then forgets the PC.'),
      actionButton('Remove ' + dev.name, async () => {
        if (!(await confirmDialog('Remove ' + dev.name + ' from Helm?', 'Remove', true))) return;
        if (dev.online) { try { await ensureStepUp(); await runCmd(id, 'agent.uninstall', {}, { wait: 30 }); } catch (e) { /* offline or already gone */ } }
        await api('DELETE', '/api/devices/' + id); S.devices = null; location.hash = '#/devices';
      }, 'danger'));
  (async () => {
    let pl, dp;
    try { [pl, dp] = await Promise.all([api('GET', '/api/plans'), api('GET', `/api/devices/${id}/plan`)]); } catch (e) { clear(host).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const plans = pl.plans, byId = pid => plans.find(p => p.id === pid);
    let chosen = byId(dp.planId) || null;
    let modsOwn = (dp.override || []).includes('modules');
    const modPick = modulePicker(dev.modules || ['rmm']);
    const editorBox = h('div', { class: 'stack' }), modBox = h('div', { class: 'stack' }), head = h('div', { class: 'stack' });
    let ed = null;
    const drawEditor = () => {
      clear(editorBox); clear(modBox);
      if (!chosen) return;
      modBox.append(h('label', { class: 'row spread' }, h('span', null, h('b', null, 'Different modules for this PC'), h('span', { class: 'muted small-text' }, '  The plan gives it ' + chosen.modules.map(modName).join(' + '))), toggle(modsOwn, v => { modsOwn = v; drawEditor(); })),
        modsOwn ? modPick.node : null);
      const over = (dp.override || []).filter(x => x !== 'modules');
      const first = !ed && dp.planId === chosen.id;
      ed = planSettingsEditor(first && dp.own ? dp.own : chosen.settings, { fixes: pl.fixes, modules: () => (modsOwn ? modPick.get() : chosen.modules), os: dev.hello && dev.hello.os, perPC: { plan: chosen.settings, over: first ? over : [] } });
      editorBox.append(ed.node);
    };
    clear(head).append(dp.planId ? null : h('div', { class: 'notice' }, 'This PC was set up before plans existed and keeps working as it did. Pick a plan to manage it with one.'),
      planPicker(plans, chosen && chosen.id, p => { chosen = p; ed = null; drawEditor(); }));
    modPick.node.addEventListener('change', () => { if (ed) ed.refresh(); });
    modPick.node.addEventListener('click', () => setTimeout(() => ed && ed.refresh(), 0));
    drawEditor();
    const save = actionButton('Save plan for this PC', async () => {
      if (!chosen) throw new Error('Choose a plan first.');
      const over = ed.over();
      if (modsOwn) { if (!modPick.get().length) throw new Error('Pick at least one module for this PC.'); over.push('modules'); }
      const r = await api('POST', `/api/devices/${id}/plan`, { planId: chosen.id, override: over, own: over.filter(x => x !== 'modules').length ? ed.get() : undefined, modules: modsOwn ? modPick.get() : undefined });
      dev.planId = r.planId; S.devices = null;
      // the plan decides which sections the PC has, so reload it and redraw the header and the menu, not just the tab
      try { Object.assign(dev, await api('GET', '/api/devices/' + id)); } catch (e) { /* the next load will show it */ }
      toast(dev.online ? 'Saved. Applying it on the PC now.' : 'Saved. The PC gets it when it next connects.', 'ok');
      if (PANE && PANE.id === id) { PANE.tab = 'overview'; PANE.redraw(false); }
      location.hash = `#/d/${id}`;
    }, 'primary');
    const self = dp.settings.self;
    clear(host).append(
      h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Plan'),
        h('p', { class: 'muted', style: { margin: 0 } }, 'The agent on the PC is always the same. The plan decides what this console may do with it and how it is looked after.'),
        head, modBox),
      editorBox,
      h('div', { class: 'row' }, save, h('a', { class: 'btn', href: '#/plans' }, 'Edit plans')),
      (self.enabled || dp.log.length) ? h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Self management'),
        h('p', { class: 'muted', style: { margin: 0 } }, !self.enabled ? 'Switched off for this PC now. What it did earlier:'
          : dp.agentSelf ? 'The agent on this PC takes care of it' + (self.mode === 'local' ? ', even when it cannot reach the server.' : ' while it is connected.')
            : 'This PC’s agent is out of date, so updates and fixes are run from the server. Update the agent to let it manage itself.'),
        selfLogView(dp.log)) : null,
      dp.planId ? null : h('div', { class: 'stack' }, h('h3', { style: { margin: '6px 0 0' } }, 'This PC’s own settings (no plan)'), (() => { const w = h('div', { class: 'stack' }); legacyPanels(w); return w; })()),
      setupPanel(), removePanel());
  })();
}

// ---------- Antivirus page: engine versions across the fleet ----------
route(/^\/av$/, viewAV);
async function viewAV() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  shell('av', [pageHead('Antivirus', 'Threat intelligence for every PC that has the Antivirus module'), box]);
  const my = routeToken;
  const load = async () => {
    let r; try { r = await api('GET', '/api/av'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    if (my !== routeToken) return;
    const c = r.counts || {}, total = (r.rows || []).length;
    const stateChip = s => ({ current: h('span', { class: 'chip ok' }, 'Up to date'), stale: h('span', { class: 'chip bad' }, 'Out of date'), missing: h('span', { class: 'chip bad' }, 'No engine'), unknown: h('span', { class: 'chip warn' }, 'Checking'), error: h('span', { class: 'chip bad' }, 'Error') }[s]);
    const tile = (n, l, cls) => h('div', { class: 'tile ' + cls }, h('div', { class: 'tl' }, l), h('div', { class: 'tv' }, String(n)));
    clear(box).append(
      h('div', { class: 'panel stack' }, h('div', { class: 'row spread' }, h('div', null, h('h3', { style: { margin: 0 } }, 'Intelligence updates itself'),
        h('p', { class: 'muted', style: { margin: '4px 0 0', maxWidth: '70ch' } }, 'New threats appear every day, so Helm tells every PC to fetch fresh definitions from its antivirus vendor at least every ' + r.everyHours + ' hours and reads the engine version back. ' + r.engines)),
        actionButton('Update all now', async () => { const x = await api('POST', '/api/av/update', {}); toast('Updating ' + plural(x.started, 'PC'), 'ok'); setTimeout(load, 4000); }, 'primary')),
        h('div', { class: 'row tight muted small-text' }, r.lastUpdate && r.lastUpdate.indexOf('0001') !== 0 ? 'Last fleet update ' + fmtAgo(r.lastUpdate) : 'No update has run yet')),
      total ? h('div', { class: 'tiles' }, tile(c.current || 0, 'Up to date', 'ok'), tile(c.stale || 0, 'Out of date', (c.stale ? 'bad' : 'ok')), tile((c.missing || 0) + (c.error || 0), 'Need attention', (c.missing || c.error ? 'bad' : 'ok')), tile(c.unknown || 0, 'Checking', 'info')) : null,
      h('div', { class: 'panel flush' }, h('div', { class: 'phead' }, h('h3', null, 'Engine versions')),
        table(['PC', 'Engine', 'Version', 'Real-time', 'Updated', 'State', ''].map(x => ({ label: x })), (r.rows || []).map(x => h('tr', null,
          h('td', null, h('a', { href: '#/d/' + x.id + '/antivirus' }, x.name), x.online ? null : h('span', { class: 'muted' }, ' offline')), h('td', null, x.engine || '–'), h('td', { title: x.signatures || '' }, (x.signatures || '–').slice(0, 40)),
          h('td', null, x.enabled ? (x.realtime ? 'On' : 'Off') : '–'), h('td', null, x.updatedAt && x.updatedAt.indexOf('0001') !== 0 ? fmtAgo(x.updatedAt) : 'Never'), h('td', null, stateChip(x.state)),
          h('td', null, x.online ? actionButton('Update', async () => { await api('POST', `/api/devices/${x.id}/cmd`, { name: 'av.update', args: {}, wait: 0 }); toast('Updating ' + x.name, 'ok'); setTimeout(load, 4000); }, 'small') : null))),
          { empty: 'No PC has the Antivirus module yet. Add it under Plan & modules on a PC.' })));
  };
  load(); every(20000, load);
}

// ---------- stand-alone session page (terminal / remote screen in its own tab) ----------
route(/^\/session\/([^/]+)\/(terminal|screen)$/, async (id, kind) => {
  const app = clear($('#app'));
  const body = h('div', { class: 'sessionbody' });
  app.append(h('div', { class: 'sessionpage' }, h('div', { class: 'sessionbar' }, h('span', { class: 'spinner' })), body));
  let dev;
  try { dev = await api('GET', '/api/devices/' + id); } catch (e) { body.append(h('div', { class: 'notice bad' }, e.message)); return; }
  if (!dev.approved || !hasMod(dev, 'rmm')) { body.append(h('div', { class: 'notice warn' }, 'This PC’s plan does not include remote management.')); return; }
  const title = (kind === 'screen' ? 'Remote screen' : 'Terminal') + ' · ' + dev.name;
  document.title = title + ' · Helm';
  clear($('.sessionbar')).append(h('div', { class: 'row', style: { gap: '10px' } }, deviceArt(dev, 28), h('b', null, title), deviceChip(dev)),
    h('div', { class: 'row tight' }, h('a', { class: 'btn small', href: '#/d/' + id }, 'PC details'), h('button', { class: 'small', onclick: () => window.close() }, 'Close tab')));
  (kind === 'screen' ? tabScreen : tabTerminal)(body, dev, id);
});
