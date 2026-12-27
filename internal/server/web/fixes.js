'use strict';
/* Helm console: applying the recommended fixes. The server decides what can be done about each finding and names it with
   a step id; the console only sends those ids back. A run goes on in the background, so the page can be closed. */

const fixesOf = id => api('GET', '/api/devices/' + id + '/fixes');
const startFixes = (id, steps) => api('POST', '/api/devices/' + id + '/fixes', { steps });

// One old program can have dozens of known vulnerabilities, and one update fixes them all: show it as one row.
function groupFindings(list) {
  const out = [], at = {};
  for (const x of list) {
    if (x.kind !== 'cve' || !x.software) { out.push(x); continue; }
    const k = x.software + '|' + (x.devices ? '' : x.version || '') + '|' + !!x.accepted;
    if (at[k]) { at[k].items.push(x); continue; }
    out.push(at[k] = { group: k, items: [x] });
  }
  return out.map(g => {
    if (!g.group) return g;
    const real = g.items.filter(x => x.severity !== 'info'), top = real[0] || g.items[0];
    if (g.items.length === 1) return top;
    const devs = {};
    for (const x of g.items) for (const d of x.devices || []) if (!devs[d.id] || !devs[d.id].step) devs[d.id] = d;
    const n = real.length, worst = SEV_ORDER.filter(s => real.some(x => x.severity === s)).map(s => real.filter(x => x.severity === s).length + ' ' + s);
    return { group: g.group, items: g.items, kind: 'cve', severity: top.severity, software: top.software, version: top.version, title: top.software + ': ' + n + ' known vulnerabilities',
      detail: cap(worst.join(', ')) + '.', fix: (real.find(x => x.fix) || {}).fix, accepted: top.accepted, noFix: real.every(x => x.noFix), unscored: real.every(x => x.unscored), exploited: real.some(x => x.exploited),
      step: (real.find(x => x.step) || {}).step, devices: top.devices ? Object.values(devs) : undefined };
  });
}

const nvdLink = x => x.cve ? h('a', { href: 'https://nvd.nist.gov/vuln/detail/' + encodeURIComponent(x.cve), target: '_blank', rel: 'noopener noreferrer' }, 'NVD ↗') : null;
const cvss = x => x.score ? h('span', { class: 'muted' }, 'CVSS ' + x.score.toFixed(1)) : null;

// scanErrors tells in plain words which checks are missing. What the PC answered exactly is one click away.
function scanErrors(v) {
  return h('div', { class: 'notice warn scanerr' }, h('b', null, 'Some checks did not complete'),
    h('ul', null, v.errors.map(e => h('li', null, e))),
    h('p', { class: 'small-text' }, v.hasData ? 'The results below cover the other checks.' : 'Scan again in a few minutes.'),
    v.errorDetails && v.errorDetails.length ? h('details', null, h('summary', null, 'Technical details'), h('pre', null, v.errorDetails.join('\n\n'))) : null);
}

// The text part of a finding, shared by the Security page and a PC's Security tab. open remembers unfolded programs.
function findingText(x, open, extra) {
  const byHand = !x.step && !(x.devices || []).some(d => d.step) && !x.accepted && x.severity !== 'info';
  return h('div', { class: 'fmain2' },
    h('div', { class: 'ft' }, x.title, x.group && x.version && !x.devices ? h('span', { class: 'muted fver' }, 'version ' + x.version) : null, nvdLink(x), cvss(x),
      x.accepted ? h('span', { class: 'badge' }, 'accepted risk') : null, x.unscored && !x.accepted ? h('span', { class: 'badge', title: 'There is nothing newer to install, so this does not lower the score' }, 'no update available · not in the score') : x.noFix ? h('span', { class: 'badge' }, 'no update available') : null, x.exploited ? h('span', { class: 'badge kev' }, 'actively exploited') : null),
    x.detail ? h('div', { class: 'fd' }, x.detail) : null,
    x.fix ? h('div', { class: byHand ? 'ff hand' : 'ff' }, byHand ? h('b', null, 'By hand: ') : '→ ', x.fix) : null,
    x.group ? h('details', { class: 'cves', open: open.has(x.group), ontoggle: e => { if (e.target.open) open.add(x.group); else open.delete(x.group); } },
      h('summary', null, 'Show each vulnerability'),
      x.items.map(c => h('div', { class: 'cve' }, h('div', { class: 'row tight' }, c.severity === 'info' ? null : sevBadge(c.severity), h('b', null, c.cve || c.title), nvdLink(c), cvss(c), c.exploited ? h('span', { class: 'badge kev' }, 'actively exploited') : null, extra ? extra(c) : null), h('div', { class: 'fd' }, c.detail)))) : null);
}

// ---------- choosing ----------
function stepRow(s, picked) {
  const box = h('input', { type: 'checkbox', checked: picked.has(s.id), onchange: e => { if (e.target.checked) picked.add(s.id); else picked.delete(s.id); picked.changed(); } });
  return h('label', { class: 'fixpick' }, box, h('span', null, h('b', null, s.title),
    s.findings > 1 ? h('span', { class: 'muted small-text' }, ' fixes ' + s.findings + ' findings') : null, s.note ? h('span', { class: 'muted small-text fnote' }, s.note) : null), sevBadge(s.severity));
}

