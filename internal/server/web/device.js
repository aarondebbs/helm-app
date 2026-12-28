'use strict';
/* Helm admin UI: device detail view (loaded after app.js). */

const TABS = [['overview', 'Overview'], ['screen', 'Remote screen'], ['files', 'Files'], ['chat', 'Chat'], ['updates', 'Updates'], ['security', 'Security'], ['software', 'Software'],
  ['processes', 'Processes'], ['services', 'Services'], ['terminal', 'Terminal'], ['events', 'Event logs'], ['tools', 'Tools'], ['jobs', 'History']];
const isLinux = d => !!(d && d.hello && (d.hello.os === 'linux' || d.hello.os === 'darwin')); // Logs instead of Event logs; Linux has no remote screen (macOS does)
const tabsFor = d => TABS.filter(([k]) => !(d && d.hello && d.hello.os === 'linux' && k === 'screen')).map(([k, l]) => [k, isLinux(d) && k === 'events' ? 'Logs' : l]);

route(/^\/d\/([^/]+)(?:\/([a-z]+))?$/, viewDevice);

async function viewDevice(id, tab) {
  tab = tab || 'overview';
  const my = routeToken;
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('devices', host);
  let dev;
  try { dev = await api('GET', '/api/devices/' + id); } catch (e) { clear(host).append('Could not load device: ' + e.message); return; }
  if (my !== routeToken) return;

  const body = h('div');
  const head = h('div');
  const drawHead = () => {
    clear(head).append(
      h('div', { class: 'pagehead', style: { marginBottom: '8px' } },
        h('div', null, h('a', { href: '#/devices', class: 'crumb' }, '← PCs'),
          h('div', { class: 'row' }, h('h1', { style: { margin: 0 } }, dev.name), deviceChip(dev), scoreBadge(dev.security)),
          h('div', { class: 'row tight', style: { marginTop: '6px' } }, dev.group ? h('span', { class: 'tag group' }, dev.group) : null, tagNodes(dev.tags),
            h('span', { class: 'muted' }, [osText(dev), dev.online && dev.stats && dev.stats.user ? dev.stats.user + (dev.stats.userPresent ? '' : ' (not at the PC)') : ''].filter(Boolean).join(' · ')))),
        h('div', { class: 'row' },
          dev.approved ? h('button', { onclick: async () => { if (await groupDialog([dev])) { dev = await api('GET', '/api/devices/' + id); drawHead(); } } }, 'Group & tags') : null,
          dev.approved && dev.online ? actionButton('Scan now', async () => { await api('POST', `/api/devices/${id}/scan`, {}); toast('Security scan started', 'ok'); location.hash = `#/d/${id}/security`; }) : null,
          !dev.approved ? actionButton('Approve', async () => { await api('POST', `/api/devices/${id}/approve`, {}); dev = await api('GET', '/api/devices/' + id); drawHead(); drawBody(); }, 'primary') : null)),
      !dev.online && dev.approved ? h('div', { class: 'notice warn', style: { marginTop: '10px' } }, 'This PC is offline (last seen ' + fmtAgo(dev.lastSeen) + '). Commands are available again when it reconnects.') : null,
      h('div', { class: 'tabs' }, tabsFor(dev).map(([k, l]) => h('a', { href: `#/d/${id}/${k}`, class: tab === k ? 'active' : '' }, l))));
  };
  const drawBody = () => {
    clear(body);
    if (!dev.approved) { body.append(h('div', { class: 'panel' }, 'Approve this PC to manage it. Enrolled via "' + dev.via + '" from ' + dev.lastIp + '.')); return; }
    const fn = { overview: tabOverview, updates: tabUpdates, processes: tabProcesses, services: tabServices, terminal: tabTerminal,
      files: tabFiles, chat: tabChat, screen: tabScreen, events: tabEvents, tools: tabTools, jobs: tabJobs, security: tabSecurity, software: tabSoftware }[tab];
    if (!fn) { body.append('Unknown tab'); return; }
    fn(body, dev, id);
  };
  clear(host).append(head, body);
  drawHead(); drawBody();

  // keep the header's online state fresh without redrawing the active tab
  const t = setInterval(async () => {
    try {
      const d = await api('GET', '/api/devices/' + id);
      const flip = d.online !== dev.online || d.approved !== dev.approved;
      dev = d; if (flip) drawHead();
    } catch (e) { /* ignore */ }
  }, 6000);
  onLeave(() => clearInterval(t));
}

// ---------- shared bits ----------
function needOnline(dev, body) {
  if (dev.online) return true;
  body.append(h('div', { class: 'panel muted' }, 'This PC is offline.'));
  return false;
}
function filterBox(onInput) { const i = h('input', { type: 'search', placeholder: 'Filter…' }); i.addEventListener('input', () => onInput(i.value.toLowerCase())); return i; }
function jobProgress(el) { return job => { el.textContent = (job.progress || []).slice(-6).join('\n'); }; }
function renderTree(obj) {
  const dl = h('dl', { class: 'kv' });
  const walk = (o, prefix) => {
    for (const [k, v] of Object.entries(o)) {
      const key = prefix + k;
      if (v && typeof v === 'object' && !Array.isArray(v)) { walk(v, key + ' › '); continue; }
      let s;
      if (Array.isArray(v)) s = v.map(x => typeof x === 'object' ? JSON.stringify(x) : String(x)).join('\n'); else s = v == null ? '–' : String(v);
      dl.append(h('dt', null, key), h('dd', { style: { whiteSpace: 'pre-wrap' } }, s));
    }
  };
  walk(obj, ''); return dl;
}

// ---------- power ----------
// Everything that switches a PC off, on or to sleep, behind the Power button of its page. Only what its system can do is offered.
async function powerDialog(dev) {
  const os = osKey(dev), win = os === 'windows';
  const send = async (label, args, ask) => {
    if (ask && !(await confirmDialog(ask, label, true))) return;
    try { await runCmd(dev.id, 'power', args, { wait: 30 }); toast(args.action === 'cancel' ? 'Planned restart or shutdown cancelled' : label + ' sent to ' + dev.name, 'ok'); }
    catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); }
  };
  const picked = await modal('Power: ' + dev.name, close => {
    const pick = (label, cls, value) => h('button', { type: 'button', class: cls, onclick: () => close(value) }, label);
    if (!dev.online) return h('div', { class: 'stack' }, h('p', { class: 'muted', style: { margin: 0 } }, 'This PC is offline. Helm can try to wake it over the network, through another PC that is online there or from the server. The PC has to allow Wake-on-LAN in its network settings, and some also in the BIOS.'),
      (dev.hello && dev.hello.macs || []).length ? h('div', null, pick('Wake it', 'primary', { wake: true })) : h('p', { class: 'muted', style: { margin: 0 } }, 'Helm has not seen a network address of this PC yet, so it cannot be woken.'));
    // Mac and Linux count in whole minutes
    const delay = h('select', null, [[0, 'Now'], win ? [30, 'In 30 seconds'] : null, [60, 'In 1 minute'], [300, 'In 5 minutes'], [900, 'In 15 minutes']].filter(Boolean).map(([v, l]) => h('option', { value: v, selected: v === 60 }, l)));
    const text = h('input', { type: 'text', placeholder: 'e.g. Restarting to finish updates (optional)', maxLength: 120 }), force = h('input', { type: 'checkbox' });
    const later = (action, label) => pick(label, 'danger', () => { const n = Number(delay.value), when = n ? delay.selectedOptions[0].textContent.toLowerCase() : 'now';
      return [label, { action, delay: n, message: text.value.trim(), force: win && force.checked }, `${label} ${dev.name} ${when}?` + (win && force.checked ? ' Open programs are closed without saving.' : '')]; });
    return h('div', { class: 'stack powerbox' },
      h('div', { class: 'powerrow' }, h('label', { class: 'field' }, h('span', null, 'When'), delay), h('label', { class: 'field' }, h('span', null, 'Message to the person using it'), text)),
      win ? h('label', { class: 'check' }, force, ' Close open programs without asking') : null,
      h('div', { class: 'row' }, later('restart', 'Restart'), later('shutdown', 'Shut down'), pick('Cancel a planned one', '', ['Cancel', { action: 'cancel' }])),
      h('h3', null, 'Right away'),
      h('div', { class: 'row' }, pick('Lock', '', ['Lock', { action: 'lock' }]),
        pick('Sleep', '', ['Sleep', { action: 'sleep' }, `Put ${dev.name} to sleep? It is offline until someone wakes it.`]),
        os === 'darwin' ? null : pick('Hibernate', '', ['Hibernate', { action: 'hibernate' }, `Put ${dev.name} into hibernation? It is offline until someone switches it on.`]),
        pick('Sign out user', '', ['Sign out', { action: 'logoff' }, `Sign out the person using ${dev.name}? Work that is not saved is lost.`])));
  }, [{ label: 'Close', value: null }]);
  const v = typeof picked === 'function' ? picked() : picked;
  if (!v) return;
  if (v.wake) { try { const r = await api('POST', `/api/devices/${dev.id}/wake`, {}); toast(r && r.via ? 'Wake-up signal sent through ' + r.via : 'Wake-up signal sent', 'ok'); } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); } return; }
  await send(...v);
}