// pickFixes lists what can be done on one PC. The safe steps are ticked; anything that could get in someone's way is not.
async function pickFixes(name, plan) {
  const safe = plan.steps.filter(s => s.safe), ask = plan.steps.filter(s => !s.safe), picked = new Set(safe.map(s => s.id));
  const count = h('span', { class: 'muted', role: 'status' });
  picked.changed = () => { count.textContent = picked.size ? plural(picked.size, 'step') + ' selected' : 'Nothing selected'; };
  picked.changed();
  const ok = await modal('Apply fixes on ' + name, h('div', { class: 'stack fixdlg' },
    safe.length ? [h('h4', null, 'Recommended'), h('div', { class: 'fixpicks' }, safe.map(s => stepRow(s, picked)))] : null,
    ask.length ? [h('h4', null, 'Your decision'), h('p', { class: 'muted small-text' }, 'These also close findings, but they change how the PC works. Tick the ones you want.'), h('div', { class: 'fixpicks' }, ask.map(s => stepRow(s, picked)))] : null,
    plan.manual.length ? h('details', { class: 'cves' }, h('summary', null, plural(plan.manual.length, 'finding') + ' to fix by hand'), plan.manual.map(m => h('div', { class: 'cve' }, h('b', null, m.title), h('div', { class: 'fd' }, m.fix)))) : null,
    h('p', { class: 'muted small-text' }, 'Programs that are open may close while they update. The PC does not restart unless you tick it. Helm scans the PC again at the end to check the result.'), count),
  [{ label: 'Cancel', value: false }, { label: 'Apply fixes', value: true, cls: 'primary' }], { wide: true });
  return ok && picked.size ? [...picked] : null;
}

const confirmStep = (s, where) => modal(s.title, h('div', { class: 'stack' }, h('p', null, 'On ' + where + '.'), s.note ? h('p', { class: 'muted' }, s.note) : null),
  [{ label: 'Cancel', value: false }, { label: s.label.replace('…', ''), value: true, cls: s.do === 'remove' || s.do === 'replace' ? 'danger' : 'primary' }]);

// ---------- progress and results ----------
const FIX_STATE = { waiting: ['○', 'Waiting', ''], running: ['', 'Working', 'run'], ok: ['✓', 'Done', 'ok'], restart: ['↻', 'Restart needed', 'warn'], left: ['!', 'Still found', 'warn'], nofix: ['!', 'No update', 'warn'], error: ['✕', 'Failed', 'bad'] };
const fixGood = run => run.items.filter(i => i.status === 'ok' || i.status === 'restart').length;

function fixRunPanel(run, dev, onRestart) {
  const live = run.status !== 'done', good = fixGood(run), n = run.items.length;
  const title = run.status === 'checking' ? 'Checking the PC again' : live ? 'Applying fixes' : good === n ? (run.checked ? 'All ' + n + ' done and checked' : 'All ' + n + ' done') : good + ' of ' + n + ' done';
  const sub = live ? 'You can leave this page. The work goes on.' : fmtAgo(run.finished) + (run.checked || !good ? '' : ' · the PC could not be scanned afterwards, so scan it again to check');
  return h('div', { class: 'panel flush fixrun' },
    h('div', { class: 'phead' }, h('div', null, h('h3', null, live ? h('span', { class: 'spinner' }) : null, title), h('div', { class: 'sub' }, sub)),
      !live && run.restart && dev.online ? actionButton('Restart PC to finish', onRestart, 'primary') : null),
    run.items.map(i => { const [sign, label, cls] = FIX_STATE[i.status] || FIX_STATE.waiting; return h('div', { class: 'fixitem ' + cls }, h('span', { class: 'sign', 'aria-hidden': 'true' }, i.status === 'running' ? h('span', { class: 'spinner' }) : sign), h('div', null, h('b', null, i.title), i.note ? h('div', { class: 'fd' }, i.note) : null), h('span', { class: 'st' }, label)); }));
}

// ---------- several PCs at once (Security page) ----------
const fleetRuns = new Map(); // device id -> { name, run, err }

async function runOnPCs(jobs) { // [{ id, name, steps }]
  await Promise.all(jobs.map(async j => {
    try { fleetRuns.set(j.id, { name: j.name, run: await startFixes(j.id, j.steps) }); } catch (e) { fleetRuns.set(j.id, { name: j.name, err: e.message }); }
  }));
  window.dispatchEvent(new CustomEvent('helm-sec-refresh'));
}
async function pollFleetRuns() {
  let ended = false;
  await Promise.all([...fleetRuns].filter(([, v]) => v.run && v.run.status !== 'done').map(async ([id, v]) => {
    try { const f = await fixesOf(id); if (f.run) { v.run = f.run; if (f.run.status === 'done') ended = true; } } catch (e) { /* next time */ }
  }));
  return ended;
}
function fleetRunsPanel(redraw) {
  if (!fleetRuns.size) return null;
  const live = [...fleetRuns.values()].some(v => v.run && v.run.status !== 'done');
  return h('div', { class: 'panel flush fixrun', style: { marginBottom: '16px' } },
    h('div', { class: 'phead' }, h('div', null, h('h3', null, live ? h('span', { class: 'spinner' }) : null, live ? 'Applying fixes' : 'Fixes finished'), h('div', { class: 'sub' }, live ? 'You can leave this page. The work goes on.' : 'Open a PC to see each step.')),
      live ? null : h('button', { class: 'small', onclick: () => { fleetRuns.clear(); redraw(); } }, 'Hide')),
    [...fleetRuns].map(([id, v]) => {
      const r = v.run, done = r && r.status === 'done', good = r ? fixGood(r) : 0, now = r && r.items.find(i => i.status === 'running');
      const cls = v.err ? 'bad' : !done ? 'run' : good === r.items.length ? 'ok' : 'warn';
      const bad = done ? r.items.find(i => i.status !== 'ok' && i.status !== 'restart') : null;
      return h('div', { class: 'fixitem ' + cls }, h('span', { class: 'sign', 'aria-hidden': 'true' }, v.err ? '✕' : !done ? h('span', { class: 'spinner' }) : good === r.items.length ? '✓' : '!'),
        h('div', null, h('a', { href: '#/d/' + id + '/security' }, h('b', null, v.name)), h('div', { class: 'fd' }, v.err || (!done ? (r.status === 'checking' ? 'Checking the PC again' : now ? now.title : 'Starting') : bad ? bad.title + ': ' + (bad.note || 'not done') : r.restart ? 'Restart the PC to finish.' : r.checked ? 'Done and checked.' : 'Done.'))),
        h('span', { class: 'st' }, r ? good + ' of ' + r.items.length : 'Not started'));
    }));
}

async function applyFleetFixes(devices) {
  const online = devices.filter(d => d.online && d.security && d.security.hasData);
  const plans = (await Promise.all(online.map(async d => { try { const f = await fixesOf(d.id); return { d, allowed: f.allowed, busy: f.run && f.run.status !== 'done', steps: f.steps.filter(s => s.safe) }; } catch (e) { return null; } }))).filter(p => p && p.allowed && !p.busy && p.steps.length);
  if (!plans.length) { toast('There is nothing to apply on the PCs that are online now', 'ok'); return; }
  const picked = new Set(plans.map(p => p.d.id));
  const off = devices.filter(d => !d.online).length;
  const ok = await modal('Apply recommended fixes', h('div', { class: 'stack fixdlg' }, h('p', null, 'Updates programs with known vulnerabilities, installs missing updates and corrects risky settings. Steps that change how a PC works are not included: you find those on each PC\u2019s own page, under Findings.'),
    h('div', { class: 'fixpicks' }, plans.map(p => h('label', { class: 'fixpick' }, h('input', { type: 'checkbox', checked: true, onchange: e => { if (e.target.checked) picked.add(p.d.id); else picked.delete(p.d.id); } }),
      h('span', null, h('b', null, p.d.name), h('span', { class: 'muted small-text fnote' }, p.steps.slice(0, 3).map(s => s.title).join(', ') + (p.steps.length > 3 ? ' and ' + (p.steps.length - 3) + ' more' : ''))), h('span', { class: 'muted nowrap' }, plural(p.steps.length, 'step'))))),
    h('p', { class: 'muted small-text' }, 'Programs that are open may close while they update. No PC restarts.' + (off ? ' ' + plural(off, 'PC') + (off === 1 ? ' is' : ' are') + ' offline and not included.' : ''))),
  [{ label: 'Cancel', value: false }, { label: 'Apply fixes', value: true, cls: 'primary' }], { wide: true });
  if (!ok || !picked.size) return;
  await runOnPCs(plans.filter(p => picked.has(p.d.id)).map(p => ({ id: p.d.id, name: p.d.name, steps: p.steps.map(s => s.id) })));
}

// The button on a finding of the Security page: the same step on every PC that has it.
function fixButton(x) {
  const can = x.devices.filter(d => d.step), on = can.filter(d => d.online);
  if (!can.length) return null;
  if (!on.length) return h('span', { class: 'muted small-text' }, can.length === 1 ? 'PC is offline' : 'PCs are offline');
  const s = on[0].step;
  return actionButton(s.label.replace('…', '') + ' on ' + plural(on.length, 'PC') + (s.safe ? '' : '…'), async () => {
    if (await confirmStep(s, on.map(d => d.name).slice(0, 6).join(', ') + (on.length > 6 ? ' and ' + (on.length - 6) + ' more' : ''))) await runOnPCs(on.map(d => ({ id: d.id, name: d.name, steps: [d.step.id] })));
  }, s.safe ? 'small primary' : 'small');
}