// ---------- overview ----------
// The top of a PC's Overview: how reachable it has been, and what to do about anything wrong with it right now.
// Fixes are worked out from data the console already has; nothing here runs without a click.
function suggestedFixes(dev, id) {
  const out = [], has = t => { try { return sectionsFor(dev).some(([, items]) => items.some(([k]) => k === t)); } catch (e) { return false; } };
  const go = (label, tab) => has(tab) ? h('a', { class: 'btn small', href: `#/d/${id}/${tab}` }, label) : null;
  const sec = dev.security, st = dev.stats;
  if (dev.approved && !dev.online) out.push({ tone: 'bad', title: 'Offline since ' + (dev.lastSeen ? fmtAgo(dev.lastSeen) : 'it was enrolled'), why: (dev.away && dev.away.now ? dev.away.now + ' ' : 'Check that the PC is switched on and connected to the network. ') + 'Commands run as soon as it reconnects.', acts: [] });
  if (sec && sec.exploited) out.push({ tone: 'bad', title: plural(sec.exploited, 'finding') + ' being actively exploited', why: 'Attackers are using these right now. Update or remove the affected programs first.', acts: [go('Review findings', 'security')] });
  else if (sec && sec.hasData && sec.counts && (sec.counts.critical || 0) + (sec.counts.high || 0)) out.push({ tone: 'warn', title: plural(sec.counts.critical + sec.counts.high, 'serious finding'), why: 'Most are fixed by updating the program. Helm can apply the recommended fixes for you.', acts: [go('Fix them', 'security')] });
  if (sec && !sec.hasData && dev.online) out.push({ tone: 'info', title: 'Not scanned yet', why: 'A scan checks software, settings, open ports and updates.', acts: [actionButton('Scan now', async () => { await api('POST', `/api/devices/${id}/scan`, {}); toast('Security scan started', 'ok'); location.hash = `#/d/${id}/security`; }, 'small primary')] });
  if (st && st.disks) for (const d of st.disks) { const pct = d.total ? d.free / d.total * 100 : 100; if (pct < 15) out.push({ tone: pct < 7 ? 'bad' : 'warn', title: (d.name || 'A drive') + ' has ' + fmtBytes(d.free) + ' free (' + Math.round(pct) + '%)', why: 'Under 15% free slows Windows and can stop updates. Clear temporary files or remove programs.', acts: [go('Open tools', 'tools'), go('Software', 'software')] }); }
  if (dev.health) {
    for (const d of dev.health.disks) if (d.state === 'critical' || d.state === 'warning') out.push({ tone: d.state === 'critical' ? 'bad' : 'warn', title: (d.model || 'A disk') + (d.state === 'critical' ? ' is failing' : ' needs attention'), why: d.why.join(' ') + (d.state === 'critical' ? ' Copy the important files now and replace the disk.' : ' Check that there is a backup and plan a new disk.'), acts: [d.state === 'critical' ? go('Copy files', 'files') : null] });
    for (const b of dev.health.batteries) if (b.state === 'warning') out.push({ tone: 'info', title: 'The battery is worn', why: b.why.join(' '), acts: [] });
  }
  if (st && st.memTotal && st.memUsed / st.memTotal > .9) out.push({ tone: 'warn', title: 'Memory is ' + Math.round(st.memUsed / st.memTotal * 100) + '% used', why: 'Close the programs using the most memory, or restart the PC.', acts: [go('See processes', 'processes')] });
  if (st && st.cpu > 90) out.push({ tone: 'warn', title: 'The processor is at ' + Math.round(st.cpu) + '%', why: 'One program is probably using most of it.', acts: [go('See processes', 'processes')] });
  const u = S.uptime && S.uptime.strips && S.uptime.strips[id];
  if (u) { const last = [...u.slice(-7)].filter(c => c === 'd').length; if (last >= 2) out.push({ tone: 'info', title: 'Unreachable on ' + last + ' of the last 7 days', why: 'It keeps dropping out. Check its power settings, Wi-Fi and sleep options.', acts: [] }); }
  return out;
}
// Condition of the PC's disks and batteries, as the hardware itself reports it.
const HW_STATE = { ok: ['ok', 'Good'], warning: ['warning', 'Early signs of failure'], critical: ['critical', 'Failing'], unknown: ['na', 'Not reported'] };
function healthPanel(dev, id) {
  const box = h('div'), os = (dev.hello || {}).os;
  const refresh = async () => { const d = await api('GET', `/api/devices/${id}`); dev.health = d.health; draw(); };
  const check = () => actionButton('Check now', async () => { await runCmd(id, 'health.check', {}, { wait: 60 }); await refresh(); }, 'small');
  const row = (name, facts, x, label) => { const [cls, text] = HW_STATE[x.state] || HW_STATE.unknown; return h('div', { class: 'hwrow' },
    h('div', { class: 'fmain' }, h('b', null, name), h('span', { class: 'muted small-text' }, facts.filter(Boolean).join(' · ')), (x.why || []).length ? h('span', { class: 'small-text' }, x.why.join(' ')) : null),
    h('span', { class: 'badge ' + cls }, label || text)); };
  const size = n => !n ? '' : n >= 999e9 ? String(+(n / 1e12).toFixed(1)) + ' TB' : Math.round(n / 1e9) + ' GB';
  const draw = () => {
    const v = dev.health;
    if (!v) { clear(box).append(h('p', { class: 'muted', style: { margin: 0 } }, dev.online ? 'Not checked yet. This happens by itself within a few minutes. An older agent has to be updated first.' : 'Not checked yet. It is checked when the PC is online.')); return; }
    clear(box).append(
      v.needsTool && os === 'linux' ? h('div', { class: 'notice', style: { display: 'flex', gap: '12px', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' } },
        h('span', null, 'This PC needs the free tool smartmontools before its disks can be checked.'),
        dev.online && (dev.modules || []).includes('rmm') ? actionButton('Install it', async () => { await runCmd(id, 'health.setup', {}, { wait: 1500 }); await refresh(); toast('Disk health is now checked', 'ok'); }, 'small primary') : null) : null,
      ...v.disks.map(d => row(d.model || 'Disk', [size(d.size), [d.bus, d.kind ? d.kind.toUpperCase() : ''].filter(Boolean).join(' '), d.wear != null ? d.wear + '% of its life used' : '', d.temp != null ? d.temp + ' °C' : '', d.hours != null ? 'switched on for ' + (d.hours >= 17520 ? (d.hours / 8760).toFixed(1) + ' years' : d.hours >= 48 ? Math.round(d.hours / 24) + ' days' : d.hours + ' h') + ' in total' : '', d.serial ? 'serial number ' + d.serial : ''], d,
        d.state === 'warning' && !d.realloc && !d.pending && !d.uncorrect && d.wear >= 90 ? 'Nearly worn out' : null)),
      ...v.batteries.map(b => row('Battery' + (b.model ? ' ' + b.model : ''), [b.capacity != null ? b.capacity + '% of its original capacity' : '', b.cycles != null ? b.cycles + ' charge cycles' : ''], b, b.state === 'warning' ? 'Worn' : null)),
      !v.disks.length && !v.batteries.length ? h('p', { class: 'muted', style: { margin: 0 } }, 'No disks or batteries reported.') : null,
      h('p', { class: 'muted small-text', style: { margin: '10px 0 0' } }, 'Checked ' + fmtAgo(v.at) + '. Repeated twice a day.'));
  };
  draw();
  return h('div', { class: 'panel', style: { marginTop: '16px' } }, h('div', { class: 'row spread' }, h('h3', null, 'Hardware health'), dev.online ? check() : null), box);
}
function overviewTop(dev, id) {
  const strip = ustrip(id), tally = h('span', { class: 'muted small-text' });
  const paint = u => { const s = (u.strips && u.strips[id]) || ''; const up = [...s].filter(c => c === 'u').length, seen = [...s].filter(c => c !== 'n').length; tally.textContent = seen ? up + ' of ' + seen + ' days fully reachable' : 'Counting starts once this PC is approved.'; };
  if (S.uptime) paint(S.uptime); else loadUptime().then(paint);
  const list = h('div', { class: 'fixlist' });
  const draw = () => { const fx = suggestedFixes(dev, id); clear(list).append(fx.length ? fx.map(f => h('div', { class: 'fix ' + f.tone }, h('span', { class: 'edge' }), h('div', { class: 'fmain' }, h('b', null, f.title), h('span', { class: 'muted small-text' }, f.why)), h('div', { class: 'wacts' }, f.acts.filter(Boolean)))) : h('p', { class: 'muted', style: { margin: 0 } }, dev.approved ? 'Nothing needs fixing on this PC.' : 'Approve this PC to start monitoring it.')); };
  draw(); loadUptime().then(() => { draw(); });
  return h('div', { class: 'ocol' }, vitals(dev), h('div', { class: 'otop' },
    h('div', { class: 'panel stack' }, h('div', { class: 'row spread' }, h('h3', { style: { margin: 0 } }, 'Last 30 days'), tally), h('div', { class: 'bigstrip' }, strip)),
    h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Suggested fixes'), list)));
}

// Live vitals of an online PC: one tile per measure with a bar that turns amber and red as it fills.
function vitals(dev) {
  const st = dev.stats;
  if (!dev.online || !st) return null;
  const tone = p => p >= 90 ? ' bad' : p >= 75 ? ' warn' : '';
  const tile = (label, pct, big, sub) => h('div', { class: 'meter' + (pct == null ? '' : tone(pct)) },
    h('div', { class: 'mlabel' }, label), h('div', { class: 'mval' }, big),
    pct == null ? null : h('div', { class: 'mbar', role: 'progressbar', 'aria-valuenow': Math.round(pct), 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('i', { style: { width: Math.max(2, Math.min(100, pct)) + '%' } })),
    h('div', { class: 'msub' }, sub || '\u00a0'));
  const memPct = st.memTotal ? st.memUsed / st.memTotal * 100 : 0;
  return h('div', { class: 'meters' },
    tile('Processor', st.cpu, Math.round(st.cpu) + '%', 'in use now'),
    tile('Memory', memPct, Math.round(memPct) + '%', fmtBytes(st.memUsed) + ' of ' + fmtBytes(st.memTotal)),
    ...(st.disks || []).map(d => { const used = d.total ? (d.total - d.free) / d.total * 100 : 0; return tile('Drive ' + d.name, used, Math.round(used) + '%', fmtBytes(d.free) + ' free of ' + fmtBytes(d.total)); }),
    tile('Running for', null, fmtDur(st.uptimeSec), 'since the last start'));
}

// Readable hardware/OS summary of an inventory result (falls back to a raw tree for unexpected shapes).
function renderInventory(m) {
  if (!m || typeof m !== 'object' || m.computerName === undefined) return renderTree(m || {});
  const gb = n => n ? (n / 1073741824).toFixed(n >= 10 * 1073741824 ? 0 : 1) + ' GB' : '';
  const kv = rows => h('dl', { class: 'kv' }, rows.filter(r => r[1] != null && r[1] !== '' && r[1] !== false).map(([k, v]) => [h('dt', null, k), h('dd', null, v)]));
  const sec = (title, node) => h('div', null, h('h4', { style: { color: 'var(--muted)', borderBottom: '1px solid var(--line)', paddingBottom: '4px' } }, title), node);
  const list = (items, fmt) => items && items.length ? h('div', { class: 'stack', style: { gap: '6px' } }, items.map(x => h('div', null, fmt(x)))) : h('span', { class: 'muted' }, 'None reported');
  const fw = (m.firewall || []).map(f => f.name + (f.enabled ? ' (on)' : ' (off)')).join(', ');
  return h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: '22px' } },
    sec('System', kv([['Computer', m.computerName], ['Manufacturer', m.manufacturer], ['Model', m.model], ['Serial number', m.serial], ['Firmware', m.biosVersion],
      ['Operating system', [m.osCaption, m.osVersion && !String(m.osCaption || '').includes(m.osVersion) ? m.osVersion : '', m.osBuild ? '(' + m.osBuild + ')' : ''].filter(Boolean).join(' ')], ['Architecture', m.osArch],
      ['Domain', m.partOfDomain ? m.domain : ''], ['Time zone', m.timezone], ['Last boot', m.lastBoot ? fmtTime(m.lastBoot) : ''], ['Restart pending', m.pendingReboot ? 'Yes' : ''], ['Firewall', fw]])),
    sec('Processor and memory', kv([['Processor', m.cpu], ['Cores / threads', m.cores ? m.cores + (m.threads ? ' / ' + m.threads : '') : ''], ['Memory', gb(m.ramBytes)], ['Graphics', (m.gpu || []).join(', ')],
      ['Antivirus', (m.antivirus || []).join(', ')]])),
    sec('Storage', list(m.disks, x => [h('b', null, x.model || 'Disk'), x.sizeBytes ? ' · ' + gb(x.sizeBytes) : ''])),
    sec('Network', list(m.network, x => [h('b', null, x.description || 'Adapter'), h('div', { class: 'muted small-text' }, [x.mac, (x.ips || []).join(', ')].filter(Boolean).join(' · '))])));
}
function tabOverview(body, dev, id) {
  const hello = dev.hello || {}, st = dev.stats;
  const inv = h('div', null, h('span', { class: 'spinner' }));
  const showInv = (data, at) => clear(inv).append(h('p', { class: 'muted small-text' }, 'Collected ' + fmtAgo(at) + (dev.online ? '' : ' (PC offline; showing the last stored copy)') + '. Refreshed automatically every day.'),
    data && data.pendingReboot ? h('div', { class: 'notice warn', style: { display: 'flex', gap: '12px', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' } }, h('span', null, 'A restart is pending. Some updates are not active until this PC restarts.'),
      dev.online ? actionButton('Restart in 1 minute', async () => { if (!(await confirmDialog(`Restart ${dev.name} in 1 minute? The person using it will see a warning.`, 'Restart', true))) return; await runCmd(id, 'power', { action: 'restart', delay: 60, message: 'Helm: restarting to finish installing updates' }, { wait: 30 }); toast('Restart scheduled', 'ok'); }, 'danger') : null) : null,
    renderInventory(data || {}));
  api('GET', `/api/devices/${id}/inventory`).then(r => { if (r && r.data) showInv(r.data, r.at); else clear(inv).append(h('p', { class: 'muted' }, dev.online ? 'Not collected yet. It is gathered automatically, or press "Collect full inventory".' : 'No inventory stored yet. It is collected when the PC is online.')); }).catch(() => clear(inv).append(h('p', { class: 'muted' }, 'Could not load the stored inventory.')));
  const invBtn = actionButton('Collect full inventory', async () => {
    clear(inv).append(h('span', { class: 'spinner' }));
    try { const r = await runCmd(id, 'inventory', {}, { wait: 60 }); showInv(r, new Date().toISOString()); }
    catch (e) { clear(inv).append(h('div', { class: 'notice bad' }, e.message)); throw e; }
  });
  const notes = h('textarea', { rows: 3, style: { width: '100%' }, maxLength: 2000, 'aria-label': 'Notes' }, dev.notes || '');
  const name = h('input', { type: 'text', value: dev.name, maxLength: 80 });
  const group = h('input', { type: 'text', value: dev.group || '', maxLength: 40, placeholder: 'e.g. Reception' });
  const tagsIn = h('input', { type: 'text', value: (dev.tags || []).join(', '), placeholder: 'laptop, vip' });
  const perf = h('div');

  body.append(
    overviewTop(dev, id),
    h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(340px, 1fr))' } },
      h('div', { class: 'panel' }, h('h3', null, 'Status'), h('dl', { class: 'kv' },
        h('dt', null, hello.os === 'linux' || hello.os === 'darwin' ? 'Operating system' : 'Windows'), h('dd', null, [hello.osVersion, hello.edition].filter(Boolean).join(' · ') || '–'),
        h('dt', null, 'Make and model'), h('dd', null, makeText(dev) || '–'),
        h('dt', null, 'Architecture'), h('dd', null, hello.arch || '–'),
        h('dt', null, 'Agent'), h('dd', null, hello.version || '–'),
        h('dt', null, 'Addresses'), h('dd', null, (hello.ips || []).join(', ') || '–'),
        h('dt', null, 'MAC'), h('dd', null, (hello.macs || []).join(', ') || '–'),
        h('dt', null, 'Remote screen'), h('dd', null, { prompt_if_present: 'Asks first if someone is using it', always_prompt: 'Always asks first', unattended: 'Unattended (no prompt)' }[hello.consentMode] || hello.consentMode || '–'),
        h('dt', null, 'Enrolled'), h('dd', null, fmtTime(dev.createdAt) + ' via "' + dev.via + '"'))),
      h('div', { class: 'panel stack' }, h('h3', null, 'Name, group & notes'), h('label', { class: 'field' }, h('span', null, 'Display name'), name),
        h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Group'), group), h('label', { class: 'field', style: { flex: 1 } }, h('span', null, 'Tags (comma separated)'), tagsIn)), notes,
        actionButton('Save', async () => { await api('POST', `/api/devices/${id}/edit`, { name: name.value, notes: notes.value, group: group.value, tags: parseTags(tagsIn.value) }); dev.name = name.value.trim(); dev.notes = notes.value; dev.group = group.value.trim(); dev.tags = parseTags(tagsIn.value); S.devices = null; toast('Saved', 'ok'); }))),
    dev.online ? h('div', { class: 'panel', style: { marginTop: '16px' } }, h('div', { class: 'phead' }, h('h3', null, 'Performance'), h('span', { class: 'sub' }, 'Last hour')), perf) : null,
    healthPanel(dev, id),
    h('div', { class: 'panel', style: { marginTop: '16px' } }, h('div', { class: 'row spread' }, h('h3', null, 'Hardware inventory'), dev.online ? invBtn : null), inv));
  if (dev.online) {
    const my = routeToken;
    const loadPerf = async () => {
      try {
        const pts = await api('GET', `/api/devices/${id}/history`); if (my !== routeToken) return;
        clear(perf).append(h('div', { class: 'grid two' },
          h('div', { class: 'chart' }, h('div', { class: 'row spread small-text' }, h('b', null, 'CPU'), h('span', { class: 'muted' }, pts.length ? Math.round(pts[pts.length - 1].cpu) + '% now' : '')), sparkline(pts.map(p => p.cpu), { label: 'CPU usage' })),
          h('div', { class: 'chart' }, h('div', { class: 'row spread small-text' }, h('b', null, 'Memory'), h('span', { class: 'muted' }, pts.length ? Math.round(pts[pts.length - 1].mem) + '% now' : '')), sparkline(pts.map(p => p.mem), { label: 'Memory usage', color: 'var(--text2)' }))));
      } catch (e) { /* ignore */ }
    };
    loadPerf(); every(15000, loadPerf);
  }
}

// ---------- updates ----------
function tabUpdates(body, dev, id) {
  if (!needOnline(dev, body)) return;
  const wuBox = h('div'), wgBox = h('div'), log = h('pre', { class: 'out hidden' });
  let busy = false;
  const withLog = async fn => {
    if (busy) { toast('Another update operation is running from this page', 'bad'); return; }
    busy = true; log.classList.remove('hidden'); log.textContent = 'Working… (updates can take many minutes; you can leave this page)';
    try { await fn(); } finally { busy = false; }
  };
  const prog = job => { log.textContent = (job.progress || []).slice(-40).join('\n') || 'Working…'; };

  const unix = isLinux(dev), osName = dev.hello && dev.hello.os === 'darwin' ? 'macOS' : unix ? 'Linux' : 'Windows';
  const checkWU = actionButton(unix ? 'Check for updates' : 'Check for Windows updates', async () => {
    clear(wuBox).append(h('span', { class: 'spinner' }), ' Searching (this can take a few minutes)…');
    try {
      const r = await runCmd(id, 'updates.check', {}, { wait: 25, onProgress: prog });
      const ups = (r && r.updates) || [];
      const sel = new Set(ups.map(u => u.id));
      clear(wuBox).append(
        r && r.rebootPending ? h('div', { class: 'notice warn' }, 'A restart is pending on this PC.') : null,
        ups.length ? [table(unix ? [{ label: '' }, { label: 'Package' }, { label: 'Type' }, { label: 'Restart' }] : [{ label: '' }, { label: 'Update' }, { label: 'KB' }, { label: 'Size', num: true }, { label: 'Severity' }],
          ups.map(u => h('tr', null, h('td', { class: 'checkcell' }, h('input', { type: 'checkbox', checked: true, 'aria-label': 'Install ' + u.title, onchange: e => e.target.checked ? sel.add(u.id) : sel.delete(u.id) })),
            h('td', null, u.title),
            unix ? [h('td', null, (u.categories || [])[0] || ''), h('td', null, u.needsReboot ? 'Likely' : '')]
              : [h('td', null, (u.kb || []).map(k => 'KB' + k).join(' ')), h('td', { class: 'num' }, u.sizeMB + ' MB'), h('td', null, u.severity || '')])))]
          : h('p', null, osName + ' is up to date.'),
        ups.length ? h('div', { class: 'row', style: { marginTop: '10px' } },
          actionButton('Install selected', () => withLog(async () => {
            if (!sel.size) throw new Error('Nothing selected');
            const rr = await runCmd(id, 'updates.install', { ids: [...sel], reboot: false }, { wait: 5, onProgress: prog, keepAlive: true });
            log.textContent = 'Installed ' + (rr && rr.installed) + ' update(s).' + (rr && rr.rebootRequired ? ' A restart is required.' : '');
            toast('Updates finished', 'ok');
          }), 'primary'),
          actionButton('Install selected and restart if needed', () => withLog(async () => {
            if (!sel.size) throw new Error('Nothing selected');
            if (!(await confirmDialog('The PC will restart automatically (after a 60 second warning) if the updates need it.', 'Install', true))) return;
            const rr = await runCmd(id, 'updates.install', { ids: [...sel], reboot: true }, { wait: 5, onProgress: prog, keepAlive: true });
            log.textContent = 'Installed ' + (rr && rr.installed) + ' update(s).' + (rr && rr.rebootRequired ? ' Restarting…' : '');
          }))) : null);
    } catch (e) { clear(wuBox).append(h('div', { class: 'notice bad' }, e.message)); throw e; }
  });

  const mac = dev.hello && dev.hello.os === 'darwin', appTool = mac ? 'Homebrew' : 'winget';
  const checkWG = actionButton('Check for app updates (' + appTool + ')', async () => {
    clear(wgBox).append(h('span', { class: 'spinner' }), ' Checking…');
    try {
      const r = await runCmd(id, 'winget.list', {}, { wait: 25 });
      const pk = (r && r.packages) || [];
      const sel = new Set();
      clear(wgBox).append(pk.length ? [table([{ label: '' }, { label: 'App' }, { label: 'Id' }, { label: 'Installed' }, { label: 'Available' }],
        pk.map(p => h('tr', null, h('td', { class: 'checkcell' }, h('input', { type: 'checkbox', 'aria-label': 'Update ' + p.name, onchange: e => e.target.checked ? sel.add(p.id) : sel.delete(p.id) })),
          h('td', null, p.name), h('td', { class: 'mono' }, p.id), h('td', null, p.version), h('td', null, p.available)))),
        h('div', { class: 'row', style: { marginTop: '10px' } },
          actionButton('Upgrade selected', () => withLog(async () => {
            if (!sel.size) throw new Error('Nothing selected');
            const rr = await runCmd(id, 'winget.upgrade', { ids: [...sel] }, { wait: 5, onProgress: prog, keepAlive: true });
            log.textContent = JSON.stringify(rr && rr.results ? rr.results : rr, null, 1); toast('Upgrade finished', 'ok');
          }), 'primary'),
          actionButton('Upgrade all', () => withLog(async () => {
            if (!(await confirmDialog('Upgrade all ' + pk.length + ' apps? Apps that are open may be closed by their installers.', 'Upgrade all', true))) return;
            const rr = await runCmd(id, 'winget.upgrade', { all: true }, { wait: 5, onProgress: prog, keepAlive: true });
            log.textContent = JSON.stringify(rr && rr.results ? rr.results : rr, null, 1); toast('Upgrade finished', 'ok');
          })))] : h('p', null, 'All ' + appTool + '-managed apps are up to date.'),
      h('p', { class: 'muted' }, mac ? 'Only apps installed with Homebrew appear here. Apple software is under System updates; other apps update themselves.' : 'winget runs as SYSTEM here, so per-user installs may not appear.'));
    } catch (e) { clear(wgBox).append(h('div', { class: 'notice bad' }, e.message)); throw e; }
  });
  body.append(h('div', { class: 'panel' }, h('div', { class: 'row spread' }, h('h3', null, unix ? 'System updates' : 'Windows Update'), checkWU), wuBox),
    unix && !mac ? null : h('div', { class: 'panel' }, h('div', { class: 'row spread' }, h('h3', null, mac ? 'Homebrew apps' : 'Apps'), checkWG), wgBox),
    log);
  if (unix) checkWU.click(); // Linux and macOS have no slow Windows Update agent, so this opens ready
}

// ---------- processes ----------
function tabProcesses(body, dev, id) {
  if (!needOnline(dev, body)) return;
  let rows = [], filt = '', sortKey = 'memMB', desc = true;
  const out = h('div');
  const draw = () => {
    const f = rows.filter(p => !filt || (p.name + ' ' + (p.user || '') + ' ' + (p.path || '')).toLowerCase().includes(filt));
    f.sort((a, b) => { const x = a[sortKey], y = b[sortKey]; const c = typeof x === 'string' || typeof y === 'string' ? String(x || '').localeCompare(String(y || '')) : (x || 0) - (y || 0); return desc ? -c : c; });
    const th = (k, l, num) => h('th', { class: 'sort' + (num ? ' num' : ''), onclick: () => { desc = sortKey === k ? !desc : true; sortKey = k; draw(); } }, l + (sortKey === k ? (desc ? ' ▼' : ' ▲') : ''));
    clear(out).append(h('div', { class: 'tablewrap' }, h('table', null,
      h('thead', null, h('tr', null, th('name', 'Name'), th('pid', 'PID', 1), th('cpu', 'CPU s', 1), th('memMB', 'Memory MB', 1), th('user', 'User'), h('th'))),
      h('tbody', null, f.slice(0, 600).map(p => h('tr', null, h('td', { title: p.path || '' }, p.name), h('td', { class: 'num' }, p.pid), h('td', { class: 'num' }, p.cpu == null ? '' : p.cpu), h('td', { class: 'num' }, p.memMB),
        h('td', null, p.user || ''), h('td', null, actionButton('End', async () => {
          if (!(await confirmDialog(`End ${p.name} (PID ${p.pid})? Unsaved work in it will be lost.`, 'End process', true))) return;
          await runCmd(id, 'process.kill', { pid: p.pid }); toast('Ended ' + p.name, 'ok'); load();
        }, 'danger small'))))))));
  };
  const load = async () => {
    try { rows = (await runCmd(id, 'process.list', {}, { wait: 30 })) || []; draw(); } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); }
  };
  body.append(h('div', { class: 'panel' }, h('div', { class: 'row spread', style: { marginBottom: '10px' } }, h('h3', null, 'Processes'),
    h('div', { class: 'row' }, filterBox(v => { filt = v; draw(); }), actionButton('Refresh', load))), out));
  clear(out).append(h('span', { class: 'spinner' })); load();
}

// ---------- services ----------
function tabServices(body, dev, id) {
  if (!needOnline(dev, body)) return;
  let rows = [], filt = '', onlyRunning = false;
  const out = h('div');
  const svc = async (name, a) => { await runCmd(id, 'service.control', { name, action: a }, { wait: 60 }); toast(`${name}: ${a} done`, 'ok'); load(); };
  const draw = () => {
    const f = rows.filter(s => (!filt || (s.name + ' ' + (s.display || '')).toLowerCase().includes(filt)) && (!onlyRunning || s.state === 'Running'));
    clear(out).append(table([{ label: 'Name' }, { label: 'Display name' }, { label: 'State' }, { label: 'Startup' }, { label: '' }],
      f.map(s => h('tr', null, h('td', { class: 'mono' }, s.name), h('td', null, s.display), h('td', null, s.state), h('td', null, s.start),
        h('td', null, h('div', { class: 'row', style: { gap: '4px' } },
          s.state === 'Running' ? [actionButton('Restart', () => svc(s.name, 'restart'), 'small'), actionButton('Stop', async () => { if (await confirmDialog('Stop ' + s.name + '?', 'Stop', true)) await svc(s.name, 'stop'); }, 'small danger')]
            : actionButton('Start', () => svc(s.name, 'start'), 'small'),
          h('select', { 'aria-label': 'Startup type of ' + s.name, onchange: async e => { const v = e.target.value; e.target.value = ''; if (v) { try { await svc(s.name, v); } catch (x) { toast(x.message, 'bad'); } } } },
            h('option', { value: '' }, 'Startup…'), h('option', { value: 'auto' }, 'Automatic'), h('option', { value: 'manual' }, 'Manual'), h('option', { value: 'disable' }, 'Disabled'))))))));
  };
  const load = async () => { try { rows = (await runCmd(id, 'service.list', {}, { wait: 30 })) || []; draw(); } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); } };
  body.append(h('div', { class: 'panel' }, h('div', { class: 'row spread', style: { marginBottom: '10px' } }, h('h3', null, 'Services'),
    h('div', { class: 'row' }, h('label', null, h('input', { type: 'checkbox', onchange: e => { onlyRunning = e.target.checked; draw(); } }), ' Running only'), filterBox(v => { filt = v; draw(); }), actionButton('Refresh', load))), out));
  clear(out).append(h('span', { class: 'spinner' })); load();
}

// ---------- event logs ----------
function tabEvents(body, dev, id) {
  if (!needOnline(dev, body)) return;
  const log = h('select', { 'aria-label': 'Log' }, ['System', 'Application', 'Security', 'Setup'].map(x => h('option', null, x)));
  const lvl = h('select', { 'aria-label': 'Level' }, [['errors', 'Errors'], ['warnings', 'Errors & warnings'], ['all', 'Everything']].map(([v, l]) => h('option', { value: v, selected: v === 'warnings' }, l)));
  const cnt = h('select', { 'aria-label': 'Number of entries' }, [25, 50, 100, 200].map(n => h('option', { value: n, selected: n === 50 }, n + ' entries')));
  const out = h('div');
  const load = actionButton('Load', async () => {
    clear(out).append(h('span', { class: 'spinner' }));
    try {
      const r = (await runCmd(id, 'eventlog', { log: log.value, level: lvl.value, count: Number(cnt.value) }, { wait: 30 })) || [];
      clear(out).append(table([{ label: 'Time' }, { label: 'Level' }, { label: 'Source' }, { label: 'ID', num: true }, { label: 'Message' }],
        r.map(e => h('tr', null, h('td', null, fmtTime(e.time)), h('td', null, e.level), h('td', null, e.provider), h('td', { class: 'num' }, e.id), h('td', { style: { whiteSpace: 'pre-wrap' } }, e.message))), { empty: 'No matching events' }));
    } catch (e) { clear(out).append(h('div', { class: 'notice bad' }, e.message)); throw e; }
  });
  body.append(h('div', { class: 'panel' }, h('div', { class: 'row', style: { marginBottom: '10px' } }, h('h3', { style: { margin: 0 } }, 'Event logs'), log, lvl, cnt, load), out));
}

// ---------- history ----------
async function tabJobs(body, dev, id) {
  const out = h('div', null, h('span', { class: 'spinner' })); body.append(h('div', { class: 'panel' }, h('h3', null, 'Recent commands (since the server started)'), out));
  try {
    const jobs = await api('GET', `/api/devices/${id}/jobs`);
    clear(out).append(table([{ label: 'Started' }, { label: 'Command' }, { label: 'Status' }, { label: 'Result' }],
      jobs.map(j => h('tr', null, h('td', null, fmtTime(j.created)), h('td', { class: 'mono' }, j.name), h('td', null, j.status), h('td', { class: 'mono' }, j.err || (j.progress || []).slice(-1)[0] || ''))), { empty: 'No commands yet' }));
  } catch (e) { clear(out).append(e.message); }
}

// ---------- tools: message, RDP, agent ----------
function tabTools(body, dev, id) {
  if (!needOnline(dev, body)) return;
  const title = h('input', { type: 'text', placeholder: 'Title (optional)', maxLength: 80 });
  const text = h('textarea', { rows: 3, maxLength: 500, placeholder: 'Message to show on the PC', 'aria-label': 'Message to show on the PC', style: { width: '100%' } });
  const rdp = h('div', null, h('span', { class: 'muted' }, 'Loading…'));
  const tun = h('div');
  const loadRdp = async () => {
    try {
      const r = await runCmd(id, 'rdp.status', {}, { wait: 20 });
      clear(rdp).append(h('dl', { class: 'kv' }, h('dt', null, 'Remote Desktop'), h('dd', null, r.supported ? (r.enabled ? 'Enabled' : 'Disabled') : 'Not available on Windows Home'),
        h('dt', null, 'Port'), h('dd', null, r.port), h('dt', null, 'Network Level Auth'), h('dd', null, r.nla ? 'On' : 'Off'), h('dt', null, 'Edition'), h('dd', null, r.edition)),
        r.supported ? h('div', { class: 'row' }, r.enabled ? actionButton('Disable RDP', async () => { await runCmd(id, 'rdp.disable', {}, { wait: 30 }); loadRdp(); }, 'danger') : actionButton('Enable RDP', async () => { await runCmd(id, 'rdp.enable', {}, { wait: 30 }); loadRdp(); })) : null);
    } catch (e) { clear(rdp).append(h('div', { class: 'notice bad' }, e.message)); }
  };
  const mins = h('select', null, [[15, '15 minutes'], [30, '30 minutes'], [60, '1 hour'], [240, '4 hours']].map(([v, l]) => h('option', { value: v, selected: v === 30 }, l)));
  const openTun = actionButton('Open RDP tunnel', async () => {
    const t = await api('POST', `/api/devices/${id}/rdp/open`, { minutes: Number(mins.value) });
    const addr = `${t.bind}:${t.port}`;
    clear(tun).append(h('div', { class: 'notice' }, 'Tunnel open until ' + fmtTime(t.expires) + '. One connection only. Connect your RDP client to: ', h('strong', { class: 'mono' }, addr), ' ', copyButton(() => addr),
      h('p', { class: 'muted' }, 'Sign in with a local administrator account. The tunnel listens on the server\'s ' + t.bind + ' address; reach it over Tailscale or SSH port-forwarding if that is loopback.'),
      h('div', { class: 'row' },
        h('button', { type: 'button', class: 'primary', onclick: () => {
          // A ready-made .rdp file: opens Windows Remote Desktop (or Microsoft Remote Desktop on a Mac) straight at the tunnel.
          const rdpText = ['full address:s:' + addr, 'prompt for credentials:i:1', 'screen mode id:i:1', 'compression:i:1', 'networkautodetect:i:1', 'bandwidthautodetect:i:1', 'connection type:i:7', 'bitmapcachepersistenable:i:1', 'redirectclipboard:i:1', 'audiomode:i:2', ''].join('\r\n');
          const a = h('a', { href: URL.createObjectURL(new Blob([rdpText], { type: 'application/x-rdp' })), download: (dev.name || 'pc').replace(/[^A-Za-z0-9._-]+/g, '-') + '.rdp' });
          document.body.append(a); a.click(); a.remove();
        } }, 'Download .rdp file'),
        actionButton('Close tunnel', async () => { await api('DELETE', '/api/tunnels/' + t.id); clear(tun); }, 'small'))));
  });
  const upd = actionButton('Update agent now', async () => { const r = await runCmd(id, 'agent.update', {}, { wait: 60 }); toast(r && r.message ? r.message : 'Update requested', 'ok'); });
  const uninst = actionButton('Uninstall agent', async () => {
    if (!(await confirmDialog('Uninstall the Helm agent from ' + dev.name + '? You will lose all remote access to it.', 'Uninstall', true))) return;
    await runCmd(id, 'agent.uninstall', {}, { wait: 30 }); toast('Uninstall requested', 'ok');
  }, 'danger');
  body.append(
    h('div', { class: 'panel stack' }, h('h3', null, 'Message the user'), title, text,
      h('div', null, actionButton('Show message', async () => { await runCmd(id, 'msg', { title: title.value, text: text.value }, { wait: 20 }); toast('Message shown', 'ok'); }))),
    h('div', { class: 'panel stack' }, h('h3', null, 'Remote Desktop (RDP)'), h('p', { class: 'muted', style: { margin: 0 } }, 'The fastest way to work on a PC: a real Remote Desktop connection at full speed. Enable it, open a tunnel, then open the .rdp file.'), rdp,
      h('div', { class: 'row' }, h('label', null, 'Tunnel for ', mins), openTun), tun),
    h('div', { class: 'panel stack' }, h('h3', null, 'Agent'), h('p', { class: 'muted' }, 'Version ' + ((dev.hello && dev.hello.version) || '?')), h('div', { class: 'row' }, upd, uninst)));
  loadRdp();
}

// ---------- terminal ----------
const agentAtLeast = (dev, want) => { const a = /^v?(\d+)\.(\d+)\.(\d+)/.exec((dev.hello && dev.hello.version) || ''); if (!a) return true; const w = want.split('.').map(Number); for (let i = 0; i < 3; i++) if (+a[i + 1] !== w[i]) return +a[i + 1] > w[i]; return true; };
function tabTerminal(body, dev, id) {
  if (!needOnline(dev, body)) return;
  if (dev.hello && dev.hello.os === 'linux' || agentAtLeast(dev, '2.1.0')) return tabTerminalPty(body, dev, id);
  return tabTerminalLine(body, dev, id);
}
// The line-based terminal, for agents before 2.1.0 and systems without a pseudo-terminal (Windows before 10 version 1809).
function tabTerminalLine(body, dev, id, shell) {
  const out = h('pre', { class: 'out term' });
  const input = h('input', { type: 'text', style: { flex: 1, fontFamily: 'var(--mono)' }, placeholder: 'Type a command and press Enter', autocomplete: 'off', spellcheck: false, disabled: true });
  const shellSel = h('select', null, h('option', { value: 'powershell' }, 'PowerShell'), h('option', { value: 'cmd' }, 'Command Prompt'));
  if (shell) shellSel.value = shell;
  if (isLinux(dev)) shellSel.classList.add('hidden');
  const status = h('span', { class: 'muted' }, 'Not connected');
  const hist = []; let hi = 0, ws = null;
  const add = (txt, cls) => { const s = h('span', { class: cls || '' }, txt); out.append(s); if (out.childNodes.length > 4000) out.removeChild(out.firstChild); out.scrollTop = out.scrollHeight; };
  const stop = () => { if (ws) { ws.close(); ws = null; } };
  onLeave(stop);
  const connect = actionButton('Connect', async () => {
    stop(); clear(out); status.textContent = 'Connecting…';
    await ensureStepUp();
    const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/ui?kind=term&device=${encodeURIComponent(id)}&csrf=${encodeURIComponent(S.csrf)}&shell=${shellSel.value}`;
    ws = new WebSocket(url);
    ws.onopen = () => { status.textContent = 'Connected (runs as ' + (isLinux(dev) ? 'root' : 'SYSTEM') + ')'; input.disabled = false; input.focus(); };
    ws.onmessage = ev => {
      if (typeof ev.data !== 'string') return;
      let m; try { m = JSON.parse(ev.data); } catch (e) { return; }
      if (m.t === 'out') add(m.d); else if (m.t === 'status') add('[' + m.msg + ']\n', 'echo'); else if (m.t === 'error') add('[error: ' + m.msg + ']\n', 'err');
    };
    ws.onclose = () => { status.textContent = 'Disconnected'; input.disabled = true; ws = null; };
    ws.onerror = () => { status.textContent = 'Connection failed (is another terminal open for this PC?)'; };
  });
  input.addEventListener('keydown', e => {
    if (e.key === 'Enter' && ws && ws.readyState === 1) {
      const line = input.value; if (line.trim()) { hist.push(line); hi = hist.length; }
      add(line + '\n', 'echo'); ws.send(JSON.stringify({ t: 'in', d: line + '\n' })); input.value = '';
    } else if (e.key === 'ArrowUp' && hist.length) { hi = Math.max(0, hi - 1); input.value = hist[hi]; e.preventDefault(); }
    else if (e.key === 'ArrowDown' && hist.length) { hi = Math.min(hist.length, hi + 1); input.value = hist[hi] || ''; e.preventDefault(); }
  });
  body.append(h('div', { class: 'panel stack' },
    h('div', { class: 'row' }, shellSel, connect, actionButton('Disconnect', async () => { const was = !!ws || broken; stop(); if (was) { status.className = 'notice'; status.textContent = 'Disconnected'; } }, 'small'), status),
    out, h('div', { class: 'row', style: { flexWrap: 'nowrap' } }, input),
    h('p', { class: 'muted' }, 'Commands run as ' + (isLinux(dev) ? 'root' : 'SYSTEM') + ', without a prompt to the person at the PC. Interactive programs (editors, prompts that wait for input) are not supported.')));
  if (shell) setTimeout(() => connect.click(), 1200); // the first attempt must have ended on the PC
}

// A real terminal: a shell on a pseudo-terminal in the PC, shown with xterm.js. Editors, top, sudo prompts,
// tab completion, the arrow keys, Ctrl+C and window resizing all work the way they do over ssh.
const loadedAssets = {};
function loadAsset(src) {
  if (!loadedAssets[src]) loadedAssets[src] = new Promise((ok, bad) => {
    const el = src.endsWith('.css') ? h('link', { rel: 'stylesheet', href: src }) : h('script', { src });
    el.onload = () => ok(); el.onerror = () => { delete loadedAssets[src]; bad(new Error('Could not load ' + src)); };
    document.head.append(el);
  });
  return loadedAssets[src];
}

function tabTerminalPty(body, dev, id) {
  const inSession = body.classList.contains('sessionbody');
  const host = h('div', { class: 'xterm-host', style: { height: inSession ? 'calc(100vh - 150px)' : '460px' } });
  const status = h('span', { class: 'muted' }, 'Not connected'), unix = isLinux(dev), who = unix ? 'root' : 'SYSTEM';
  const shellSel = h('select', { 'aria-label': 'Shell' }, h('option', { value: 'powershell' }, 'PowerShell'), h('option', { value: 'cmd' }, 'Command Prompt'));
  shellSel.addEventListener('change', () => connect());
  let ws = null, term = null, fit = null, ro = null;
  const send = o => { if (ws && ws.readyState === 1) ws.send(JSON.stringify(o)); };
  const stop = () => { if (ws) { ws.onclose = null; ws.close(); ws = null; } status.textContent = 'Disconnected'; };
  onLeave(() => { stop(); if (ro) ro.disconnect(); if (term) term.dispose(); });
  const connect = async () => {
    stop(); status.textContent = 'Connecting…';
    try {
      await Promise.all([loadAsset('/xterm.css'), loadAsset('/xterm.js')]);
      await loadAsset('/xterm-fit.js');
      await ensureStepUp();
    } catch (e) { status.textContent = e.message; return; }
    if (!term) {
      term = new window.Terminal({ cursorBlink: true, fontSize: 14, scrollback: 5000, allowProposedApi: true, windowsPty: unix ? undefined : { backend: 'conpty', buildNumber: 19045 },
        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
        theme: { background: '#0b0f14', foreground: '#d7e0e8', cursor: '#e3b04b', selectionBackground: '#3a5877' } });
      fit = new window.FitAddon.FitAddon(); term.loadAddon(fit);
      term.open(host); fit.fit();
      term.onData(d => send({ t: 'in', d }));
      term.onResize(({ cols, rows }) => send({ t: 'resize', cols, rows }));
      ro = new ResizeObserver(() => { try { fit.fit(); } catch (e) { /* hidden */ } }); ro.observe(host);
    } else term.reset();
    const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/ui?kind=term&device=${encodeURIComponent(id)}&csrf=${encodeURIComponent(S.csrf)}` + (unix ? '' : '&shell=' + shellSel.value);
    const sock = ws = new WebSocket(url);
    sock.onopen = () => { status.textContent = 'Connected (runs as ' + who + ')'; fit.fit(); send({ t: 'resize', cols: term.cols, rows: term.rows }); term.focus(); };
    sock.onmessage = ev => {
      if (typeof ev.data !== 'string') return;
      let m; try { m = JSON.parse(ev.data); } catch (e) { return; }
      if (m.t === 'out') term.write(m.d);
      else if (m.t === 'mode') { if (!m.pty) { stop(); card.remove(); tabTerminalLine(body, dev, id, shellSel.value); } }
      else if (m.t === 'status' && m.msg !== 'connected') term.writeln('\x1b[90m[' + m.msg + ']\x1b[0m');
      else if (m.t === 'error') term.writeln('\x1b[31m[' + m.msg + ']\x1b[0m');
    };
    sock.onclose = () => { if (ws === sock) { ws = null; status.textContent = 'Disconnected. Press Reconnect to start a new shell.'; } };
    sock.onerror = () => { status.textContent = 'Connection failed (is another terminal open for this PC?)'; };
  };
  const card = h('div', { class: 'panel stack' },
    h('div', { class: 'row' }, unix ? null : shellSel, actionButton('Reconnect', connect), actionButton('Disconnect', async () => { const was = !!ws || broken; stop(); if (was) { status.className = 'notice'; status.textContent = 'Disconnected'; } }, 'small'), status), host,
    h('p', { class: 'muted', style: { margin: 0 } }, 'A real terminal on this PC, running as ' + who + ' with no prompt to the person at the PC. Copy and paste work with Ctrl+Shift+C and Ctrl+Shift+V.'));
  body.append(card);
  connect();
}

// ---------- files ----------
function tabFiles(body, dev, id) {
  if (!needOnline(dev, body)) return;
  let cwd = '';
  const crumbs = h('div', { class: 'row' }), list = h('div');
  const unix = isLinux(dev), SEP = unix ? '/' : '\\';
  const join = (a, b) => a ? (a.endsWith(SEP) ? a + b : a + SEP + b) : b;
  const parent = p => {
    if (unix) { const t = p.replace(/\/+$/, ''); const i = t.lastIndexOf('/'); return i <= 0 ? '/' : t.slice(0, i); }
    const t = p.replace(/\\+$/, ''); const i = t.lastIndexOf('\\');
    return i < 0 ? '' : (i <= 2 && /^[A-Za-z]:$/.test(t.slice(0, i)) ? t.slice(0, i) + '\\' : t.slice(0, i));
  };
  const pathInput = h('input', { type: 'text', style: { flex: 1, minWidth: '14em', fontFamily: 'var(--mono)' }, placeholder: unix ? '/' : 'C:\\' });
  const go = async p => {
    clear(list).append(h('span', { class: 'spinner' }));
    try {
      const r = await runCmd(id, 'file.list', { path: p }, { wait: 30 });
      cwd = r.path || ''; pathInput.value = cwd;
      const ents = r.entries || [];
      clear(list).append(r.truncated ? h('div', { class: 'notice warn' }, 'Only the first 5000 entries are shown.') : null,
        table([{ label: 'Name' }, { label: 'Size', num: true }, { label: 'Modified' }, { label: '' }],
          [cwd && !(unix && cwd === '/') ? h('tr', null, h('td', { colSpan: 4 }, h('a', { href: '#', onclick: e => { e.preventDefault(); go(parent(cwd)); } }, '⬑ ..'))) : null].concat(ents.map(en => {
            const full = join(cwd, en.name);
            return h('tr', null,
              h('td', { class: 'fname' }, en.dir ? h('a', { href: '#', onclick: e => { e.preventDefault(); go(full); } }, icon('folder'), en.name) : [icon('file'), en.name]),
              h('td', { class: 'num' }, en.dir || !cwd ? '' : fmtBytes(en.size)), h('td', null, en.mtime ? fmtTime(en.mtime * 1000) : ''),
              h('td', null, cwd ? h('div', { class: 'row', style: { gap: '4px' } },
                en.dir ? null : actionButton('Download', async () => { await ensureStepUp(); const a = h('a', { href: `/api/devices/${id}/download?path=${encodeURIComponent(full)}`, download: '' }); document.body.append(a); a.click(); a.remove(); }, 'small'),
                actionButton('Rename', async () => {
                  const nn = prompt('New name', en.name); if (!nn || nn === en.name) return;
                  await runCmd(id, 'file.rename', { from: full, to: join(cwd, nn) }); go(cwd);
                }, 'small'),
                actionButton('Delete', async () => { if (!(await confirmDialog('Delete ' + full + (en.dir ? ' and everything in it' : '') + '? This cannot be undone.', 'Delete', true))) return; await runCmd(id, 'file.delete', { path: full }); go(cwd); }, 'small danger')) : null));
          })), { empty: 'Empty folder' }));
    } catch (e) { clear(list).append(h('div', { class: 'notice bad' }, e.message)); }
  };
  pathInput.addEventListener('keydown', e => { if (e.key === 'Enter') go(pathInput.value.trim()); });
  const fileIn = h('input', { type: 'file', 'aria-label': 'File to upload' });
  const up = actionButton('Upload here', async () => {
    const f = fileIn.files[0]; if (!f) throw new Error('Choose a file first');
    if (!cwd) throw new Error('Open a folder first');
    await ensureStepUp();
    const target = join(cwd, f.name);
    const res = await fetch(`/api/devices/${id}/upload?path=${encodeURIComponent(target)}`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf }, body: f });
    if (!res.ok) { let m = res.statusText; try { m = (await res.json()).error || m; } catch (x) { /* none */ } if (res.status === 409 && /exist/i.test(m) && await confirmDialog(target + ' already exists. Overwrite?', 'Overwrite', true)) {
      const r2 = await fetch(`/api/devices/${id}/upload?path=${encodeURIComponent(target)}&overwrite=1`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf }, body: f });
      if (!r2.ok) throw new Error('Upload failed'); } else throw new Error(m); }
    toast('Uploaded ' + f.name, 'ok'); fileIn.value = ''; go(cwd);
  });
  body.append(h('div', { class: 'panel stack' }, h('h3', null, 'Files'),
    h('div', { class: 'row', style: { flexWrap: 'nowrap' } }, h('button', { onclick: () => go('') }, 'Drives'), pathInput, h('button', { onclick: () => go(pathInput.value.trim()) }, 'Go'),
      actionButton('New folder', async () => { if (!cwd) throw new Error('Open a folder first'); const n = prompt('Folder name'); if (!n) return; await runCmd(id, 'file.mkdir', { path: join(cwd, n) }); go(cwd); })),
    list, h('div', { class: 'row' }, fileIn, up),
    h('p', { class: 'muted' }, unix ? 'Runs as root. The system folders of ' + (dev.hello.os === 'darwin' ? 'macOS' : 'Linux') + ' cannot be deleted or renamed here.' : 'Runs as SYSTEM. The system folders of Windows cannot be deleted or renamed here.')));
  go('');
}

// ---------- remote screen ----------
function tabScreen(body, dev, id) {
  if (!needOnline(dev, body)) return;
  const canvas = h('canvas', { tabIndex: 0, width: 640, height: 360 });
  const pauseText = h('div'), pause = h('div', { class: 'screenpause hidden', role: 'status' }, h('span', { class: 'spinner' }), pauseText);
  const box = h('div', { class: 'screenbox' }, canvas, pause);
  const status = h('div', { class: 'notice' }, 'Not connected. If someone is using the PC they are asked to allow the session first. At the sign-in screen, or when nobody has touched the PC for 5 minutes, it connects directly.');
  const ctx = canvas.getContext('2d', { alpha: false });
  let ws = null, chain = Promise.resolve(), viewOnly = false, live = false, lastMove = 0, lastRepair = -5000;
  // live numbers for the stats line: frames and bytes per second, and how long the picture takes to answer an action
  const st = { frames: 0, bytes: 0, since: performance.now(), fps: 0, kbps: 0, resp: 0, acted: 0 };
  const stats = h('span', { class: 'muted small-text screenstats' });
  const tickStats = () => { const n = performance.now(), dt = (n - st.since) / 1000; if (dt < 1) return; st.fps = Math.round(st.frames / dt); st.kbps = Math.round(st.bytes * 8 / dt / 1000); st.frames = 0; st.bytes = 0; st.since = n; stats.textContent = live ? st.fps + ' fps · ' + (isDirect ? isDirect + ' · ' : '') + (st.kbps >= 1000 ? (st.kbps / 1000).toFixed(1) + ' Mbit/s' : st.kbps + ' kbit/s') + (st.resp ? ' · responds in ' + Math.round(st.resp) + ' ms' : '') + (st.perf ? ' · PC: capture ' + st.perf.grab + ' ms, encode ' + st.perf.enc + ' ms · link ' + st.perf.net + ' ms · ' + st.perf.win + ' in flight · target ' + st.perf.target + ' fps' + (st.perf.cap ? ' · connection carries ' + (st.perf.cap / 128).toFixed(1) + ' Mbit/s' : '') : '') : ''; };
  every(1000, tickStats);
  let route = null, isDirect = '';
  const send = o => { if (ws && ws.readyState === 1 && live) { if (o.t === 'md' || o.t === 'kd' || o.t === 'wh') st.acted = performance.now(); const s = JSON.stringify(o); if (!route || !route.send(s)) ws.send(s); } };
  // For going on after a break: the name the server gave this session, and whether it is being set up again just now.
  let keep = '', broken = false, heard = 0, retry = 0, chosenMon = -1;
  const setBroken = (on, msg) => { broken = on; live = live && !on; if (msg) pauseText.textContent = msg; pause.classList.toggle('hidden', !on); };
  const stop = () => { keep = ''; clearTimeout(retry); setBroken(false); if (route) { route.close(); route = null; } if (ws) { ws.close(); ws = null; } live = false; };
  onLeave(() => { stop(); });

  const q = h('select', null, [[35, 'Low quality'], [55, 'Medium quality'], [75, 'High quality']].map(([v, l]) => h('option', { value: v, selected: v === 55 }, l)));
  const fps = h('select', null, [[10, '10 fps'], [20, '20 fps'], [30, '30 fps'], [60, 'Up to 60 fps']].map(([v, l]) => h('option', { value: v, selected: v === 30 }, l)));
  const scale = h('select', null, [[1, 'Full size'], [2, 'Half size (faster)']].map(([v, l]) => h('option', { value: v, selected: v === 1 }, l)));
  const tune = () => send({ t: 'q', q: Number(q.value), fps: Number(fps.value), scale: Number(scale.value), cp: true }); // cp: this viewer can copy parts of its own picture
  [q, fps, scale].forEach(x => x.addEventListener('change', tune));
  const vo = h('input', { type: 'checkbox' }), dr = h('input', { type: 'checkbox', checked: store.get('direct', true), onchange: () => store.set('direct', dr.checked) });
  const mon = h('select', { class: 'hidden', 'aria-label': 'Monitor' });
  mon.addEventListener('change', () => { chosenMon = Number(mon.value); send({ t: 'mon', b: chosenMon }); });
  const showMonitors = m => {
    if (chosenMon >= 0 && m.list && chosenMon < m.list.length && chosenMon !== m.cur) send({ t: 'mon', b: chosenMon }); // after a break the PC shows its main one
    if (!m.list || m.list.length < 2) { mon.classList.add('hidden'); return; }
    clear(mon).append(...m.list.map((x, i) => h('option', { value: i, selected: i === m.cur }, 'Monitor ' + (i + 1) + (x.primary ? ' (main)' : '') + ' ' + x.w + '×' + x.h)));
    mon.classList.remove('hidden');
  };
  const clipFromPC = async m => {
    if (!m.ok) { toast('Could not read the PC\u2019s clipboard', 'bad'); return; }
    if (!m.s) { toast('The PC\u2019s clipboard has no text', 'ok'); return; }
    try { await navigator.clipboard.writeText(m.s); toast('PC clipboard copied. Paste it here.', 'ok'); }
    catch (e) { const ta = h('textarea', { readOnly: true, rows: 8, style: { width: '100%' } }); ta.value = m.s; modal('PC clipboard', h('div', { class: 'stack' }, h('p', { class: 'muted' }, 'Your browser blocked automatic copying. Select the text below and copy it.'), ta)); }
  };
  const sendClip = async () => {
    try { const t = await navigator.clipboard.readText(); if (!t) { toast('Your clipboard has no text', 'ok'); return; } send({ t: 'clipset', s: t.slice(0, 262144) }); toast('Sent your clipboard to the PC. Paste it there.', 'ok'); }
    catch (e) { toast('Your browser did not allow reading the clipboard', 'bad'); }
  };

  // Nobody answers at the PC: connect anyway. The server asks for a fresh code, logs it, and the PC shows a notice.
  const connectNow = () => actionButton('Connect now', async () => { await api('POST', `/api/devices/${id}/connect-now`, {}); }, 'primary small');
  const askingNote = now => [h('span', { class: 'spinner' }), ' Asking the person at the PC to allow this. They have a minute to answer. ',
    now ? h('span', { class: 'asknow' }, connectNow(), h('span', { class: 'muted small-text' }, ' does not wait for an answer. The PC shows that you are connected, and the activity log keeps it.'))
      : h('span', { class: 'muted small-text' }, dev.hello.consentMode === 'always_prompt' ? 'This PC is set to always ask.' : '')];

  // The native Helm Viewer app: it gets a one-time ticket through a helm:// link, so nothing secret is typed or saved. A browser
  // does not say whether the app opened, but the server knows when the ticket is used, so this page follows that.
  const vtitle = h('h3', { style: { margin: 0 } }), vtext = h('div', { class: 'stack', style: { gap: '10px' } }), vbtns = h('div', { class: 'row' });
  let follow = 0;
  onLeave(() => { follow = 0; });
  const show = (title, text, btns) => { vtitle.textContent = title; clear(vtext).append(...[].concat(text).map(t => typeof t === 'string' ? h('p', { class: 'muted', style: { margin: 0 } }, t) : t)); clear(vbtns).append(...(btns || [])); };
  const again = (label, cls) => actionButton(label, () => launch(), cls || 'primary');
  const useBrowser = () => h('button', { type: 'button', onclick: () => { follow = 0; mode('browser', false); } }, 'Use the browser this time');
  const launch = async () => {
    await ensureStepUp();
    const r = await api('POST', '/api/viewer-ticket', { device: id, viewOnly: vo.checked });
    const light = document.documentElement.dataset.theme === 'light', acc = HELM_ACCENTS[helmLook().accent][light ? 'l' : 'd']; // its window wears the console's colours
    const href = 'helm://viewer?server=' + encodeURIComponent(location.origin) + '&ticket=' + encodeURIComponent(r.ticket) + '&name=' + encodeURIComponent(dev.name) + (vo.checked ? '&viewonly=1' : '') + '&mode=' + (light ? 'light' : 'dark') + '&accent=' + acc[0].slice(1) + '&ink=' + acc[3].slice(1);
    const run = ++launches; follow = run;
    show('Opening Helm Viewer…', 'If your browser asks, allow it to open Helm Viewer. Tick \u201cAlways allow\u201d and it opens straight away next time.', [useBrowser()]);
    const a = h('a', { href, style: { display: 'none' } }); document.body.append(a); a.click(); a.remove();
    const t0 = performance.now(); let last = '', missed = false, coded = false;
    while (follow === run) {
      await new Promise(ok => setTimeout(ok, last === 'connected' ? 2500 : 600));
      if (follow !== run) return;
      let v; try { v = (await rawFetch('GET', '/api/viewer-ticket/' + r.ticket)).data; } catch (e) { continue; }
      if (!v) return;
      if (!v.state) {
        if (missed || performance.now() - t0 < 7000) continue;
        missed = true;
        show('Helm Viewer did not open', ['Either your browser is still waiting for your permission, or Helm Viewer is not installed on this computer.',
          h('div', null, 'If Windows said \u201cApplication not found\u201d, install it again. That also repairs the link the console uses.')],
        [again('Try again'), onWindows ? h('a', { class: 'btn', href: '/dl/Helm-Viewer-Setup.msi', download: 'Helm-Viewer-Setup.msi' }, 'Install Helm Viewer') : null, useBrowser()].filter(Boolean));
        continue;
      }
      if (v.state === 'asking' && v.code && !coded) { // Connect now was pressed in Helm Viewer: the code is entered here
        coded = true;
        try { await api('POST', `/api/devices/${id}/connect-now`, {}); } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); }
        continue;
      }
      if (v.state === last) continue;
      last = v.state;
      if (v.state === 'opening') show('Helm Viewer is open', h('p', { class: 'muted', style: { margin: 0 } }, h('span', { class: 'spinner' }), ' Contacting the PC…'));
      else if (v.state === 'asking') show('Waiting for the person at the PC', h('div', null, askingNote(v.now)));
      else if (v.state === 'reconnecting') show('Reconnecting…', h('p', { class: 'muted', style: { margin: 0 } }, h('span', { class: 'spinner' }), ' The connection broke off. Helm Viewer is setting it up again.'));
      else if (v.state === 'connected') show('Connected in Helm Viewer', 'The remote screen is in its own window. You can close this tab.');
      else {
        show(v.state === 'refused' ? 'Could not connect' : 'The session has ended', v.msg ? cap(v.msg) : 'Open it again whenever you need it.', [again('Open again'), useBrowser()]);
        return;
      }
    }
  };
  let launches = 0;
  const viewerLink = h('span', null, h('a', { href: '/dl/Helm-Viewer-Setup.msi', download: 'Helm-Viewer-Setup.msi' }, 'Download the installer'), h('span', { class: 'muted' }, ' (Start menu entry, removable from Settings > Apps) or '), h('a', { href: '/dl/Helm-Viewer.exe', download: 'Helm-Viewer.exe' }, 'the portable app'), '.');
  const connect = actionButton('Connect', async () => {
    stop(); status.className = 'notice'; status.textContent = 'Connecting…';
    await ensureStepUp();
    viewOnly = vo.checked;
    chosenMon = -1;
    dial(viewOnly ? '&viewOnly=1' : '');
  });
  // comeBack connects again with the name of the session. The server lets it go on for three minutes after a break.
  const comeBack = since => {
    clearTimeout(retry); setBroken(true, 'The connection broke off. Reconnecting…');
    status.className = 'notice'; status.textContent = 'Reconnecting…';
    if (performance.now() - since > 200000) { stop(); status.className = 'notice bad'; status.textContent = 'The connection was lost and could not be set up again.'; return; }
    dial('&resume=' + encodeURIComponent(keep), since);
  };
  every(1000, () => { // a link that dies without a word: the server says something every five seconds
    if (keep && ws && ws.readyState === 1 && performance.now() - heard > 15000) { const old = ws; old.onclose = old.onmessage = null; old.close(); ws = null; if (route) route.close(); comeBack(performance.now()); }
  });
  function dial(extra, since) {
    const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/ui?kind=screen&device=${encodeURIComponent(id)}&csrf=${encodeURIComponent(S.csrf)}` + extra;
    const sock = ws = new WebSocket(url); ws.binaryType = 'arraybuffer'; heard = performance.now();
    let refused = false;
    isDirect = '';
    const rt = route = dr.checked ? directRoute(ws, { message: d => got(d), ice: () => ice, changed: (on, way) => { isDirect = on ? way : ''; tickStats(); } }) : null;
    let looked = false, ice = [];
    const got = data => {
      heard = performance.now();
      if (typeof data === 'string') {
        let m; try { m = JSON.parse(data); } catch (e) { return; }
        if (m.t === 'rtc') { if (rt) rt.handle(m); return; }
        if (m.t === 'screen') { if (rt && !looked) { looked = true; rt.start(); } if (canvas.width !== m.w || canvas.height !== m.h) { canvas.width = m.w; canvas.height = m.h; } setBroken(false); live = true; status.className = 'notice'; status.textContent = 'Connected' + (viewOnly ? ' (view only)' : '') + '. Click the screen to send keyboard input.'; tune(); }
        else if (m.t === 'keep') { keep = m.k; since = 0; }
        else if (m.t === 'ice') { ice = m.ice || []; }
        else if (m.t === 'alive') { /* only shows that the link works */ }
        else if (m.t === 'again') { if (rt) rt.reset(); looked = false; setBroken(true, m.msg); status.className = 'notice'; status.textContent = 'Reconnecting…'; }
        else if (m.t === 'perf') { st.perf = m; }
        else if (m.t === 'notice') { toast(m.msg, 'bad'); }
        else if (m.t === 'fr') { chain = chain.then(() => { st.frames++; if (st.acted) { const d = performance.now() - st.acted; st.resp = st.resp ? st.resp * .7 + d * .3 : d; st.acted = 0; } send({ t: 'ack', n: m.n }); }); }
        else if (m.t === 'monitors') { showMonitors(m); }
        else if (m.t === 'clip') { clipFromPC(m); }
        else if (m.t === 'asking') { if (broken) pauseText.textContent = 'Waiting for the person at the PC…'; clear(status).append(...askingNote(m.now)); }
        else if (m.t === 'status') { if (live || m.msg !== 'connected') status.textContent = live ? 'Connected' : m.msg; }
        else if (m.t === 'error' || (m.t === 'consent' && m.ok === false)) { refused = true; keep = ''; setBroken(false); status.className = 'notice bad'; status.textContent = m.msg || 'Refused'; }
        return;
      }
      const buf = data; st.bytes += buf.byteLength;
      chain = chain.then(() => drawTiles(buf)).catch(() => { const n = performance.now(); if (n - lastRepair > 5000) { lastRepair = n; send({ t: 'refresh' }); } }); // a picture that did not decode: ask for a whole one
    };
    ws.onmessage = ev => got(ev.data);
    ws.onclose = ev => {
      if (rt) rt.close(); isDirect = ''; live = false;
      if (ws !== sock) return; // another one has taken its place, or Disconnect was pressed
      ws = null;
      if (keep && !refused && ev.code !== 1000 && ev.code !== 4001) { // broken, not closed
        const from = since || performance.now();
        setBroken(true, 'The connection broke off. Reconnecting…');
        clearTimeout(retry); retry = setTimeout(() => comeBack(from), since ? 2000 : 300);
        return;
      }
      setBroken(false);
      if (!status.classList.contains('bad')) status.textContent = 'Disconnected';
    };
    ws.onerror = () => { if (keep) return; status.className = 'notice bad'; status.textContent = 'Could not open a session (is one already open, or is the PC offline?)'; };
  }
  async function drawTiles(buf) {
    const dv = new DataView(buf); const n = dv.getUint16(0); let o = 2; const jobs = [];
    for (let i = 0; i < n; i++) {
      const x = dv.getUint16(o), y = dv.getUint16(o + 2), len = dv.getUint32(o + 8); o += 12;
      if (len === 6 && dv.getUint16(o) === 0x4843) { // "HC": scrolling, copy a part of the picture that is already here
        jobs.push({ x, y, w: dv.getUint16(o - 8), h: dv.getUint16(o - 6), sx: dv.getUint16(o + 2), sy: dv.getUint16(o + 4) }); o += len; continue;
      }
      // text and interface regions arrive as PNG (exact), pictures as JPEG
      const png = len > 4 && new Uint8Array(buf, o, 2)[0] === 0x89;
      jobs.push(createImageBitmap(new Blob([new Uint8Array(buf, o, len)], { type: png ? 'image/png' : 'image/jpeg' })).then(bmp => ({ bmp, x, y })));
      o += len;
    }
    for (const t of await Promise.all(jobs)) { // in order: copies use what is on the screen before the new tiles
      if (t.bmp) { ctx.drawImage(t.bmp, t.x, t.y); t.bmp.close(); }
      else ctx.drawImage(canvas, t.sx, t.sy, t.w, t.h, t.x, t.y, t.w, t.h);
    }
  }

  const frac = e => { const r = canvas.getBoundingClientRect(); return { x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) }; };
  canvas.addEventListener('mousemove', e => { const n = performance.now(); if (n - lastMove < 14) return; lastMove = n; send(Object.assign({ t: 'mm' }, frac(e))); });
  canvas.addEventListener('mousedown', e => { canvas.focus(); e.preventDefault(); send(Object.assign({ t: 'md', b: e.button }, frac(e))); });
  canvas.addEventListener('mouseup', e => { e.preventDefault(); send(Object.assign({ t: 'mu', b: e.button }, frac(e))); });
  canvas.addEventListener('contextmenu', e => e.preventDefault());
  // Drop a file on the screen to send it to the PC.
  const dropHint = h('div', { class: 'muted small-text' }, 'Tip: drag a file onto the screen to send it to this PC.');
  canvas.addEventListener('dragover', e => { if (live && !vo.checked && e.dataTransfer && [...e.dataTransfer.types].includes('Files')) { e.preventDefault(); canvas.style.outline = '2px dashed var(--accent)'; } });
  canvas.addEventListener('dragleave', () => { canvas.style.outline = ''; });
  canvas.addEventListener('drop', async e => {
    canvas.style.outline = ''; e.preventDefault();
    if (!live || vo.checked) { toast('Connect and turn off view-only to send files', 'bad'); return; }
    const f = e.dataTransfer.files && e.dataTransfer.files[0]; if (!f) return;
    if (f.size > 512 * 1048576) { toast('That file is larger than 512 MB', 'bad'); return; }
    const dropKey = 'helm.dropdir.' + osKey(dev); // a Windows folder means nothing on a Mac
    const dir = h('input', { type: 'text', value: sessionStorage.getItem(dropKey) || (osKey(dev) === 'darwin' ? '/Users/Shared' : isLinux(dev) ? '/tmp' : 'C:\\Users\\Public\\Desktop'), style: { width: '100%' } });
    const ok = await modal('Send file to ' + dev.name, h('div', { class: 'stack' }, h('p', null, f.name + ' (' + Math.ceil(f.size / 1024).toLocaleString() + ' KB)'), h('label', { class: 'field' }, h('span', null, 'Save in this folder on the PC'), dir)), [{ label: 'Cancel', value: false }, { label: 'Send file', value: true }]);
    if (!ok) return;
    try {
      await ensureStepUp();
      const folder = dir.value.trim().replace(/[\\/]+$/, ''); sessionStorage.setItem(dropKey, folder);
      const target = folder + (isLinux(dev) ? '/' : '\\') + f.name;
      let res = await fetch(`/api/devices/${id}/upload?path=${encodeURIComponent(target)}`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf }, body: f });
      if (res.status === 409 && await confirmDialog(target + ' already exists. Overwrite?', 'Overwrite', true)) res = await fetch(`/api/devices/${id}/upload?path=${encodeURIComponent(target)}&overwrite=1`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf }, body: f });
      if (!res.ok) { let m = res.statusText; try { m = (await res.json()).error || m; } catch (x) { /* none */ } throw new Error(m); }
      toast('Sent ' + f.name + ' to ' + folder, 'ok');
    } catch (err) { toast(err.message || 'Upload failed', 'bad'); }
  });
  canvas.addEventListener('wheel', e => { e.preventDefault(); send({ t: 'wh', dx: e.deltaX, dy: e.deltaY }); }, { passive: false });
  const key = t => e => { e.preventDefault(); send({ t, code: e.code, key: e.key, c: e.ctrlKey, a: e.altKey, m: e.metaKey }); };
  canvas.addEventListener('keydown', key('kd')); canvas.addEventListener('keyup', key('ku'));

  // Where the remote screen opens on this computer. Helm Viewer is an app for Windows and Macs; elsewhere there is only the browser.
  const onWindows = /Windows NT/.test(navigator.userAgent), hasViewer = onWindows || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints < 2);
  const where = h('select', { 'aria-label': 'Open the remote screen in' }, [['viewer', 'Helm Viewer'], ['browser', 'This browser']].map(([v, l]) => h('option', { value: v }, l)));
  where.addEventListener('change', () => { store.set('screenApp', where.value); mode(where.value, true); });
  const voRow = h('label', null, vo, ' View only');
  const viewerPart = h('div', { class: 'viewerpart' }, vtitle, vtext, vbtns), webPart = h('div', { class: 'stack' });
  function mode(m, go) {
    where.value = m;
    viewerPart.classList.toggle('hidden', m !== 'viewer'); webPart.classList.toggle('hidden', m === 'viewer');
    if (m !== 'viewer') { follow = 0; return; }
    stop(); show('Helm Viewer', 'The remote screen opens in its own window, with full screen, the Windows key and Alt+Tab.', [again('Open Helm Viewer')]);
    if (go) launch().catch(e => { if (e.message !== 'cancelled') show('Could not open Helm Viewer', e.message || 'Unknown error', [again('Try again'), useBrowser()]); });
  }
  body.append(h('div', { class: 'panel stack' }, h('div', { class: 'row' }, hasViewer ? h('label', { class: 'row tight' }, 'Opens in', where) : null, voRow), viewerPart, webPart));
  webPart.append(
    h('div', { class: 'row' }, connect, actionButton('Disconnect', async () => { const was = !!ws || broken; stop(); if (was) { status.className = 'notice'; status.textContent = 'Disconnected'; } }, 'small'), h('label', { title: 'When this computer and the PC can reach each other, the picture goes straight between them. Otherwise it takes the shorter route, if that is switched on in Settings, or goes over your Helm server\'s web address.' }, dr, ' Direct when possible'), q, fps, scale, mon,
      h('button', { class: 'small', onclick: () => send({ t: 'cad' }) }, 'Ctrl+Alt+Del'),
      h('button', { class: 'small', onclick: () => send({ t: 'refresh' }) }, 'Refresh'),
      h('button', { class: 'small', onclick: sendClip }, 'Send my clipboard'),
      h('button', { class: 'small', onclick: () => send({ t: 'clipget' }) }, 'Get PC clipboard'), dropHint,
      h('button', { class: 'small', onclick: () => { if (box.requestFullscreen) box.requestFullscreen(); } }, 'Full screen'), stats),
    status, box,
    onWindows ? h('p', { class: 'muted' }, 'Helm Viewer gives the smoothest control: an app with full screen, the Windows key and Alt+Tab sent to the PC, and a faster picture. ', viewerLink) : null,
    h('p', { class: 'muted' }, 'Streams the PC\'s console session (including the sign-in screen). The frame rate and quality you pick are the most it will use; Helm measures how long each frame takes to reach you and lowers them by itself when the connection is slow, then raises them again when it recovers. Text and menus are sent exactly (lossless), pictures as JPEG, and anything that was sent softly sharpens a moment after it stops moving. Clipboard transfer is text only. For a full-speed session use an RDP tunnel from the Tools tab.'));
  const fresh = (performance.getEntriesByType('navigation')[0] || {}).type !== 'reload';
  mode(hasViewer ? store.get('screenApp', onWindows ? 'viewer' : 'browser') : 'browser', fresh); // a reload does not open a second window
}

// ---------- security ----------
async function tabSecurity(body, dev, id) {
  const my = routeToken;
  const host = h('div', null, h('span', { class: 'spinner' }));
  body.append(host);
  const f = { sev: 'all', kind: 'all' };
  let v = null, last = '', plan = null;
  const open = new Set(), runBox = h('div', null);
  const fixing = () => plan && plan.run && plan.run.status !== 'done';
  const apply = async steps => { plan.run = await startFixes(id, steps); last = ''; draw(); drawRun(); runBox.scrollIntoView({ block: 'nearest', behavior: 'smooth' }); };
  const applyAll = actionButton('Apply recommended fixes', async () => { plan = await fixesOf(id); const ids = await pickFixes(dev.name, plan); if (ids) await apply(ids); }, 'primary');
  const applyOne = s => actionButton(s.label, async () => { if (await confirmStep(s, dev.name)) await apply([s.id]); }, s.safe ? 'small primary' : 'small');
  let lastRun = '';
  const drawRun = () => {
    const r = plan && plan.run, sig = JSON.stringify([r, dev.online]); if (sig === lastRun) return; lastRun = sig;
    const show = r && (r.status !== 'done' || Date.now() - new Date(r.finished) < 864e5);
    clear(runBox).append(show ? h('div', { style: { marginBottom: '16px' } }, fixRunPanel(r, dev, async () => { if (await confirmDialog('Restart ' + dev.name + '? The person at the PC gets one minute to save their work.', 'Restart')) { await runCmd(id, 'power', { action: 'restart', delay: 60, message: 'Your administrator is restarting this PC to finish security fixes.' }, { wait: 30 }); toast('The PC restarts within a minute', 'ok'); } })) : '');
  };
  body.prepend(runBox, diskPanel(id));
  const startScan = actionButton('Scan now', async () => { await api('POST', `/api/devices/${id}/scan`, {}); toast('Scan started', 'ok'); load(); });
  const draw = () => {
    const sig = JSON.stringify([v, f, dev.online, fixing(), plan && plan.steps.length, plan && plan.allowed]); if (sig === last) return; last = sig;
    clear(host);
    if (!v || !v.hasData) {
      if (v && v.status === 'running') { host.append(h('div', { class: 'panel' }, emptyState('🛡️', 'Scanning…', 'Collecting software, settings, ports and updates. This page updates automatically.'))); return; }
      host.append(h('div', { class: 'panel' }, emptyState('🛡️', v && v.status === 'failed' ? 'The scan could not collect any data' : 'This PC has not been scanned yet', v && v.errors && v.errors.length ? '' : dev.online ? 'A scan checks installed software for known vulnerabilities, missing system updates, risky settings and open ports. It takes a minute or two.' : 'The PC is offline. It will be scanned automatically when it is back.', dev.online ? startScan : null)), v && v.errors && v.errors.length ? h('div', { style: { marginTop: '16px' } }, scanErrors(v)) : '');
      return;
    }
    const running = v.status === 'running';
    const c = v.counts, serious = c.critical + c.high, noUpd = new Set(v.findings.filter(x => x.unscored && !x.accepted).map(x => x.software)).size;
    const notes = [];
    if (running) notes.push(h('div', { class: 'notice', style: { marginBottom: '12px' } }, h('span', { class: 'spinner' }), ' Rescanning… these results are from the previous scan and will update when it finishes.'));
    if (v.errors && v.errors.length) notes.push(scanErrors(v));
    if (v.unavailable) notes.push(h('div', { class: 'notice warn', style: { marginBottom: '12px' } }, h('b', null, 'Vulnerability data unavailable. '), `${plural(v.unavailable, 'program')} could not be checked because Helm cannot download the NVD database right now (the server needs internet access to services.nvd.nist.gov). Patches, settings and ports are still checked.`));
    if (v.pending) notes.push(h('div', { class: 'notice', style: { marginBottom: '12px' } }, h('span', { class: 'spinner' }), ` Looking up vulnerability data for ${plural(v.pending, 'program')}. Results appear here automatically.`));
    host.append(notes,
      h('div', { class: 'panel' }, h('div', { class: 'scorehero' }, scoreRing(v.score),
        h('div', { style: { flex: 1, minWidth: '240px' } },
          h('h2', { style: { margin: 0 } }, serious ? plural(serious, 'serious problem') + ' found' : v.score >= 80 ? 'Looking healthy' : 'Some issues to review'),
          h('div', { class: 'muted', style: { margin: '4px 0 12px' } }, 'Last scan ' + fmtAgo(v.at) + ' · ' + plural(v.software.length, 'program') + ' checked (' + v.assessed + ' matched to vulnerability data)'),
          noUpd ? h('div', { class: 'muted', style: { margin: '-6px 0 12px' } }, plural(noUpd, 'program') + (noUpd === 1 ? ' has' : ' have') + ' known vulnerabilities but no update yet. ' + (noUpd === 1 ? 'It does' : 'They do') + ' not lower the score.') : null,
          h('div', { class: 'row' }, SEV_ORDER.map(k => h('div', { class: 'row tight' }, sevBadge(k), h('b', null, String(c[k])))), h('span', { style: { flex: 1 } }), dev.online && !running && !fixing() ? h('div', { class: 'row heroacts' }, startScan, plan && plan.allowed && plan.steps.length ? applyAll : null) : null)))),
      drawFindings());
  };
  const drawFindings = () => {
    const list = groupFindings(v.findings.filter(x => (f.sev === 'all' || x.severity === f.sev) && (f.kind === 'all' || x.kind === f.kind)));
    const can = dev.online && plan && plan.allowed && !fixing();
    const pill = (key, val, label) => h('button', { class: 'pill' + (f[key] === val ? ' on' : ''), onclick: () => { f[key] = val; last = ''; draw(); } }, label);
    const cfg = v.checks || [], ports = (v.ports || []).filter(p => p.address && !/^(127\.|::1)/.test(p.address));
    return h('div', { style: { marginTop: '16px' } },
      h('div', { class: 'toolbar' }, h('div', { class: 'pills' }, pill('sev', 'all', 'All'), SEV_ORDER.map(s => pill('sev', s, cap(s)))),
        h('div', { class: 'pills' }, [['all', 'Everything'], ['cve', 'Vulnerable software'], ['patch', 'Patches'], ['config', 'Configuration'], ['port', 'Open ports']].map(([k, l]) => pill('kind', k, l)))),
      h('div', { class: 'panel flush' }, list.length ? list.map(x => h('div', { class: 'finding' }, h('div', null, x.severity === 'info' ? null : sevBadge(x.severity)), findingText(x, open),
        h('div', { class: 'acts' }, can && x.step && !x.accepted ? applyOne(x.step) : null)))
        : emptyState('✅', 'Nothing to show', v.findings.length ? 'No findings match these filters.' : 'No problems were found on this PC.')),
      h('p', { class: 'muted small-text' }, 'Vulnerability matches are potential: Helm compares installed versions to published affected ranges and cannot see vendor backports.'),
      h('details', { class: 'panel flush fold', style: { marginTop: '16px' } }, h('summary', null, `Configuration audit (${cfg.filter(x => x.status === 'pass').length} of ${cfg.filter(x => x.status !== 'na').length} passed)`),
        table(['Check', 'Category', 'Result', 'Detail'].map(x => ({ label: x })), cfg.map(x => h('tr', null, h('td', null, x.title), h('td', { class: 'muted' }, x.category), h('td', null, h('span', { class: 'badge ' + x.status }, x.status === 'na' ? 'n/a' : x.status)), h('td', { class: 'muted wrap' }, x.detail || ''))), { empty: 'No configuration data' })),
      h('details', { class: 'panel flush fold', style: { marginTop: '16px' } }, h('summary', null, `Network-facing ports (${ports.length})`),
        table(['Port', 'Address', 'Process', 'Note'].map(x => ({ label: x })), ports.map(p => h('tr', null, h('td', { class: 'mono' }, p.port + '/' + (p.proto || 'tcp')), h('td', { class: 'mono' }, p.address), h('td', null, p.process || '–'), h('td', { class: 'muted' }, p.blocked ? h('span', { class: 'row tight' }, h('span', { class: 'badge ok' }, 'blocked by Helm'), dev.online ? actionButton('Unblock', async () => { if (!(await confirmDialog('Let other computers reach port ' + p.port + ' on ' + dev.name + ' again?', 'Unblock'))) return; await runCmd(id, 'port.block', { port: p.port, on: false }, { wait: 90 }); await api('POST', `/api/devices/${id}/scan`, {}); toast('Port ' + p.port + ' is open again', 'ok'); load(); }, 'small') : null) : riskNote(p.port)))), { empty: 'No ports are listening beyond this PC.' })));
  };
  const riskNote = port => ({ 21: 'FTP: unencrypted', 23: 'Telnet: unencrypted', 135: 'RPC', 139: 'NetBIOS', 445: 'SMB file sharing', 1433: 'SQL Server', 3306: 'MySQL', 3389: 'Remote Desktop', 5432: 'PostgreSQL', 5900: 'VNC', 5985: 'WinRM', 6379: 'Redis', 27017: 'MongoDB' })[port] || '';
  const load = async () => {
    try {
      [v, plan] = await Promise.all([api('GET', `/api/devices/${id}/scan`), fixesOf(id)]);
      if (my === routeToken) { draw(); drawRun(); }
    } catch (e) { clear(host).append('Could not load: ' + e.message); }
  };
  load(); every(3000, () => { if (!v || v.status === 'running' || v.pending || fixing()) load(); });
}

// ---------- software ----------
async function tabSoftware(body, dev, id) {
  const my = routeToken;
  const host = h('div', null, h('span', { class: 'spinner' })); body.append(host);
  let v, q = '', live = false;
  const draw = () => {
    const vuln = {};
    for (const x of v.findings) if (x.kind === 'cve') { const k = x.software + '|' + x.version; (vuln[k] = vuln[k] || []).push(x); }
    const f = v.software.filter(s => !q || (s.name + ' ' + s.publisher).toLowerCase().includes(q)).sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()));
    const search = h('input', { type: 'search', placeholder: 'Search installed software…', value: q, 'aria-label': 'Search software', style: { width: '100%' } });
    search.addEventListener('input', () => { q = search.value.toLowerCase(); const p = search.selectionStart; draw(); const n = $('input[aria-label="Search software"]'); if (n) { n.focus(); n.setSelectionRange(p, p); } });
    clear(host).append(...(live ? [h('div', { class: 'notice', style: { marginBottom: '12px' } }, 'Read from the PC just now. Run a security scan on the Security tab to check these programs for vulnerabilities.')] : []), h('div', { class: 'toolbar' }, h('div', { class: 'grow' }, search), h('span', { class: 'muted' }, plural(f.length, 'program')),
      dev.online ? actionButton('Install from catalog…', () => installFromCatalog(dev), 'primary') : null),
      h('div', { class: 'panel flush' }, table(['Software', 'Version', 'Publisher', 'Installed', 'Vulnerabilities'].map(x => ({ label: x })), f.map(s => {
        const vs = vuln[s.name + '|' + s.version] || [];
        const worst = vs.reduce((a, x) => sevRank2(x.severity) > sevRank2(a) ? x.severity : a, '');
        return h('tr', null, h('td', null, h('b', null, s.name)), h('td', { class: 'mono' }, s.version), h('td', { class: 'muted' }, s.publisher), h('td', { class: 'muted nowrap' }, s.installDate || ''),
          h('td', null, vs.length ? [sevBadge(worst), h('span', { class: 'muted' }, ' ' + plural(vs.length, 'CVE'))] : h('span', { class: 'muted' }, '–')));
      }), { empty: 'No software found' })));
  };
  const sevRank2 = s => ({ critical: 4, high: 3, medium: 2, low: 1 })[s] || 0;
  try {
    v = await api('GET', `/api/devices/${id}/scan`); if (my !== routeToken) return;
    if ((!v || !v.haveSoftware) && dev.online) {
      // never scanned: read the list from the PC right now so the tab is not empty
      try {
        const raw = await runCmd(id, 'software.list', {}, { wait: 60 }); if (my !== routeToken) return;
        const list = Array.isArray(raw) ? raw : raw && typeof raw === 'object' ? [raw] : [];
        v = { software: list.map(x => ({ name: String(x.name || ''), version: String(x.version || ''), publisher: String(x.publisher || ''), installDate: String(x.installDate || '') })).filter(x => x.name), findings: [] };
        live = true;
      } catch (e) { if (e.message === 'cancelled') return; v = null; }
    }
    if (!live && (!v || !v.haveSoftware)) {
      clear(host).append(h('div', { class: 'panel' }, emptyState('📦', 'No software inventory yet', 'Software is collected by a security scan.', dev.online ? actionButton('Scan now', async () => { await api('POST', `/api/devices/${id}/scan`, {}); location.hash = `#/d/${id}/security`; }, 'primary') : null)));
      return;
    }
    draw();
  } catch (e) { clear(host).append('Could not load: ' + e.message); }
}

async function installFromCatalog(dev) {
  const pk = await api('GET', '/api/packages');
  if (!pk.length) { toast('Your catalog is empty. Add software on the Software page first.', 'bad'); location.hash = '#/software'; return; }
  const sel = h('select', null, pk.map(p => h('option', { value: p.id }, p.name)));
  const ok = await modal('Install software on ' + dev.name, h('div', { class: 'stack' }, h('label', { class: 'field' }, h('span', null, 'Package'), sel)), [{ label: 'Cancel', value: false }, { label: 'Install', value: true, cls: 'primary' }]);
  if (!ok) return;
  try { const run = await api('POST', '/api/deploy', { packageId: sel.value, action: 'install', target: { devices: [dev.id] } }); await showRun(run.id, 'Installing'); } catch (e) { toast(e.message, 'bad'); }
}
