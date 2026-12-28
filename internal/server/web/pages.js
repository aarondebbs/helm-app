'use strict';
/* Helm console pages: dashboard, security, alerts, sessions, reports, settings. (Loaded after app.js.) */

// ---------- shared: vulnerability database status ----------
function cveNotice(cve) {
  if (!cve) return null;
  if (cve.lastError) return h('div', { class: 'notice warn' }, h('b', null, 'Vulnerability database: '), 'the last download failed (', cve.lastError, '). It will retry automatically. This server needs internet access to services.nvd.nist.gov.');
  if (cve.queue > 0) return h('div', { class: 'notice' }, h('span', { class: 'spinner' }), ' Downloading vulnerability data for ' + plural(cve.queue, 'product') + '. Without an NVD API key this is slow (about one request every 7 seconds), so results fill in over the next minutes. Add a free key in Settings to speed it up.');
  return null;
}

// ---------- Appearance and branding ----------
function appearancePanel() {
  const look = helmLook(), root = h('div', { class: 'stack', style: { gap: '22px' } });
  const same = (a, b) => ['mode', 'accent', 'density', 'shape', 'nav'].every(k => a[k] === b[k]);
  const draw = () => {
    const cur = helmLook(), seg = (items, val, on) => { const wrap = h('div', { class: 'seg', role: 'radiogroup' }); items.forEach(([v, l]) => { wrap.append(h('button', { type: 'button', role: 'radio', 'aria-checked': String(v === val), class: v === val ? 'on' : '', onclick: () => { on(v); draw(); } }, l)); }); return wrap; };
    const dark = document.documentElement.getAttribute('data-theme') === 'dark';
    const cards = Object.entries(HELM_LOOKS).map(([k, l]) => {
      const A = HELM_ACCENTS[l.accent], d = l.mode === 'dark', v = A[d ? 'd' : 'l'];
      const prev = h('div', { class: 'lookprev', style: { '--lp-bg': d ? '#0a0e13' : '#f0f4f4', '--lp-panel': d ? '#11171e' : '#ffffff', '--lp-line': d ? '#26313c' : '#c3cdca', '--lp-nav': l.nav === 'paper' ? (d ? '#11171e' : '#ffffff') : '#0b1b2b', '--lp-acc': v[0], '--lp-r': l.shape === 'sharp' ? '1px' : '5px', '--lp-gap': l.density === 'compact' ? '2px' : '4px' } },
        h('i', { class: 'lp-nav' }), h('span', { class: 'lp-body' }, h('b'), h('b'), h('b'), h('b')));
      return h('button', { type: 'button', class: 'lookcard' + (same(cur, l) ? ' on' : ''), 'aria-pressed': String(same(cur, l)), onclick: () => { applyWholeLook(l); draw(); } }, prev, h('b', null, l.name), h('span', { class: 'muted small-text' }, l.note));
    });
    const sw = h('div', { class: 'swatches', role: 'radiogroup', 'aria-label': 'Accent colour' }, Object.entries(HELM_ACCENTS).map(([k, a]) =>
      h('button', { type: 'button', role: 'radio', 'aria-checked': String(k === cur.accent), 'aria-label': a.name, title: a.name, class: 'swatch' + (k === cur.accent ? ' on' : ''), style: { '--sw': a[dark ? 'd' : 'l'][0] }, onclick: () => { setLook({ accent: k }); draw(); } })));
    clear(root).append(
      h('div', { class: 'lookgrid' }, cards),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Mode'), h('span', { class: 'muted small-text' }, 'System follows your device.')), seg([['system', 'System'], ['light', 'Light'], ['dark', 'Dark']], cur.mode, v => setTheme(v))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Accent colour')), sw),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Row spacing'), h('span', { class: 'muted small-text' }, 'Compact fits more PCs on a screen.')), seg([['comfortable', 'Comfortable'], ['compact', 'Compact']], cur.density, v => setLook({ density: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Corners')), seg([['sharp', 'Square'], ['round', 'Rounded'], ['soft', 'Soft']], cur.shape, v => setLook({ shape: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Menu'), h('span', { class: 'muted small-text' }, 'Dark ink, paper that matches the page, or paper tinted with your accent.')), seg([['ink', 'Ink'], ['paper', 'Paper'], ['tint', 'Tinted']], cur.nav, v => setLook({ nav: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Text size'), h('span', { class: 'muted small-text' }, 'Scales the whole console, from small type for a second screen to large for easier reading.')), seg([['small', 'Small'], ['default', 'Default'], ['large', 'Large'], ['larger', 'Larger']], cur.text, v => setLook({ text: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Animations'), h('span', { class: 'muted small-text' }, 'Strips fill in, lines draw, panels rise. Reduced and Off keep everything still.')), seg([['full', 'Full'], ['reduced', 'Reduced'], ['off', 'Off']], cur.motion, v => setLook({ motion: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Christmas look'), h('span', { class: 'muted small-text' }, 'Lights and snow from 1 December to 6 January. It goes away by itself.')), seg([['on', 'On'], ['off', 'Off']], cur.festive, v => setLook({ festive: v }))),
      h('div', { class: 'setrow' }, h('div', null, h('b', null, 'Colour-blind safe status colours'), h('span', { class: 'muted small-text' }, 'Blue and orange instead of green and red on the status strips.')), seg([['default', 'Standard'], ['safe', 'Safe']], cur.status, v => setLook({ status: v }))));
  };
  draw();
  return panel('Theme', 'Saved to your account, so it follows you to other devices', null, root);
}

function brandPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  (async () => {
    let info; try { info = await api('GET', '/api/info'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    let accKey = (info.brand && info.brand.accentKey) || '';
    const accBody = () => ({ accent: accKey && HELM_ACCENTS[accKey] ? HELM_ACCENTS[accKey].l[0] : '', accentKey: accKey });
    const sw = h('div', { class: 'swatches', role: 'radiogroup', 'aria-label': 'Brand colour' });
    const drawSw = () => clear(sw).append(...Object.entries(HELM_ACCENTS).map(([k, a]) => h('button', { type: 'button', role: 'radio', 'aria-checked': String(k === accKey), 'aria-label': a.name, title: a.name, class: 'swatch' + (k === accKey ? ' on' : ''), style: { '--sw': a.l[0] }, onclick: () => { accKey = accKey === k ? '' : k; drawSw(); } })));
    drawSw();
    clear(box).append(
      h('div', { class: 'field' }, h('span', null, 'Brand colour'), sw, h('span', { class: 'hint' }, 'The default accent of this console and the colour of the Helm agent on every PC. Each person can still pick their own accent for themselves under Theme.')),
      h('div', { class: 'row' },
        actionButton('Save colour', async () => {
          const r = await api('PUT', '/api/brand', accBody()); S.brand = r; window.HELM_BRAND_ACCENT = r.accentKey || ''; helmApplyLook(); toast('Brand colour saved', 'ok');
        }, 'primary')));
  })();
  return panel('Brand colour', 'The colour of the console and of the agents', null, box);
}

// ---------- Google sign-in ----------
function googlePanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async () => {
    let g; try { g = await api('GET', '/api/settings/google'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const id = h('input', { type: 'text', value: g.clientId, autocomplete: 'off', spellcheck: 'false', placeholder: '123456789-abc.apps.googleusercontent.com' });
    const secret = h('input', { type: 'password', autocomplete: 'off', placeholder: g.secretSet ? '•••••••• (saved)' : 'Client secret' });
    const email = h('input', { type: 'email', value: g.email || S.email || '', autocomplete: 'off', placeholder: 'you@gmail.com' });
    // Google offers the OAuth client as a .json download: drop it here instead of copying two values by hand.
    const fromJSON = text => {
      let j; try { j = JSON.parse(text); } catch (e) { return false; }
      const c = j.web || j.installed || j; if (!c || !c.client_id) return false;
      id.value = c.client_id; if (c.client_secret) secret.value = c.client_secret; toast('Read the client ID and secret from the file', 'ok'); return true;
    };
    const file = h('input', { type: 'file', accept: 'application/json,.json', class: 'hidden', onchange: async () => { const f = file.files[0]; if (f && !fromJSON(await f.text())) toast('That file is not a Google OAuth client file', 'bad'); } });
    const drop = h('div', { class: 'dropzone', tabindex: 0, role: 'button', onclick: () => file.click(), onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') file.click(); },
      ondragover: e => { e.preventDefault(); drop.classList.add('over'); }, ondragleave: () => drop.classList.remove('over'),
      ondrop: async e => { e.preventDefault(); drop.classList.remove('over'); const f = e.dataTransfer.files[0]; if (f && !fromJSON(await f.text())) toast('That file is not a Google OAuth client file', 'bad'); } },
      h('b', null, 'Drop the downloaded client file here'), h('span', { class: 'muted small-text' }, 'client_secret_….json from Google: fills the ID and secret for you'));
    id.addEventListener('paste', e => { const t = (e.clipboardData || window.clipboardData).getData('text'); if (t.trim().startsWith('{') && fromJSON(t)) e.preventDefault(); });
    const origin = location.origin;
    const step = (n, title, ...kids) => h('div', { class: 'gstep' }, h('span', { class: 'gnum' }, String(n)), h('div', { class: 'stack', style: { gap: '8px', flex: 1 } }, h('b', null, title), ...kids));
    const copyRow = (label, val) => h('label', { class: 'field' }, h('span', null, label), h('div', { class: 'row', style: { flexWrap: 'nowrap' } }, h('input', { type: 'text', readOnly: true, value: val, style: { flex: 1 } }), copyButton(() => val)));
    clear(box).append(
      h('div', { class: g.enabled ? 'notice ok' : 'notice' }, g.enabled ? 'Google sign-in is on. The sign-in page shows a Google button.' : 'Google sign-in is off. Four short steps turn it on; the first two are done in Google’s page.'),
      step(1, 'Create the sign-in client in Google', h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Choose “Web application” and a name such as Helm. Under “Authorized redirect URIs” add the address below.'),
        copyRow('Authorized redirect URI', g.redirectUri), copyRow('Authorized JavaScript origin (if asked)', origin),
        h('div', null, h('a', { class: 'btn', href: 'https://console.cloud.google.com/apis/credentials/oauthclient', target: '_blank', rel: 'noopener' }, 'Open Google Cloud: create OAuth client'))),
      step(2, 'Download the client file', h('p', { class: 'muted small-text', style: { margin: 0 } }, 'After creating it, press “Download JSON”. First time only: on the consent screen choose External and add your address as a test user.'), drop, file),
      step(3, 'Check the details', h('label', { class: 'field' }, h('span', null, 'Client ID'), id), h('label', { class: 'field' }, h('span', null, 'Client secret'), secret),
        h('label', { class: 'field' }, h('span', null, 'Google address that may sign in'), email, h('span', { class: 'hint' }, 'Only this account is let in. Your password and authenticator code keep working as a fallback.'))),
      step(4, 'Save and try it', h('div', { class: 'row' }, actionButton('Save', async () => { await api('PUT', '/api/settings/google', { clientId: id.value, clientSecret: secret.value, email: email.value }); toast('Google sign-in saved', 'ok'); draw(); }, 'primary'),
        g.enabled ? h('a', { class: 'btn', href: '/api/auth/google/start' }, 'Test sign-in') : null,
        g.clientId ? actionButton('Turn off and remove', async () => { if (await confirmDialog('Remove the Google sign-in settings?', 'Remove', true)) { await api('PUT', '/api/settings/google', { clear: true }); draw(); } }, 'danger') : null)),
      h('p', { class: 'muted small-text' }, 'Signing in with Google replaces the password and code at the sign-in page. Sensitive changes (settings, backups, commands that need confirmation) still ask for your authenticator code.'));
  };
  draw();
  return panel('Google sign-in', 'Let your Google account open the console', null, box);
}

// ---------- patch window ----------
function patchWindowPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
  const draw = async () => {
    let w; try { w = await api('GET', '/api/patch-window'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const st = { enabled: w.enabled, days: new Set(w.days), startHour: w.startHour, hours: w.hours || 4, allowReboot: w.allowReboot, securityOnly: w.securityOnly, programs: w.programs };
    const dayRow = h('div', { class: 'pills' }, DAYS.map((d, i) => {
      const b = h('button', { type: 'button', class: 'pill' + (st.days.has(i) ? ' on' : ''), 'aria-pressed': String(st.days.has(i)) }, d);
      b.addEventListener('click', () => { st.days.has(i) ? st.days.delete(i) : st.days.add(i); b.classList.toggle('on', st.days.has(i)); b.setAttribute('aria-pressed', String(st.days.has(i))); });
      return b;
    }));
    const start = h('select', null, Array.from({ length: 24 }, (_, i) => h('option', { value: i, selected: i === st.startHour }, String(i).padStart(2, '0') + ':00')));
    const len = h('select', null, [1, 2, 3, 4, 5, 6, 8, 10, 12].map(n => h('option', { value: n, selected: n === st.hours }, n + (n === 1 ? ' hour' : ' hours'))));
    clear(box).append(
      h('div', { class: w.enabled ? 'notice ok' : 'notice' }, w.enabled ? 'Online PCs install pending updates inside the window, one PC at a time, at most once a day each.' : 'Off. PCs only update when you install updates yourself.'),
      h('label', { class: 'row', style: { justifyContent: 'space-between' } }, h('span', null, 'Install updates automatically in the window'), toggle(st.enabled, v => { st.enabled = v; })),
      h('div', { class: 'field' }, h('span', null, 'Days'), dayRow),
      h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Starts at'), start), h('label', { class: 'field' }, h('span', null, 'Window length'), len)),
      h('label', { class: 'row', style: { justifyContent: 'space-between' } }, h('span', null, 'Only security updates'), toggle(st.securityOnly, v => { st.securityOnly = v; })),
      h('label', { class: 'row', style: { justifyContent: 'space-between' } }, h('span', null, 'Also update programs that have known vulnerabilities'), toggle(st.programs, v => { st.programs = v; })),
      h('label', { class: 'row', style: { justifyContent: 'space-between' } }, h('span', null, 'Allow restarts when an update needs one'), toggle(st.allowReboot, v => { st.allowReboot = v; })),
      h('p', { class: 'muted small-text' }, 'Times are the server\u2019s local time. A PC that is off during the window is patched the next time it is online inside one. Results appear in the activity log.'),
      h('div', { class: 'row' }, actionButton('Save window', async () => {
        await api('PUT', '/api/patch-window', { enabled: st.enabled, days: [...st.days].sort(), startHour: +start.value, hours: +len.value, allowReboot: st.allowReboot, securityOnly: st.securityOnly, programs: st.programs });
        toast('Patch window saved', 'ok'); draw();
      }, 'primary')));
  };
  draw();
  return panel('Patch window', 'Install updates automatically at a quiet time', null, box);
}

// ---------- backups and health ----------
function backupPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const uptime = sec => sec >= 86400 ? Math.floor(sec / 86400) + ' d ' + Math.floor(sec % 86400 / 3600) + ' h' : sec >= 3600 ? Math.floor(sec / 3600) + ' h ' + Math.floor(sec % 3600 / 60) + ' min' : Math.floor(sec / 60) + ' min';
  const draw = async () => {
    let hl, bl;
    try { [hl, bl] = await Promise.all([api('GET', '/api/health'), api('GET', '/api/backups')]); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const kv = rows => h('dl', { class: 'kv' }, rows.map(([k, v]) => [h('dt', null, k), h('dd', null, v)]));
    const file = h('input', { type: 'file', accept: '.zip,.helmbackup', class: 'hidden' });
    file.addEventListener('change', async () => {
      const f = file.files[0]; if (!f) return;
      try {
        if (await uploadBackup(f)) { toast('Backup added. Restore it from the list.', 'ok'); draw(); }
      } catch (e) { if (e.message !== 'cancelled') toast(e.message, 'bad'); }
      file.value = '';
    });
    clear(box).append(
      (hl.warnings || []).map(w => h('div', { class: 'notice warn' }, w)),
      kv([['Version', hl.version], ['Running for', uptime(hl.uptimeSec)], ['PCs online', hl.devices.online + ' of ' + hl.devices.approved],
        ['Disk free', hl.disk.total ? fmtBytes(hl.disk.free) + ' of ' + fmtBytes(hl.disk.total) : 'unknown'],
        ['Data size', fmtBytes(hl.data.state + hl.data.db + hl.data.audit)], ['Last backup', hl.backups.last ? fmtAgo(hl.backups.last.created) : 'never']]),
      h('div', { class: 'row' }, actionButton('Back up now', async () => { await api('POST', '/api/backups', {}); toast('Backup created', 'ok'); draw(); }, 'primary'),
        h('button', { onclick: () => file.click() }, 'Upload a backup…'), file),
      bl.backups.length ? h('div', { class: 'tablewrap' }, table(['Backup', 'Created', 'Size', ''].map(x => ({ label: x })), bl.backups.map(b => h('tr', null,
        h('td', { title: b.name }, ({ prerestore: 'Before a restore', 'pre-update': 'Before a server update', upload: 'Uploaded' })[b.name.replace(/^helm-|-\d{8}-\d{6}\.zip$/g, '')] || 'Backup', h('div', { class: 'mono muted small-text' }, b.name.replace(/^helm-|\.zip$/g, ''))), h('td', { class: 'nowrap' }, fmtAgo(b.created)), h('td', { class: 'num' }, fmtBytes(b.size)),
        h('td', { class: 'nowrap right' }, h('div', { class: 'row tight', style: { justifyContent: 'flex-end' } },
          actionButton('Download', async () => { await ensureStepUp(); downloadFile('/api/backups/' + encodeURIComponent(b.name)); }, 'small'),
          actionButton('Restore', async () => {
            if (!(await confirmDialog('Restore this backup? Settings, devices and history are replaced by the backup\'s content, and you will be signed out. A safety copy of the current state is made first.', 'Restore', true))) return;
            await api('POST', '/api/backups/restore', { name: b.name }); toast('Restored. Sign in again.', 'ok'); setTimeout(() => location.reload(), 800);
          }, 'small danger'),
          actionButton('Delete', async () => { if (await confirmDialog('Delete this backup?', 'Delete', true)) { await api('DELETE', '/api/backups/' + encodeURIComponent(b.name)); draw(); } }, 'small ghost')))))))
        : h('p', { class: 'muted' }, 'No backups yet.'),
      h('p', { class: 'muted small-text' }, 'A backup is made automatically every day and the newest ' + bl.keep + ' are kept, plus the last five made before a restore or a server update. Backups contain your password hash and device credentials: store downloads safely.'));
  };
  draw();
  return panel('Backups and health', 'Automatic daily backups, one-click restore', null, box);
}

// ---------- security ----------
route(/^\/security(?:\/([a-z]+))?$/, viewSecurity);
async function viewSecurity(tab) {
  tab = tab || 'findings';
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('security', [pageHead('Security', 'Vulnerabilities, missing patches, risky settings and exposed ports', [
    h('a', { class: 'btn', href: '/api/reports/vulnerabilities', download: '' }, 'Export CSV'),
    actionButton('Scan all PCs', async () => { const r = await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scanning ' + plural(r.results.length, 'PC'), 'ok'); }),
    actionButton('Apply recommended fixes', () => applyFleetFixes(data ? data.devices : []), 'primary')]),
  h('div', { class: 'tabs' }, [['findings', 'Findings'], ['pcs', 'By PC'], ['disks', 'Disk encryption']].map(([k, l]) => h('a', { href: '#/security/' + k, class: tab === k ? 'active' : '' }, l))), host]);
  const my = routeToken;
  if (tab === 'disks') { diskFleet(host); return; }
  const f = Object.assign({ sev: 'all', kind: 'all', q: '' }, store.get('secfilter', {}));
  let data = null, last = '';
  const open = new Set();
  const draw = () => {
    if (!data) return;
    const sig = JSON.stringify([data, f, tab, [...fleetRuns]]);
    if (sig === last) return; last = sig;
    clear(host);
    const sev = { critical: 0, high: 0, medium: 0, low: 0 }; let expl = 0;
    data.findings.forEach(x => { if (sev[x.severity] != null) sev[x.severity] += x.devices.length; if (x.exploited) expl++; });
    const scores = data.devices.filter(x => x.security && x.security.hasData).map(x => x.security.score);
    const avg = scores.length ? Math.round(scores.reduce((a, b) => a + b, 0) / scores.length) : null;
    host.append(fleetRunsPanel(() => { last = ''; draw(); }), cveNotice(data.cve) ? h('div', { style: { marginBottom: '16px' } }, cveNotice(data.cve)) : null,
      h('div', { class: 'kpis' },
        h('div', { class: 'kpi ' + (avg == null ? '' : avg >= 80 ? 'ok' : avg >= 50 ? 'warn' : 'bad') }, h('div', { class: 'lbl' }, 'Average score'), h('div', { class: 'val' }, avg == null ? '–' : avg), h('div', { class: 'note' }, `${data.scanned} of ${data.total} PCs scanned`)),
        h('div', { class: 'kpi ' + (sev.critical ? 'bad' : '') }, h('div', { class: 'lbl' }, 'Critical'), h('div', { class: 'val' }, String(sev.critical)), h('div', { class: 'note' }, 'across the fleet')),
        h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'High'), h('div', { class: 'val' }, String(sev.high)), h('div', { class: 'note' }, sev.medium + ' medium · ' + sev.low + ' low')),
        h('div', { class: 'kpi ' + (expl ? 'bad' : '') }, h('div', { class: 'lbl' }, 'Actively exploited'), h('div', { class: 'val' }, String(expl)), h('div', { class: 'note' }, 'CISA known-exploited CVEs')),
        h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Programs assessed'), h('div', { class: 'val' }, String(data.assessed)), h('div', { class: 'note' }, `${data.unassessed} not identified${data.pending ? ' · ' + data.pending + ' pending' : ''}${data.unavailable ? ' · ' + data.unavailable + ' unavailable' : ''}`))));
    if (tab === 'pcs') return drawPCs();
    drawFindings();
  };
  const drawPCs = () => {
    const rows = [...data.devices].sort((a, b) => ((a.security ? a.security.score : 101) - (b.security ? b.security.score : 101)));
    host.append(h('div', { class: 'panel flush' }, table(['PC', 'Score', 'Findings', 'Last scan', ''].map(x => ({ label: x })), rows.map(d => {
      const s = d.security;
      return h('tr', { class: 'clickable', onclick: () => { location.hash = '#/d/' + d.id + '/security'; } },
        h('td', null, h('div', { class: 'row tight' }, h('span', { class: 'statusdot' + (d.online ? ' on' : '') }), h('b', null, d.name)), d.group ? h('span', { class: 'tag group' }, d.group) : null),
        h('td', null, scoreBadge(s)),
        h('td', { style: { minWidth: '180px' } }, s ? h('div', { class: 'stack', style: { gap: '4px' } }, sevBar(s.counts), h('span', { class: 'muted small-text' }, SEV_ORDER.map(k => s.counts[k] + ' ' + k).join(' · '))) : h('span', { class: 'muted' }, 'Not scanned')),
        h('td', { class: 'muted nowrap' }, s ? (s.status === 'running' ? 'Scanning…' : fmtAgo(s.at)) : 'never'),
        h('td', { onclick: e => e.stopPropagation() }, d.online ? actionButton('Scan', async () => { await api('POST', `/api/devices/${d.id}/scan`, {}); toast('Scan started on ' + d.name, 'ok'); }, 'small') : h('span', { class: 'muted small-text' }, 'offline')));
    }), { empty: 'No approved PCs yet' })));
  };
  const drawFindings = () => {
    const q = f.q.trim().toLowerCase();
    const list = groupFindings(data.findings.filter(x => (f.sev === 'all' || x.severity === f.sev) && (f.kind === 'all' || x.kind === f.kind) &&
      (!q || (x.title + ' ' + x.detail + ' ' + (x.cve || '') + ' ' + (x.software || '') + ' ' + x.devices.map(d => d.name).join(' ')).toLowerCase().includes(q))));
    const search = h('input', { type: 'search', placeholder: 'Search CVE, software, PC…', value: f.q, 'aria-label': 'Search findings' });
    search.addEventListener('input', () => { f.q = search.value; store.set('secfilter', f); last = ''; const pos = search.selectionStart; draw(); const n = $('input[aria-label="Search findings"]'); if (n) { n.focus(); n.setSelectionRange(pos, pos); } });
    const pill = (key, val, label) => h('button', { class: 'pill' + (f[key] === val ? ' on' : ''), onclick: () => { f[key] = val; store.set('secfilter', f); last = ''; draw(); } }, label);
    host.append(h('div', { class: 'toolbar' }, h('div', { class: 'grow' }, search),
      h('div', { class: 'pills' }, pill('sev', 'all', 'All severities'), SEV_ORDER.map(s => pill('sev', s, cap(s)))),
      h('div', { class: 'pills' }, [['all', 'All types'], ['cve', 'Vulnerable software'], ['patch', 'Patches'], ['config', 'Configuration'], ['port', 'Open ports']].map(([k, l]) => pill('kind', k, l)))));
    if (!data.scanned) { host.append(h('div', { class: 'panel' }, emptyState('🛡️', 'No scans yet', 'Scans run automatically on online PCs. You can also start one now.', actionButton('Scan all PCs', async () => { await api('POST', '/api/run/scan', { target: { all: true } }); toast('Scans started', 'ok'); }, 'primary')))); return; }
    if (!list.length) { host.append(h('div', { class: 'panel' }, emptyState('✅', 'Nothing to show', data.findings.length ? 'No findings match these filters.' : 'No findings across your scanned PCs.'))); return; }
    host.append(h('div', { class: 'panel flush' }, list.slice(0, 200).map(x => h('div', { class: 'finding' },
      h('div', null, sevBadge(x.severity)), findingText(x, open, acceptButton),
      h('div', { class: 'acts' }, x.accepted ? null : fixButton(x), h('button', { class: 'small', onclick: () => affectedDialog(x) }, plural(x.devices.length, 'PC')), x.group ? null : acceptButton(x))))),
      h('p', { class: 'muted small-text', style: { marginTop: '10px' } }, 'Vulnerability matches compare the installed version with the published range. Fixes that a Linux system adds without changing the version are not detected.'),
      list.length > 200 ? h('p', { class: 'muted', style: { marginTop: '10px' } }, 'Showing the first 200 of ' + list.length + '. Export the CSV for everything.') : null);
  };
  const load = async () => { try { data = await api('GET', '/api/security'); if (my === routeToken) draw(); } catch (e) { clear(host).append('Could not load: ' + e.message); } };
  const onRefresh = () => { last = ''; load(); };
  window.addEventListener('helm-sec-refresh', onRefresh); cleanups.push(() => window.removeEventListener('helm-sec-refresh', onRefresh));
  load(); every(12000, load); every(3000, async () => { if (!fleetRuns.size) return; const ended = await pollFleetRuns(); if (my !== routeToken) return; if (ended) load(); else draw(); });
}

function acceptButton(x) {
  if (x.severity === 'info') return null;
  const b = h('button', { class: 'small' }, x.accepted ? 'Stop accepting' : 'Accept risk');
  b.addEventListener('click', action(b, async () => {
    if (x.accepted) { await api('POST', '/api/security/unaccept', { key: x.key }); toast('Counted again', 'ok'); }
    else {
      const note = prompt('Accept this risk? It stays listed but stops lowering the score and raising alerts.\n\nWhy is it acceptable? (optional)');
      if (note === null) return;
      await api('POST', '/api/security/accept', { key: x.key, note });
      toast('Risk accepted', 'ok');
    }
    window.dispatchEvent(new CustomEvent('helm-sec-refresh'));
  }));
  return b;
}

function affectedDialog(x) {
  return modal('Affected PCs', h('div', { class: 'stack' }, h('div', null, sevBadge(x.severity), ' ', h('b', null, x.title)),
    h('div', { class: 'stack', style: { gap: '6px' } }, x.devices.map(d => h('a', { href: '#/d/' + d.id + '/security', onclick: () => { document.querySelector('#modal-root .backdrop')?.remove(); } }, d.name)))));
}


// ---------- custom alert rules ----------
const RULE_TEMPLATES = [
  { label: 'CPU stuck high', r: { name: 'CPU stuck high', kind: 'metric', metric: 'cpu', op: '>', value: 90, forMin: 10, severity: 'warning' } },
  { label: 'Low memory', r: { name: 'Low memory', kind: 'metric', metric: 'mem', op: '>', value: 90, forMin: 10, severity: 'warning' } },
  { label: 'Disk almost full', r: { name: 'Disk almost full', kind: 'metric', metric: 'disk_free', op: '<', value: 10, forMin: 0, severity: 'critical' } },
  { label: 'Not restarted in a month', r: { name: 'Not restarted in 30 days', kind: 'metric', metric: 'uptime_days', op: '>', value: 30, forMin: 0, severity: 'info' } },
  { label: 'Server offline 5 minutes', r: { name: 'Server offline', kind: 'offline', minutes: 5, severity: 'critical' } },
  { label: 'Print spooler stopped', r: { name: 'Print spooler stopped', kind: 'service', service: 'Spooler', severity: 'warning' } },
  { label: 'Antivirus not installed', r: { name: 'Antivirus missing', kind: 'software', software: 'antivirus', present: false, severity: 'warning' } },
];

async function ruleDialog(rule) {
  const isNew = !rule.id;
  const r = Object.assign({ name: '', enabled: true, kind: 'metric', metric: 'cpu', op: '>', value: 90, forMin: 10, minutes: 30, software: '', present: false, service: '', target: { all: true }, severity: 'warning', telegram: true, webhook: '' }, rule);
  const devs = await getDevices().catch(() => []), scripts = await api('GET', '/api/scripts').catch(() => []);
  const groups = [...new Set(devs.map(d => d.group).filter(Boolean))], tags = [...new Set(devs.flatMap(d => d.tags || []))];
  const sel = (opts, val) => h('select', null, opts.map(([v, l]) => h('option', { value: v, selected: String(v) === String(val) }, l)));
  const name = h('input', { type: 'text', maxLength: 80, value: r.name, placeholder: 'e.g. Reception CPU stuck high' });
  const kind = sel([['metric', 'A measurement goes over or under a limit'], ['offline', 'A PC has not been seen for a while'], ['software', 'A program is installed or missing'], ['service', 'A service is not running']], r.kind);
  const metric = sel([['cpu', 'CPU use (%)'], ['mem', 'Memory use (%)'], ['disk_free', 'Free disk space (%)'], ['uptime_days', 'Days since last restart']], r.metric);
  const op = sel([['>', 'goes above'], ['<', 'drops below']], r.op);
  const value = h('input', { type: 'number', min: 0, step: 'any', value: r.value, style: { width: '6em' } });
  const forMin = h('input', { type: 'number', min: 0, max: 1440, value: r.forMin, style: { width: '6em' } });
  const minutes = h('input', { type: 'number', min: 1, value: r.minutes, style: { width: '6em' } });
  const soft = h('input', { type: 'text', maxLength: 80, value: r.software, placeholder: 'part of the name, e.g. Chrome' });
  const present = sel([['true', 'is installed'], ['false', 'is not installed']], String(!!r.present));
  const service = h('input', { type: 'text', maxLength: 120, value: r.service, placeholder: 'service name, e.g. Spooler' });
  const tkind = r.target.group ? 'group' : r.target.tag ? 'tag' : 'all';
  const scope = sel([['all', 'All PCs'], ['group', 'One group'], ['tag', 'PCs with a tag']], tkind);
  const scopeVal = h('input', { type: 'text', list: 'rulescopelist', value: r.target.group || r.target.tag || '', placeholder: 'name' });
  const scopeList = h('datalist', { id: 'rulescopelist' });
  const sev = sel([['info', 'Information'], ['warning', 'Warning'], ['critical', 'Critical']], r.severity);
  const tg = h('input', { type: 'checkbox', checked: !!r.telegram });
  const hook = h('input', { type: 'url', maxLength: 500, value: r.webhook || '', placeholder: 'https://hooks.slack.com/… (optional)' });
  const rep = r.repair || {}, repScript = sel([['', 'Only tell me']].concat(scripts.map(x => [x.id, 'First run: ' + x.name])), rep.scriptId || '');
  const repWait = h('input', { type: 'number', min: 1, max: 120, value: rep.waitMin || 5, style: { width: '6em' } });
  const repRow = h('div', { class: 'row' }, h('span', { class: 'muted' }, 'and tell me when it is not solved within'), repWait, h('span', { class: 'muted' }, 'minutes'));
  const repBox = h('div', { class: 'field' }, h('span', null, 'When it happens'), repScript, repRow, h('span', { class: 'hint' }, scripts.length ? 'The script comes from Automation. If it solves the problem you get no message, only a note in the list of alerts. After three repairs in a day on one PC, Helm tells you anyway.' : 'Save a script under Automation, and it can try to solve the problem before you are told.'));
  const secs = { metric: h('div', { class: 'row' }, metric, op, value, h('span', { class: 'muted' }, 'for'), forMin, h('span', { class: 'muted' }, 'min (0 = at once)')),
    offline: h('div', { class: 'row' }, h('span', { class: 'muted' }, 'Not seen for'), minutes, h('span', { class: 'muted' }, 'minutes')),
    software: h('div', { class: 'row' }, h('span', { class: 'muted' }, 'Alert when'), soft, present, h('span', { class: 'muted' }, '(from the last software scan)')),
    service: h('div', { class: 'row' }, h('span', { class: 'muted' }, 'Service'), service, h('span', { class: 'muted' }, 'is stopped or failed (checked every few minutes)')) };
  const sync = () => {
    for (const k in secs) secs[k].classList.toggle('hidden', k !== kind.value);
    scopeVal.classList.toggle('hidden', scope.value === 'all');
    repBox.classList.toggle('hidden', kind.value === 'offline'); repRow.classList.toggle('hidden', !repScript.value);
    scopeList.replaceChildren(...(scope.value === 'group' ? groups : tags).map(x => h('option', { value: x })));
  };
  kind.addEventListener('change', sync); scope.addEventListener('change', sync); repScript.addEventListener('change', sync);
  const fill = t => {
    const x = Object.assign({}, r, t.r); name.value = x.name; kind.value = x.kind; metric.value = x.metric || 'cpu'; op.value = x.op || '>'; value.value = x.value ?? 90; forMin.value = x.forMin ?? 0;
    minutes.value = x.minutes || 30; soft.value = x.software || ''; present.value = String(!!x.present); service.value = x.service || ''; sev.value = x.severity; sync();
  };
  const body = h('div', { class: 'stack' },
    isNew ? h('div', null, h('div', { class: 'muted small-text', style: { marginBottom: '6px' } }, 'Start from an example'), h('div', { class: 'row tight' }, RULE_TEMPLATES.map(t => h('button', { type: 'button', class: 'small', onclick: () => fill(t) }, t.label)))) : null,
    h('label', { class: 'field' }, h('span', null, 'Name'), name),
    h('label', { class: 'field' }, h('span', null, 'Alert when'), kind), secs.metric, secs.offline, secs.software, secs.service,
    h('div', { class: 'field' }, h('span', null, 'Applies to'), h('div', { class: 'row' }, scope, scopeVal, scopeList)),
    h('label', { class: 'field' }, h('span', null, 'How serious'), sev), repBox,
    h('label', { class: 'row tight' }, tg, ' Also send to Telegram and e-mail (when they are set up in Settings)'),
    h('label', { class: 'field' }, h('span', null, 'Webhook (Slack, Teams, Discord or any address that accepts a JSON post)'), hook),
    h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Every rule shows in the Alerts list. The alert closes by itself when the condition clears.'));
  sync();
  const ok = await modal(isNew ? 'New alert rule' : 'Edit alert rule', body, [{ label: 'Cancel', value: false }, { label: 'Save rule', value: true, cls: 'primary' }], { wide: true });
  if (!ok) return false;
  const target = scope.value === 'group' ? { group: scopeVal.value.trim() } : scope.value === 'tag' ? { tag: scopeVal.value.trim().toLowerCase() } : { all: true };
  const out = { name: name.value, enabled: r.enabled, kind: kind.value, target, severity: sev.value, telegram: tg.checked, webhook: hook.value.trim() };
  if (out.kind !== 'offline' && repScript.value) out.repair = { scriptId: repScript.value, waitMin: Number(repWait.value) || 5 };
  if (out.kind === 'metric') Object.assign(out, { metric: metric.value, op: op.value, value: Number(value.value), forMin: Number(forMin.value) || 0 });
  if (out.kind === 'offline') out.minutes = Number(minutes.value);
  if (out.kind === 'software') Object.assign(out, { software: soft.value, present: present.value === 'true' });
  if (out.kind === 'service') out.service = service.value;
  try { await api(isNew ? 'POST' : 'PUT', isNew ? '/api/alert-rules' : '/api/alert-rules/' + r.id, out); toast('Rule saved', 'ok'); return true; }
  catch (e) { toast(e.message, 'bad'); return ruleDialog(Object.assign({}, rule, out)); }
}

function customRulesPanel(onChange) {
  const host = h('div', { class: 'panel flush', style: { marginTop: '16px' } });
  const load = async () => {
    let rules;
    try { rules = (await api('GET', '/api/alert-rules')).rules; } catch (e) { clear(host).append('Could not load rules: ' + e.message); return; }
    const row = x => h('div', { class: 'finding', style: { gridTemplateColumns: '1fr auto' } },
      h('div', null, h('div', { class: 'ft' }, x.name, ' ', sevBadge(x.severity), x.open ? h('span', { class: 'muted' }, '  · ' + x.open + ' open') : null),
        h('div', { class: 'fd' }, x.summary + ' · ' + (x.target.group ? 'group ' + x.target.group : x.target.tag ? 'tag ' + x.target.tag : 'all PCs') + (x.repair ? ' · tries a repair script first' : '') + (x.webhook ? ' · webhook' : '') + (x.telegram ? ' · Telegram/e-mail' : '')),
        x.enabled ? null : h('div', { class: 'muted small-text' }, 'Switched off')),
      h('div', { class: 'row tight' },
        actionButton(x.enabled ? 'Switch off' : 'Switch on', async () => { const { open, summary, created, ...body } = x; await api('PUT', '/api/alert-rules/' + x.id, Object.assign(body, { enabled: !x.enabled })); load(); onChange && onChange(); }, 'small'),
        x.webhook || x.telegram ? actionButton('Send test', async () => { await api('POST', `/api/alert-rules/${x.id}/test`, {}); toast('Test message sent', 'ok'); }, 'small') : null,
        h('button', { class: 'small', onclick: async () => { if (await ruleDialog(x)) { load(); onChange && onChange(); } } }, 'Edit'),
        actionButton('Delete', async () => { if (await confirmDialog('Delete the rule "' + x.name + '"? Its open alerts close.', 'Delete', true)) { await api('DELETE', '/api/alert-rules/' + x.id); load(); onChange && onChange(); } }, 'small')));
    clear(host).append(
      h('div', { class: 'phead' }, h('h3', null, 'Your rules'), h('button', { class: 'primary small', onclick: async () => { if (await ruleDialog({})) { load(); onChange && onChange(); } } }, 'New rule')),
      rules.length ? rules.map(row) : emptyState('🔔', 'No custom rules yet', 'Add a rule for what matters to you: a PC stuck at high CPU, a service that stopped, a program that should be installed. Start from an example or build your own.'));
  };
  load();
  return host;
}

// ---------- alerts ----------
route(/^\/alerts$/, viewAlerts);
async function viewAlerts() {
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('alerts', [pageHead('Alerts', 'Problems that need your attention', [h('a', { class: 'btn', href: '#/settings' }, 'Alert settings'),
    actionButton('Clear resolved', async () => { await api('POST', '/api/alerts/clear', {}); load(); })]), host]);
  const my = routeToken;
  const rulesPanel = customRulesPanel(() => load()), watchesPanel = watchPanel();
  const f = { sev: 'all' };
  const tone = s => s === 'critical' ? 'bad' : s === 'warning' ? 'warn' : 'info';
  const load = async () => {
    let list;
    try { list = await api('GET', '/api/alerts'); } catch (e) { clear(host).append('Could not load: ' + e.message); return; }
    if (my !== routeToken) return;
    const open = list.filter(a => isZero(a.resolved)), done = list.filter(a => !isZero(a.resolved));
    setAlertCount(open.filter(a => !a.acked).length);
    const urgent = open.filter(a => a.severity === 'critical').length, unseen = open.filter(a => !a.acked);
    const weekAgo = Date.now() - 7 * 864e5, fixed = done.filter(a => new Date(a.resolved).getTime() >= weekAgo).length;
    const shown = f.sev === 'all' ? open : open.filter(a => a.severity === f.sev);
    const row = a => h('div', { class: 'wrow ' + tone(a.severity) },
      h('span', { class: 'edge' }),
      h('div', { class: 'wmain' }, h('b', null, a.title), a.detail ? h('span', { class: 'muted small-text' }, a.detail) : null, repairLine(a),
        h('span', { class: 'muted small-text' }, [sevName(a.severity), 'opened ' + fmtAgo(a.opened), isZero(a.resolved) ? null : 'resolved ' + fmtAgo(a.resolved), a.acked && isZero(a.resolved) ? 'acknowledged' : null].filter(Boolean).join(' · '))),
      h('div', { class: 'astrip' }, a.deviceId && a.rule !== 'new_device' ? ustrip(a.deviceId) : null),
      h('div', { class: 'wacts' }, a.deviceId && a.rule !== 'new_device' ? h('a', { class: 'btn small', href: '#/d/' + a.deviceId + (a.rule === 'security' || a.rule === 'patches' ? '/security' : '') }, 'View PC') : a.rule === 'new_device' ? h('a', { class: 'btn small', href: '#/devices' }, 'Review') : null,
        isZero(a.resolved) && !a.acked ? actionButton('Acknowledge', async () => { await api('POST', `/api/alerts/${a.id}/ack`, {}); load(); }, 'small') : null));
    const seg = h('div', { class: 'seg' }, [['all', 'All'], ['critical', 'Critical'], ['warning', 'Warning'], ['info', 'Information']].map(([k, l]) => {
      const n = k === 'all' ? open.length : open.filter(a => a.severity === k).length;
      return h('button', { type: 'button', class: f.sev === k ? 'on' : '', onclick: () => { f.sev = k; load(); } }, l + (n ? ' ' + n : ''));
    }));
    clear(host).append(
      h('div', { class: 'kpis', style: { marginBottom: '22px' } }, kpiTile('Open alerts', open.length, unseen.length ? unseen.length + ' not acknowledged' : null, '#/alerts'), kpiTile('Urgent', urgent, null, '#/alerts'), kpiTile('Resolved this week', fixed, null, '#/alerts')),
      h('div', { class: 'panel flush' }, h('div', { class: 'phead' }, h('h3', null, 'Open'), h('div', { class: 'row tight' }, seg,
        unseen.length > 1 ? actionButton('Acknowledge all', async () => { for (const a of unseen) await api('POST', `/api/alerts/${a.id}/ack`, {}); toast('Acknowledged ' + unseen.length + ' alerts', 'ok'); load(); }, 'small') : null)),
        shown.length ? h('div', { class: 'work apage' }, shown.map(row)) : emptyState('🎉', open.length ? 'Nothing at this level' : 'All clear', open.length ? 'Pick another level above to see the rest.' : 'No open alerts. Helm checks continuously and can message you on Telegram when something breaks.')),
      done.length ? h('details', { class: 'panel flush fold', style: { marginTop: '16px' } }, h('summary', null, 'Resolved (' + done.length + ')'), h('div', { class: 'work apage' }, done.slice(0, 100).map(row))) : null,
      rulesPanel, watchesPanel);
  };
  load(); every(10000, load);
}
// How the repair of an alert is going.
function repairLine(a) {
  const r = a.repair; if (!r) return null;
  return h('span', { class: 'small-text repairline' }, icon('zap'), { running: 'Running the script "' + r.script + '"…', waiting: 'The script "' + r.script + '" ran. Checking until ' + fmtShort(r.until) + ' that it helped.',
    helped: 'Solved by the script "' + r.script + '".', failed: 'The script "' + r.script + '" did not solve it: ' + (r.detail || 'unknown reason') + '.' }[r.state] || '');
}
const sevName = s => ({ critical: 'Critical', warning: 'Warning', info: 'Information' }[s] || s);

// ---------- sessions ----------
route(/^\/sessions$/, viewSessions);
async function viewSessions() {
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('sessions', [pageHead('Remote sessions', 'Who connected to which PC, how, and for how long. Includes refused attempts.', h('a', { class: 'btn', href: '/api/reports/sessions', download: '' }, 'Export CSV')), host]);
  const my = routeToken;
  let rows = [], kind = 'all', q = '';
  const KIND = { screen: 'Remote screen', term: 'Terminal', file: 'File transfer', rdp: 'RDP tunnel' };
  const draw = () => {
    const r = rows.filter(x => (kind === 'all' || x.kind === kind) && (!q || (x.deviceName + ' ' + (x.user || '') + ' ' + x.ip + ' ' + x.detail).toLowerCase().includes(q)));
    const search = h('input', { type: 'search', placeholder: 'Search PC, user or IP…', value: q, 'aria-label': 'Search sessions' });
    search.addEventListener('input', () => { q = search.value.toLowerCase(); const p = search.selectionStart; draw(); const n = $('input[aria-label="Search sessions"]'); if (n) { n.focus(); n.setSelectionRange(p, p); } });
    const active = rows.filter(x => x.result === 'active').length;
    clear(host).append(
      h('div', { class: 'kpis' }, h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Sessions on record'), h('div', { class: 'val' }, String(rows.length))),
        h('div', { class: 'kpi ' + (active ? 'accent' : '') }, h('div', { class: 'lbl' }, 'Active now'), h('div', { class: 'val' }, String(active))),
        h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Refused'), h('div', { class: 'val' }, String(rows.filter(x => x.result === 'refused').length)), h('div', { class: 'note' }, 'blocked by the person at the PC or an error'))),
      h('div', { class: 'toolbar' }, h('div', { class: 'grow' }, search), h('div', { class: 'pills' }, [['all', 'All']].concat(Object.entries(KIND)).map(([k, l]) => h('button', { class: 'pill' + (kind === k ? ' on' : ''), onclick: () => { kind = k; draw(); } }, l)))),
      h('div', { class: 'panel flush' }, table(['Started', 'PC', 'Type', 'Duration', 'Opened by', 'From', 'Result', 'Details'].map(x => ({ label: x })), r.map(x => h('tr', null,
        h('td', { class: 'nowrap' }, fmtShort(x.started)), h('td', null, h('a', { href: '#/d/' + x.deviceId }, x.deviceName)),
        h('td', null, KIND[x.kind] || x.kind, x.viewOnly ? h('span', { class: 'muted' }, ' (view only)') : null),
        h('td', { class: 'nowrap' }, x.result === 'active' ? 'in progress' : fmtSpan(x.started, x.ended) || '–'), h('td', null, x.user || h('span', { class: 'muted' }, '–')), h('td', { class: 'muted' }, x.ip),
        h('td', null, h('span', { class: 'badge ' + x.result }, x.result)), h('td', { class: 'muted wrap' }, x.detail || ''))), { empty: 'No sessions recorded yet. Screen, terminal, file and RDP sessions will appear here.' })));
  };
  const load = async () => { try { rows = await api('GET', '/api/sessions?limit=500'); if (my === routeToken) draw(); } catch (e) { clear(host).append('Could not load: ' + e.message); } };
  load(); every(10000, () => { if (!document.activeElement || document.activeElement.tagName !== 'INPUT') load(); });
}

// ---------- reports ----------
route(/^\/reports$/, viewReports);
function viewReports() {
  const card = (title, text, kind, ic) => h('div', { class: 'panel stack' }, h('div', { class: 'row' }, h('span', { class: 'avatar' }, icon(ic)), h('h3', { style: { margin: 0 } }, title)), h('p', { class: 'muted', style: { margin: 0, flex: 1 } }, text),
    h('div', null, h('a', { class: 'btn', href: '/api/reports/' + kind, download: '' }, 'Download CSV')));
  shell('reports', [pageHead('Reports', 'Export data for spreadsheets, audits or customers'),
    h('div', { class: 'grid' },
      card('PC inventory', 'Every managed PC with group, tags, OS, agent version, user, live CPU and memory.', 'inventory', 'devices'),
      card('Hardware inventory', 'Manufacturer, model, serial, CPU, RAM and BIOS of every PC, as last collected.', 'hardware', 'devices'),
      card('Vulnerabilities', 'All findings from the latest scan of each PC: CVEs, patches, configuration problems and open ports.', 'vulnerabilities', 'shield'),
      card('Installed software', 'Software found on each PC by the last scan, with versions and publishers.', 'software', 'box'),
      card('Remote sessions', 'History of screen, terminal, file and RDP sessions with times and source IPs.', 'sessions', 'video'),
      card('Activity log', 'Audit trail of actions taken in this console.', 'audit', 'list'),
      h('div', { class: 'panel stack' }, h('div', { class: 'row' }, h('span', { class: 'avatar' }, icon('dash')), h('h3', { style: { margin: 0 } }, 'Security summary')), h('p', { class: 'muted', style: { margin: 0, flex: 1 } }, 'A one-page printable overview. Use Print and choose "Save as PDF".'),
        h('div', null, h('a', { class: 'btn primary', href: '#/reports/summary' }, 'Open summary')))),
    h('p', { class: 'muted', style: { marginTop: '16px' } }, 'CSV files open in Excel and Google Sheets.')]);
}

route(/^\/reports\/summary$/, viewSummary);
async function viewSummary() {
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('reports', [pageHead('Security summary', new Date().toLocaleDateString([], { dateStyle: 'long' }), [h('a', { class: 'btn', href: '#/reports' }, 'Back'), h('button', { class: 'primary', onclick: () => window.print() }, 'Print / save as PDF')]), host]);
  try {
    const [d, sec] = await Promise.all([api('GET', '/api/dashboard'), api('GET', '/api/security')]);
    const top = sec.findings.filter(x => x.severity === 'critical' || x.severity === 'high').slice(0, 15);
    clear(host).append(
      h('div', { class: 'kpis' }, h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Managed PCs'), h('div', { class: 'val' }, String(d.total))),
        h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Average score'), h('div', { class: 'val' }, d.avgScore == null ? '–' : d.avgScore)),
        h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'Critical'), h('div', { class: 'val' }, String(d.counts.critical))), h('div', { class: 'kpi' }, h('div', { class: 'lbl' }, 'High'), h('div', { class: 'val' }, String(d.counts.high)))),
      panel('PCs by score', null, null, table(['PC', 'Group', 'Score', 'Critical', 'High', 'Medium', 'Low', 'Scanned'].map(x => ({ label: x })), [...sec.devices].sort((a, b) => ((a.security ? a.security.score : 101) - (b.security ? b.security.score : 101))).map(x => h('tr', null,
        h('td', null, x.name), h('td', null, x.group || ''), h('td', null, x.security ? String(x.security.score) : '–'), ...['critical', 'high', 'medium', 'low'].map(k => h('td', null, x.security ? String(x.security.counts[k]) : '–')), h('td', null, x.security ? fmtShort(x.security.at) : 'never'))))),
      panel('Most serious findings', 'Critical and high, widest impact first', null, top.length ? table(['Severity', 'Finding', 'PCs'].map(x => ({ label: x })), top.map(x => h('tr', null, h('td', null, sevBadge(x.severity)), h('td', null, x.title), h('td', null, String(x.devices.length))))) : h('p', { class: 'muted' }, 'No critical or high findings.')),
      h('p', { class: 'muted small-text', style: { marginTop: '12px' } }, 'Vulnerability matches are potential: a version in an affected range may already be fixed by a vendor backport. Verify before acting.'));
  } catch (e) { clear(host).append('Could not load: ' + e.message); }
}

// ---------- settings ----------
route(/^\/settings$/, viewSettings);
async function viewSettings() {
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('settings', [pageHead('Settings', 'Updates, alerts, scanning and backups'), host]);
  const my = routeToken;
  let s;
  try { s = await api('GET', '/api/settings'); } catch (e) { clear(host).append('Could not load: ' + e.message); return; }
  if (my !== routeToken) return;
  const rules = Object.assign({}, s.rules);
  const tgOn = toggle(s.telegram.enabled), token = h('input', { type: 'password', autocomplete: 'off', placeholder: s.telegram.tokenSet ? '•••••••• (saved; leave blank to keep)' : '123456:ABC-DEF…' });
  const chat = h('input', { type: 'text', placeholder: 'e.g. 123456789', value: s.telegram.chatId });
  const em = s.email, emOn = toggle(em.enabled), emHost = h('input', { type: 'text', placeholder: 'smtp.example.com', value: em.host }), emPort = h('input', { type: 'number', min: 1, max: 65535, value: em.port }),
    emSec = h('select', null, [['starttls', 'STARTTLS (port 587)'], ['tls', 'TLS (port 465)'], ['none', 'None (port 25, no password)']].map(([v, t]) => h('option', { value: v, selected: em.security === v }, t))),
    emUser = h('input', { type: 'text', autocomplete: 'off', value: em.user }), emPass = h('input', { type: 'password', autocomplete: 'new-password', placeholder: em.passSet ? '•••••••• (saved; leave blank to keep)' : '' }),
    emFrom = h('input', { type: 'text', placeholder: 'Helm <helm@example.com>', value: em.from }), emTo = h('input', { type: 'text', placeholder: 'you@example.com, helper@example.com', value: em.to });
  emSec.onchange = () => { emPort.value = { starttls: 587, tls: 465, none: 25 }[emSec.value]; };
  const offline = h('input', { type: 'number', min: 0, max: 10080, value: s.offlineMinutes, style: { width: '7em' } });
  const disk = h('input', { type: 'number', min: 0, max: 90, value: s.diskFreePct, style: { width: '7em' } });
  const battery = h('input', { type: 'number', min: 0, max: 95, value: s.batteryPct, style: { width: '7em' } });
  const autoScan = toggle(s.autoScan), every_ = h('input', { type: 'number', min: 1, max: 720, value: s.scanEveryHours, style: { width: '7em' } });
  const nvd = h('input', { type: 'password', autocomplete: 'off', placeholder: s.nvdKeySet ? '•••••••• (saved)' : 'Optional NVD API key' });
  let clearTok = false, clearNvd = false;
  const manualAgents = toggle(!s.manualAgentUpdates);
  const updBox = h('div', { class: 'updbox' }, h('span', { class: 'spinner' }));
  const PLAT = { windows: 'Windows', darwin: 'macOS', linux: 'Linux' }, ARCH = { amd64: 'x64', arm64: 'ARM64' };
  const platName = (k) => { const [o, a] = k.split('-'); return (PLAT[o] || o) + ' ' + (ARCH[a] || a); };
  const vnorm = (v) => String(v || '').replace(/^v/, '');
  const drawUpd = async () => {
    let u; try { u = await api('GET', '/api/update'); } catch (e) { clear(updBox).append(h('div', { class: 'notice bad' }, e.message)); return; }
    let devs = []; try { devs = (await getDevices()).filter(d => d.approved); } catch (e) {}
    const rel = Object.entries(u.agentReleases || {});
    const latest = vnorm(u.latest || u.current);
    const behind = devs.filter(d => vnorm(d.hello && d.hello.version) !== latest);
    const upTo = devs.length - behind.length;
    const state = u.error ? 'err' : u.serverNewer ? 'new' : u.latest ? 'ok' : 'idle';
    const checked = h('span', { class: 'updago' }, u.latest ? 'Checked ' + fmtAgo(u.checked) : 'Not checked yet');
    const tick = setInterval(() => { if (!checked.isConnected) return clearInterval(tick); checked.textContent = u.latest ? 'Checked ' + fmtAgo(u.checked) : 'Not checked yet'; }, 30000);
    const headline = { ok: 'Up to date', new: 'Version ' + u.latest + ' is available', err: 'Could not check for updates', idle: 'Not checked yet' }[state];
    const hero = h('div', { class: 'updhero ' + state },
      h('div', { class: 'updmark' }, brandMark()[0]),
      h('div', { class: 'updmain' },
        h('div', { class: 'updtitle' }, h('b', null, 'Helm Cloud'), h('span', { class: 'updver' }, 'Version ' + (u.current || S.version || '…'))),
        h('div', { class: 'updstate' }, h('span', { class: 'sdot ' + (state === 'ok' ? 'ok' : state === 'err' ? 'bad' : 'wait') }), h('b', null, headline)), h('div', { class: 'updago muted' }, checked)),
      h('div', { class: 'updacts' },
        u.canApply && u.serverNewer ? actionButton('Update to ' + u.latest, async () => {
          if (!(await confirmDialog('Install ' + u.latest + ' and restart the server? PCs reconnect automatically in a few seconds.', 'Update server'))) return;
          await save(true); const r = await api('POST', '/api/update/server', {}); toast('Installed ' + r.version + '. Restarting…', 'ok'); setTimeout(() => location.reload(), 6000);
        }, 'primary') : null,
        actionButton('Check now', async () => { await save(true); await api('POST', '/api/update/check', {}); drawUpd(); })));
    const note = u.serverNewer && u.notes ? h('div', { class: 'notice' }, u.notes) : null;
    const pct = devs.length ? Math.round(upTo / devs.length * 100) : 0;
    const fleet = h('section', { class: 'updsec' },
      h('div', { class: 'updsechead' }, h('b', null, 'PCs on the latest agent'), h('span', { class: 'updnum' }, devs.length ? upTo + ' of ' + devs.length : 'No PCs yet')),
      h('div', { class: 'updbar' + (devs.length && !behind.length ? ' full' : ''), role: 'progressbar', 'aria-valuenow': pct, 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('i', { style: { width: pct + '%' } })),
      devs.length && behind.length ? h('div', { class: 'updbehind' }, h('span', { class: 'muted' }, 'Waiting to update:'),
        ...behind.slice(0, 8).map(d => h('a', { class: 'chip ' + (d.online ? 'on' : 'off'), href: '#/d/' + d.id, title: (d.online ? 'Online' : 'Offline') + ' · agent ' + ((d.hello && d.hello.version) || 'unknown') }, d.name)),
        behind.length > 8 ? h('span', { class: 'muted' }, '+' + (behind.length - 8) + ' more') : null,
        h('span', { class: 'muted small-text' }, 'Offline PCs update when they reconnect.')) : null);
    const plat = h('section', { class: 'updsec' },
      h('div', { class: 'updsechead' }, h('b', null, 'Agent builds ready to roll out')),
      rel.length ? h('div', { class: 'updplat' }, rel.map(([k, v]) => h('span', { class: 'updchip' }, h('span', { class: 'sdot ok' }), platName(k), h('b', null, v)))) : h('div', { class: 'muted' }, 'None imported yet. Press Update PCs now.'),
      h('div', { class: 'updsetrow' },
        h('div', null, h('b', null, 'Roll agent updates out automatically'), h('div', { class: 'muted small-text' }, 'Helm fetches new agent versions by itself. With a test PC, they go there first.')),
        manualAgents),
      h('div', { class: 'row' }, actionButton('Update PCs now', async () => { await save(true); await api('POST', '/api/update/agents', {}); toast(u.rollout.testPcs.length ? 'Fetched. The test PC gets it first.' : 'Fetched. PCs update themselves within a few hours.', 'ok'); drawUpd(); })));
    clear(updBox).append(hero,
      !u.keyConfigured ? h('div', { class: 'notice warn' }, 'This server was built without a release key, so cloud updates are switched off. Install a build made with build.sh.') : null,
      u.error ? h('div', { class: 'notice bad' }, u.error) : null, note, fleet, rolloutBox(u, devs), plat, serverWindowBox(u), versionsBox(u));
  };
  // Which PCs try a new agent first, and how far the newest version has got.
  const rolloutBox = (u, devs) => {
    const r = u.rollout, ids = new Set(r.testPcs.map(p => p.id)), ro = S.role === 'viewer';
    const put = async (body) => { await api('PUT', '/api/update/rollout', { testPcs: [...ids], waitHours: r.waitHours, ...body }); drawUpd(); };
    const add = h('select', { 'aria-label': 'Add a test PC' }, h('option', { value: '' }, ids.size ? 'Add another PC\u2026' : 'Choose a PC\u2026'),
      devs.filter(d => !ids.has(d.id)).sort((a, b) => a.name.localeCompare(b.name)).map(d => h('option', { value: d.id }, d.name)));
    add.onchange = async () => { if (!add.value) return; ids.add(add.value); try { await put({}); toast('New versions go to this PC first', 'ok'); } catch (e) { toast(e.message, 'bad'); drawUpd(); } };
    const wait = h('select', { 'aria-label': 'When the other PCs follow' }, [[0, 'When I press Release'], [1, 'After 1 hour without problems'], [24, 'After 24 hours without problems'], [72, 'After 3 days without problems']].map(([v, l]) => h('option', { value: v, selected: v === r.waitHours }, l)));
    wait.onchange = async () => { try { await put({ waitHours: Number(wait.value) }); toast('Saved', 'ok'); } catch (e) { toast(e.message, 'bad'); drawUpd(); } };
    const on = p => vnorm(p.version) === vnorm(r.version);
    const chip = p => h('span', { class: 'updchip' }, h('span', { class: 'sdot ' + (r.stage === 'failed' ? 'bad' : on(p) && p.online ? 'ok' : 'wait') }), h('a', { href: '#/d/' + p.id }, p.name),
      h('span', { class: 'muted' }, on(p) ? (p.online ? 'runs ' + p.version : 'has ' + p.version + ', offline') : r.stage === 'failed' ? 'runs ' + (p.version || '?') : p.online ? 'gets ' + r.version + ' next' : 'offline'),
      ro ? null : h('button', { class: 'ghost small', 'aria-label': 'Stop testing on ' + p.name, title: 'Stop testing on this PC', onclick: async () => {
        if (ids.size === 1 && !(await confirmDialog('Without a test PC, new versions go to all PCs at once.', 'Remove'))) return;
        ids.delete(p.id); try { await put({}); } catch (e) { toast(e.message, 'bad'); drawUpd(); }
      } }, '\u00d7'));
    const others = r.waiting === 1 ? '1 PC does' : r.waiting + ' PCs do';
    const release = (label, ask, cls) => ro ? null : actionButton(label, async () => {
      if (!(await confirmDialog(ask, label))) return;
      await api('POST', '/api/update/release', { version: r.version }); toast('Released. Online PCs update within minutes.', 'ok'); drawUpd();
    }, cls);
    let state = null;
    if (ids.size && r.version) {
      if (r.stage === 'testing') state = h('div', { class: 'notice row spread' }, h('span', null, r.testPcs.some(on) ? 'Agent ' + r.version + ' is being tried since ' + fmtAgo(r.testPcs.filter(on).map(p => p.since).filter(Boolean).sort()[0] || r.since) + '.' : 'Agent ' + r.version + ' waits for a test PC to install it.', ' The other PCs stay on the version they run.'),
        release('Release now', 'Agent ' + r.version + ' has not proved itself yet. Give it to all PCs anyway?', ''));
      else if (r.stage === 'ready') state = h('div', { class: 'notice ok row spread' }, h('span', null, h('b', null, 'Agent ' + r.version + ' runs well. '), r.waiting ? others + ' not have it yet.' : 'Every PC has it.'), release('Release', 'Give agent ' + r.version + ' to all PCs?', 'primary'));
      else if (r.stage === 'released') state = h('div', { class: 'muted small-text' }, 'Agent ' + r.version + ' is released to all PCs.');
    }
    if (r.stage === 'failed') state = h('div', { class: 'notice bad row spread' }, h('span', null, h('b', null, 'Agent ' + r.version + ' was stopped: '), r.why + '. PCs without it stay on the version they run.'),
      release('Release anyway', 'This version did not work: ' + r.why + '. Give it to all PCs anyway?', 'danger'));
    return h('section', { class: 'updsec' }, h('div', { class: 'updsechead' }, h('b', null, 'Try new versions on a test PC first')),
      state,
      ids.size ? h('div', { class: 'updplat' }, r.testPcs.map(chip)) : h('div', { class: 'muted small-text' }, 'No test PC is chosen, so new agent versions go to all PCs at once. Choose a PC of your own; a Windows PC is best, because most problems show up there.'),
      ro ? null : h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Test PCs'), add), ids.size ? h('label', { class: 'field' }, h('span', null, 'The other PCs follow'), wait) : null),
      h('div', { class: 'muted small-text' }, 'A PC on which a new agent does not start or cannot connect goes back to the version before by itself.'));
  };
  // Scheduled server updates: Helm installs a newer release of itself inside this window, never during a remote session.
  const serverWindowBox = (u) => {
    const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
    const box = h('section', { class: 'updsec' }, h('div', { class: 'updsechead' }, h('b', null, 'Update this server automatically')), h('span', { class: 'spinner' }));
    (async () => {
      let w; try { w = await api('GET', '/api/server-update-window'); } catch (e) { box.lastChild.replaceWith(h('div', { class: 'notice bad' }, e.message)); return; }
      const st = { enabled: w.enabled, days: new Set(w.days), startHour: w.startHour, hours: w.hours || 2 };
      const en = toggle(st.enabled, v => { st.enabled = v; });
      const dayRow = h('div', { class: 'pills' }, DAYS.map((d, i) => {
        const b = h('button', { type: 'button', class: 'pill' + (st.days.has(i) ? ' on' : ''), 'aria-pressed': String(st.days.has(i)) }, d);
        b.addEventListener('click', () => { st.days.has(i) ? st.days.delete(i) : st.days.add(i); b.classList.toggle('on', st.days.has(i)); b.setAttribute('aria-pressed', String(st.days.has(i))); });
        return b;
      }));
      const start = h('select', null, Array.from({ length: 24 }, (_, i) => h('option', { value: i, selected: i === st.startHour }, String(i).padStart(2, '0') + ':00')));
      const len = h('select', null, [1, 2, 3, 4, 6, 8, 12].map(n => h('option', { value: n, selected: n === st.hours }, n + (n === 1 ? ' hour' : ' hours'))));
      box.lastChild.replaceWith(h('div', { class: 'stack' },
        !w.canApply ? h('div', { class: 'notice warn' }, 'This server cannot replace itself (it needs a release build on Linux or Windows), so it cannot update on a schedule.') : null,
        h('div', { class: 'updsetrow', style: { borderTop: 0, paddingTop: 0 } }, h('div', null, h('b', null, 'Install new versions of Helm in this window'), h('div', { class: 'muted small-text' }, 'The server restarts for a few seconds and PCs reconnect by themselves. It waits while someone has a remote screen or terminal open.')), en),
        h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Days'), dayRow)),
        h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Starts at'), start), h('label', { class: 'field' }, h('span', null, 'Window length'), len)),
        h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Times are the server\'s local time.'),
        h('div', { class: 'row' }, actionButton('Save schedule', async () => {
          await api('PUT', '/api/server-update-window', { enabled: st.enabled, days: [...st.days].sort(), startHour: Number(start.value), hours: Number(len.value) });
          toast(st.enabled ? 'Scheduled. Helm updates itself inside this window.' : 'Saved. Automatic server updates are off.', 'ok');
        }))));
    })();
    return box;
  };
  // Release timeline: the newest versions at a glance with their logs; any version can be installed (or rolled back to).
  const versionsBox = (u) => {
    const box = h('section', { class: 'updsec' }, h('div', { class: 'updsechead' }, h('b', null, 'Versions')), h('span', { class: 'spinner' }));
    (async () => {
      let r; try { r = await api('GET', '/api/update/releases'); } catch (e) { box.lastChild.replaceWith(h('div', { class: 'notice bad' }, e.message)); return; }
      const when = (t) => t ? new Date(t).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) : '';
      const item = (x, i) => {
        const tags = [x.current ? h('span', { class: 'badge ok' }, 'running') : null, i === 0 && !x.prerelease ? h('span', { class: 'badge info' }, 'latest') : null,
          x.prerelease ? h('span', { class: 'badge warning' }, 'pre-release') : null, !x.hasServer ? h('span', { class: 'badge' }, 'no ' + r.platform + ' build') : null];
        const can = u.canApply && !x.current && x.hasServer;
        const btn = can ? actionButton(x.newer ? 'Install' : 'Roll back', async () => {
          const msg = x.newer ? 'Install ' + x.tag + ' and restart the server? PCs reconnect automatically in a few seconds.'
            : x.tag + ' is older than the version you run. A backup is taken first, but an older version may not understand newer data. Go back to ' + x.tag + '?';
          if (!(await confirmDialog(msg, x.newer ? 'Install version' : 'Roll back'))) return;
          const res = await api('POST', '/api/update/server', { version: x.tag });
          toast('Installed ' + res.version + '. Restarting…', 'ok'); setTimeout(() => location.reload(), 6000);
        }, x.newer ? 'primary' : '') : null;
        return h('li', { class: 'tlitem' + (x.current ? ' now' : '') }, h('span', { class: 'tldot' }),
          h('details', { class: 'tlbody' },
            h('summary', null, h('b', null, x.tag), h('span', { class: 'muted' }, when(x.published)), ...tags, h('span', { class: 'grow' }), btn), relBody(x)));
      };
      const list = r.releases;
      const ul = h('ol', { class: 'timeline' }, list.slice(0, 5).map(item));
      const more = list.length > 5 ? h('button', { class: 'small', onclick: () => { more.remove(); list.slice(5).forEach((x, i) => ul.append(item(x, i + 5))); } }, 'Show ' + (list.length - 5) + ' older versions') : null;
      box.lastChild.replaceWith(list.length ? h('div', null, ul, more) : h('div', { class: 'muted' }, 'No releases with a Helm manifest were found in this repository.'));
    })();
    return box;
  };
  setTimeout(drawUpd, 0);
  const save = async (quiet) => {
    const body = { manualAgentUpdates: !manualAgents.querySelector('input').checked, telegram: { enabled: tgOn.querySelector('input').checked, chatId: chat.value, token: token.value, clearToken: clearTok },
      email: { enabled: emOn.querySelector('input').checked, host: emHost.value, port: Number(emPort.value), security: emSec.value, user: emUser.value, pass: emPass.value, from: emFrom.value, to: emTo.value },
      offlineMinutes: Number(offline.value), diskFreePct: Number(disk.value), batteryPct: Number(battery.value), autoScan: autoScan.querySelector('input').checked, scanEveryHours: Number(every_.value), rules };
    if (nvd.value || clearNvd) body.nvdKey = clearNvd ? '' : nvd.value;
    await api('PUT', '/api/settings', body); if (quiet === true) return; toast('Settings saved', 'ok'); viewSettings();
  };
  clear(host).append(
    h('div', { class: 'grid two' },
      h('div', { class: 'stack' },
        panel('Updates', 'About this Helm and new versions', null, updBox),
        backupPanel(),
        panel('Telegram notifications', 'Get alerts on your phone', null, h('div', { class: 'stack' },
          h('div', { class: 'row spread' }, h('span', null, 'Send alerts to Telegram'), tgOn),
          h('label', { class: 'field' }, h('span', null, 'Bot token'), token, h('span', { class: 'hint' }, 'Create a bot with @BotFather in Telegram and paste the token it gives you.')),
          h('label', { class: 'field' }, h('span', null, 'Chat ID'), chat, h('span', { class: 'hint' }, 'Send any message to your bot, then open https://api.telegram.org/bot<token>/getUpdates and copy the number after "chat":{"id":.')),
          h('div', { class: 'row' }, actionButton('Send test message', async () => { await save(); await api('POST', '/api/settings/telegram-test', {}); toast('Test message sent. Check Telegram.', 'ok'); }),
            s.telegram.tokenSet ? h('button', { class: 'danger', onclick: e => { clearTok = true; token.value = ''; token.placeholder = 'Token will be removed on save'; e.target.disabled = true; } }, 'Remove saved token') : null))),
        panel('E-mail notifications', 'Send alerts to your inbox', null, h('div', { class: 'stack' },
          h('div', { class: 'row spread' }, h('span', null, 'Send alerts by e-mail'), emOn),
          h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'SMTP server'), emHost), h('label', { class: 'field' }, h('span', null, 'Port'), emPort)),
          h('label', { class: 'field' }, h('span', null, 'Security'), emSec),
          h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'User name (optional)'), emUser), h('label', { class: 'field' }, h('span', null, 'Password'), emPass)),
          h('label', { class: 'field' }, h('span', null, 'Send from'), emFrom),
          h('label', { class: 'field' }, h('span', null, 'Send to'), emTo, h('span', { class: 'hint' }, 'Separate several addresses with commas. A password is only ever sent over an encrypted connection.')),
          h('div', { class: 'row' }, actionButton('Send test e-mail', async () => { await save(true); await api('POST', '/api/settings/email-test', {}); toast('Test e-mail sent. Check your inbox.', 'ok'); }),
            em.passSet ? h('button', { class: 'danger', onclick: async e => { await api('PUT', '/api/settings', { ...{ email: { ...Object.fromEntries(Object.entries(em).filter(([k]) => k !== 'passSet')), clearPass: true } }, offlineMinutes: s.offlineMinutes, diskFreePct: s.diskFreePct, autoScan: s.autoScan, scanEveryHours: s.scanEveryHours, telegram: { enabled: s.telegram.enabled, chatId: s.telegram.chatId } }); toast('Saved password removed', 'ok'); viewSettings(); } }, 'Remove saved password') : null))),
        panel('Thresholds', null, null, h('div', { class: 'stack' },
          h('label', { class: 'field' }, h('span', null, 'Alert when a PC has been offline for (minutes, 0 = never)'), offline),
          h('label', { class: 'field' }, h('span', null, 'Alert when a drive has less free space than (percent, 0 = never)'), disk),
          h('label', { class: 'field' }, h('span', null, 'Alert when a battery holds less of its original capacity than (percent, 0 = never)'), battery)))),
      h('div', { class: 'stack' },
        panel('Alert rules', 'Choose what raises an alert', null, h('div', { class: 'stack', style: { gap: '14px' } }, s.ruleInfo.map(r => h('div', { class: 'row spread', style: { flexWrap: 'nowrap' } },
          h('div', null, h('b', null, r.title), h('div', { class: 'muted small-text' }, r.desc)), toggle(rules[r.id], v => { rules[r.id] = v; }))))),
        panel('Vulnerability scanning', 'Software is matched against the US NVD database', null, h('div', { class: 'stack' },
          h('div', { class: 'row spread' }, h('span', null, 'Scan online PCs automatically'), autoScan),
          h('label', { class: 'field' }, h('span', null, 'Scan each PC every (hours)'), every_),
          h('label', { class: 'field' }, h('span', null, 'NVD API key (optional)'), nvd, h('span', { class: 'hint' }, 'A free key from nvd.nist.gov makes the first downloads about 8× faster.')),
          s.nvdKeySet ? h('div', null, h('button', { class: 'danger small', onclick: e => { clearNvd = true; e.target.disabled = true; nvd.placeholder = 'Key will be removed on save'; } }, 'Remove saved key')) : null,
          h('div', { class: s.cve.lastError ? 'notice warn' : 'notice' }, h('b', null, 'Database: '), `${s.cve.products} product${s.cve.products === 1 ? '' : 's'} cached`, s.cve.queue ? ` · ${s.cve.queue} downloading` : '', !isZero(s.cve.lastOk) ? ' · last update ' + fmtAgo(s.cve.lastOk) : '',
            s.cve.lastError ? h('div', null, 'Last error: ' + s.cve.lastError) : null))))),
    h('div', { class: 'row', style: { marginTop: '20px' } }, actionButton('Save settings', save, 'primary')));
  // A side rail with search, one topic at a time. Searching looks through every topic at once.
  {
    const grid = host.firstChild, by = {};
    grid.querySelectorAll('.panel').forEach(p => { const t = p.querySelector('h3'); if (t) by[t.textContent] = p; });
    by['Google sign-in'] = googlePanel();
    by['Theme'] = appearancePanel();
    if (S.role !== 'viewer') { by['Brand colour'] = brandPanel(); by['Maker logos'] = makerLogosPanel(); }
    by['Patch window'] = patchWindowPanel();
    by['Phone notifications'] = pushPanel();
    by['Shorter route'] = shortRoutePanel(); by['Quiet hours'] = quietPanel(); by['Outside alarm'] = outsideAlarmPanel(); by['Backup copies'] = backupCopyPanel();
    by['Chat encryption'] = chatKeyPanel();
    const groups = [['look', 'Look', 'Theme, density, brand colour', ['Theme', 'Brand colour', 'Maker logos']],
      ['updates', 'Updates', 'Versions and patching', ['Updates', 'Patch window']],
      ['alerts', 'Alerts', 'Rules, quiet hours, phone, Telegram, e-mail', ['Alert rules', 'Thresholds', 'Quiet hours', 'Phone notifications', 'Telegram notifications', 'E-mail notifications']],
      ['chat', 'Support chat', 'End-to-end encryption', ['Chat encryption']],
      ['scanning', 'Scanning', 'Vulnerability database', ['Vulnerability scanning']],
      ['signin', 'Sign-in', 'Google', ['Google sign-in']],
      ['remote', 'Remote screen', 'A shorter route for a faster picture', ['Shorter route']],
      ['backups', 'Backups and health', 'Restore points, copies, outside alarm', ['Backups and health', 'Backup copies', 'Outside alarm']]];
    let cur = store.get('settab', 'look'); if (!groups.some(g => g[0] === cur)) cur = 'look';
    const saveRow = host.lastChild, panes = {}, links = {};
    const q = h('input', { type: 'search', placeholder: 'Search settings', 'aria-label': 'Search settings', class: 'setsearch' });
    const rail = h('nav', { class: 'setnav', 'aria-label': 'Settings sections' }, q);
    const empty = h('div', { class: 'muted hidden', style: { padding: '24px 0' } }, 'Nothing in Settings matches that.');
    const noSave = k => k === 'backups' || k === 'signin' || k === 'look' || k === 'remote' || k === 'chat';
    const show = k => {
      cur = k; store.set('settab', k); q.value = '';
      groups.forEach(([id]) => { panes[id].classList.toggle('hidden', id !== k); panes[id].querySelectorAll('.panel').forEach(p => p.classList.remove('hidden')); links[id].classList.toggle('active', id === k); });
      empty.classList.add('hidden'); saveRow.classList.toggle('hidden', noSave(k));
    };
    const search = () => {
      const t = q.value.trim().toLowerCase(); if (!t) { show(cur); return; }
      let any = false, needSave = false;
      groups.forEach(([id, label]) => {
        let hit = label.toLowerCase().includes(t);
        panes[id].querySelectorAll('.panel').forEach(p => { const m = hit || p.textContent.toLowerCase().includes(t); p.classList.toggle('hidden', !m); if (m) { hit = true; if (!noSave(id)) needSave = true; } });
        panes[id].classList.toggle('hidden', !hit); links[id].classList.remove('active'); if (hit) any = true;
      });
      empty.classList.toggle('hidden', any); saveRow.classList.toggle('hidden', !needSave);
    };
    q.addEventListener('input', search);
    groups.forEach(([id, label, sub, titles]) => {
      panes[id] = h('section', { class: 'setpane stack' }, h('h2', { class: 'setgroup' }, label), titles.map(t => by[t]).filter(Boolean));
      links[id] = h('a', { role: 'tab', tabindex: 0, onclick: () => show(id), onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); show(id); } } }, h('b', null, label), h('span', null, sub));
      rail.append(links[id]);
    });
    clear(host).append(h('div', { class: 'setlayout' }, rail, h('div', { class: 'setmain' }, ...groups.map(g => panes[g[0]]), empty, saveRow)));
    show(cur);
  }
}

// ---------- my account ----------
route(/^\/account$/, viewAccount);
async function viewAccount() {
  shell('account', [pageHead('My account', 'Sign-in details for this console'), h('div', { class: 'grid two', id: 'acct' })]);
  const nu = h('input', { type: 'text', autocomplete: 'username', value: S.user || '', maxlength: '40' }), pw1 = h('input', { type: 'password', autocomplete: 'current-password' });
  const cur = h('input', { type: 'password', autocomplete: 'current-password' }), n1 = h('input', { type: 'password', autocomplete: 'new-password' }), n2 = h('input', { type: 'password', autocomplete: 'new-password' });
  setTimeout(drawTotp, 0);
  clear($('#acct')).append(
    h('div', { class: 'stack' },
      profilePanel(),
      panel('Username', 'The name you sign in with', null, h('div', { class: 'stack' },
        h('label', { class: 'field' }, h('span', null, 'Username'), nu),
        h('label', { class: 'field' }, h('span', null, 'Current password'), pw1),
        h('div', null, actionButton('Change username', async () => {
          const r = await api('POST', '/api/account/username', { newUser: nu.value, password: pw1.value });
          S.user = r.user; pw1.value = ''; toast('Username changed. Use it next time you sign in.', 'ok'); viewAccount();
        }, 'primary')))),
      panel('Password', 'At least 12 characters. Other sessions are signed out.', null, h('div', { class: 'stack' },
        h('label', { class: 'field' }, h('span', null, 'Current password'), cur),
        h('label', { class: 'field' }, h('span', null, 'New password'), n1),
        h('label', { class: 'field' }, h('span', null, 'Repeat new password'), n2),
        h('div', null, actionButton('Change password', async () => {
          if (n1.value !== n2.value) throw new Error('The new passwords do not match.');
          await api('POST', '/api/account/password', { current: cur.value, new: n1.value });
          cur.value = n1.value = n2.value = ''; toast('Password changed.', 'ok');
        }, 'primary'))))),
    h('div', { class: 'stack' },
      panel('Two-step verification', 'Authenticator app', null, h('div', { class: 'stack' }, h('div', { id: 'totp-box' }, h('span', { class: 'spinner' })))),
      passkeyPanel(),
      S.role !== 'viewer' && S.user ? usersPanel() : null,
      panel('Session', null, null, h('div', { class: 'row spread' }, h('span', null, 'Signed in as ', h('b', null, S.user)), h('button', { onclick: logout }, 'Sign out')))));
}

async function drawTotp() {
  const box = $('#totp-box');
  if (!box) return;
  const me = await api('GET', '/api/me');
  const pw = h('input', { type: 'password', autocomplete: 'current-password', placeholder: 'Current password' });
  const setup = h('div', { class: 'stack' });
  const code2 = h('input', { type: 'text', inputMode: 'numeric', autocomplete: 'one-time-code', oninput: e => { e.target.value = e.target.value.replace(/\D/g, '').slice(0, 6); }, placeholder: 'Current 6-digit code', style: { width: '12em' } });
  const startBtn = actionButton(me.totp ? 'Replace authenticator…' : 'Turn on two-step verification', async () => {
    const r = await api('POST', '/api/account/2fa/begin', { password: pw.value, code: code2.value });
    const code = h('input', { type: 'text', inputMode: 'numeric', autocomplete: 'one-time-code', oninput: e => { e.target.value = e.target.value.replace(/\D/g, '').slice(0, 6); }, placeholder: '6-digit code', style: { width: '10em' } });
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', `-3 -3 ${r.qr.size + 6} ${r.qr.size + 6}`); svg.setAttribute('class', 'qr'); svg.setAttribute('shape-rendering', 'crispEdges');
    const bg = document.createElementNS('http://www.w3.org/2000/svg', 'rect'); bg.setAttribute('x', -3); bg.setAttribute('y', -3); bg.setAttribute('width', r.qr.size + 6); bg.setAttribute('height', r.qr.size + 6); bg.setAttribute('fill', '#fff');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path'); path.setAttribute('d', r.qr.d); path.setAttribute('fill', '#000');
    svg.append(bg, path);
    clear(setup).append(h('div', { class: 'row', style: { alignItems: 'flex-start', gap: '20px' } }, svg,
      h('div', { class: 'stack', style: { flex: 1 } },
        h('p', { class: 'muted' }, '1. Scan this code with Google Authenticator, Microsoft Authenticator, Authy or 1Password.'),
        h('p', { class: 'muted small-text' }, 'Using a password manager (1Password, Bitwarden, Proton Pass, Apple Passwords)? Save this key as the one-time password for Helm: ', h('code', null, r.secret.replace(/(.{4})/g, '$1 ').trim())),
        h('div', { class: 'row' }, copyButton(() => r.secret, 'Copy key'), copyButton(() => r.uri, 'Copy setup link'), h('a', { class: 'btn small', href: r.uri }, 'Open in authenticator app')),
        h('p', { class: 'muted' }, '2. Type the 6-digit code it shows to finish.'), code,
        actionButton('Confirm and activate', async () => { await api('POST', '/api/account/2fa/confirm', { code: code.value }); toast('Authenticator activated. Other sessions were signed out.', 'ok'); drawTotp(); }, 'primary'))));
  }, 'primary');
  clear(box).append(h('div', { class: 'stack' },
    h('div', { class: 'row' }, h('span', { class: 'chip ' + (me.totp ? 'ok' : 'warn') }, me.totp ? 'On' : 'Off'),
      h('span', { class: 'muted' }, me.totp ? 'Sign-in and sensitive changes need a code from your authenticator.' : 'Anyone with your password can sign in. Turn this on.')),
    h('label', { class: 'field' }, h('span', null, 'Your password (needed to change this)'), pw),
    me.totp ? h('label', { class: 'field' }, h('span', null, 'Current authenticator code (needed to replace or turn off)'), code2) : null,
    h('div', { class: 'row' }, startBtn,
      me.totp ? actionButton('Turn off', async () => {
        if (!await confirmDialog('Turn off two-step verification? Your password alone will then be enough to sign in. This is not recommended.', 'Turn off', true)) return;
        await api('POST', '/api/account/2fa/disable', { password: pw.value, code: code2.value }); toast('Two-step verification is off.', 'ok'); drawTotp();
      }, 'danger') : null),
    setup));
}



// ---------- console users (owner manages; everyone can see the panel only if they are the owner) ----------
function profilePanel() {
  const fn = h('input', { type: 'text', value: S.fullName || '', maxlength: '80', autocomplete: 'name', placeholder: 'e.g. Aaron Debono' });
  const em = h('input', { type: 'email', value: S.email || '', autocomplete: 'email', placeholder: 'you@example.com' });
  const ti = h('input', { type: 'text', value: S.title || '', maxlength: '60', autocomplete: 'organization-title', placeholder: 'e.g. IT manager' });
  return panel('Profile', 'How you appear in the console', null, h('div', { class: 'stack' },
    h('label', { class: 'field' }, h('span', null, 'Full name'), fn), h('label', { class: 'field' }, h('span', null, 'Email'), em), h('label', { class: 'field' }, h('span', null, 'Job title'), ti),
    h('div', null, actionButton('Save profile', async () => {
      const r = await api('PUT', '/api/account/profile', { fullName: fn.value, email: em.value, title: ti.value });
      S.fullName = r.fullName; S.email = r.email; S.title = r.title; toast('Profile saved', 'ok'); const m = $('.usermenu'); if (m) m.replaceWith(userMenu());
    }, 'primary'))));
}

function usersPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const pan = panel('Console users', 'Admins can change anything. Viewers can look but not change.', null, box);
  const keyCard = u => {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', `-3 -3 ${u.qr.size + 6} ${u.qr.size + 6}`); svg.setAttribute('class', 'qr'); svg.setAttribute('shape-rendering', 'crispEdges');
    const bg = document.createElementNS('http://www.w3.org/2000/svg', 'rect'); bg.setAttribute('x', -3); bg.setAttribute('y', -3); bg.setAttribute('width', u.qr.size + 6); bg.setAttribute('height', u.qr.size + 6); bg.setAttribute('fill', '#fff');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path'); path.setAttribute('d', u.qr.d); path.setAttribute('fill', '#000');
    svg.append(bg, path);
    return h('div', { class: 'row', style: { alignItems: 'flex-start', gap: '20px', padding: '12px', border: '1px solid var(--line2)' } }, svg,
      h('div', { class: 'stack', style: { flex: 1 } }, h('b', null, 'Give ' + u.user + ' their authenticator key now. It is shown once.'),
        h('code', null, u.secret.replace(/(.{4})/g, '$1 ').trim()),
        h('div', { class: 'row' }, copyButton(() => u.secret, 'Copy key'), copyButton(() => u.uri, 'Copy setup link'))));
  };
  const load = async (card) => {
    let r;
    try { r = await api('GET', '/api/users'); } catch (e) { pan.remove(); return; }
    if (!r.canManage) { clear(box).append(h('div', { class: 'muted' }, 'Only the owner can add or remove users.'), ...r.users.map(u => h('div', null, u.user + ' · ' + u.role))); return; }
    const nu = h('input', { type: 'text', placeholder: 'Username', autocomplete: 'off' }), nfn = h('input', { type: 'text', placeholder: 'Full name', autocomplete: 'off' }), nem = h('input', { type: 'email', placeholder: 'Email', autocomplete: 'off' });
    const np = h('input', { type: 'password', placeholder: 'Starting password', autocomplete: 'new-password' });
    const nr = h('select', { 'aria-label': 'Role' }, h('option', { value: 'admin' }, 'Admin'), h('option', { value: 'viewer' }, 'Viewer (read only)'));
    const shown = h('div');
    const rows = r.users.map(u => h('tr', null, h('td', null, h('b', null, u.fullName || u.user), u.fullName ? h('span', { class: 'muted' }, ' · ' + u.user) : null, u.owner ? h('span', { class: 'badge', style: { marginLeft: '6px' } }, 'owner') : null, u.email || u.title ? h('div', { class: 'muted small-text' }, [u.title, u.email].filter(Boolean).join(' · ')) : null),
      h('td', null, u.role), h('td', null, u.totp ? 'on' : 'off'),
      h('td', { class: 'right' }, u.owner ? '' : h('span', { class: 'row' },
        actionButton('Reset sign-in', async () => {
          const pw = prompt('New temporary password for ' + u.user + ' (12+ characters):');
          if (!pw) return;
          const k = await api('POST', '/api/users/reset', { user: u.user, password: pw });
          load(keyCard(k));
        }),
        actionButton('Remove', async () => {
          if (!await confirmDialog('Remove ' + u.user + '? They are signed out immediately.', 'Remove', true)) return;
          await api('POST', '/api/users/remove', { user: u.user }); toast('User removed.', 'ok'); load();
        }, 'danger')))));
    clear(box).append(table(['User', 'Access', 'Authenticator', ''].map(x => ({ label: x })), rows),
      h('div', { class: 'row' }, nfn, nem, nu, np, nr, actionButton('Add user', async () => {
        const k = await api('POST', '/api/users', { user: nu.value, password: np.value, role: nr.value, fullName: nfn.value, email: nem.value });
        nu.value = np.value = nfn.value = nem.value = ''; load(keyCard(k));
      }, 'primary')), shown);
    if (card) shown.append(card);
  };
  load();
  return pan;
}


// ---------- network scan and remote install ----------
route(/^\/network$/, viewNetwork);
async function viewNetwork() {
  const out = h('div', { class: 'panel flush' }, h('div', { class: 'muted', style: { padding: '16px 18px' } }, 'Pick where to scan from, then scan. Helm lists the devices that answer and which ones already run Helm.'));
  const bar = h('div', { class: 'row' }, h('span', { class: 'spinner' }));
  shell('network', [pageHead('Network', 'Find PCs on a network and put Helm on them'), h('div', { class: 'panel' }, bar), out]);
  let info;
  try { info = await api('GET', '/api/network/sources'); } catch (e) { clear(bar).append('Could not load: ' + e.message); return; }
  const src = h('select', null, info.sources.map(s => h('option', { value: s.id }, s.server ? s.name : s.name + ' (a PC on that network)')));
  const cidr = h('select');
  const fill = () => { const s = info.sources.find(x => x.id === src.value); clear(cidr).append((s ? s.cidrs : []).map(c => h('option', { value: c }, c))); };
  src.addEventListener('change', fill); fill();
  const windows = () => info.sources.filter(s => !s.server && s.os === 'windows');
  const drawHosts = res => {
    clear(out);
    if (!res.hosts.length) { out.append(h('div', { class: 'muted', style: { padding: '16px 18px' } }, 'Nothing answered on ' + res.cidr + '.')); return; }
    const rows = res.hosts.map(x => {
      const kind = { windows: 'Windows PC', linux: 'Linux or Mac', other: 'Other device' }[x.kind];
      const status = x.managed ? h('a', { href: '#/devices/' + x.managed }, 'Managed · ' + (x.managedName || '')) : h('span', { class: 'muted' }, 'Not managed');
      let act = '';
      if (!x.managed && x.kind === 'windows') act = h('button', { class: 'small', onclick: () => installDialog(x) }, 'Install Helm…');
      else if (!x.managed && x.kind === 'linux') act = h('span', { class: 'muted small-text' }, 'Install from Download agent');
      return h('tr', null, h('td', { class: 'mono' }, x.ip), h('td', null, x.name || ''), h('td', { class: 'mono' }, x.mac || ''), h('td', null, kind), h('td', { class: 'mono muted' }, (x.ports || []).join(' ')), h('td', null, status), h('td', { class: 'right' }, act));
    });
    out.append(h('div', { class: 'muted', style: { padding: '10px 18px' } }, res.hosts.length + ' devices on ' + res.cidr + ' · ' + fmtTime(res.at)),
      table(['Address', 'Name', 'MAC', 'Looks like', 'Open ports', 'Status', ''].map(x => ({ label: x })), rows));
  };
  const installDialog = async x => {
    const wins = windows();
    if (!wins.length) { toast('No online Windows PC with Helm is on that network to run the install.', 'bad'); return; }
    const user = h('input', { type: 'text', placeholder: 'Administrator account of that PC', autocomplete: 'off' });
    const pw = h('input', { type: 'password', placeholder: 'Its password', autocomplete: 'off' });
    const relay = h('select', null, wins.map(s => h('option', { value: s.id }, s.name)));
    const body = h('div', { class: 'stack' },
      h('p', null, 'Install Helm on ', h('b', null, x.ip + (x.name ? ' (' + x.name + ')' : '')), '. The account and password are used once and are not saved.'),
      h('label', { class: 'field' }, h('span', null, 'Do the install from'), relay), h('label', { class: 'field' }, h('span', null, 'User'), user), h('label', { class: 'field' }, h('span', null, 'Password'), pw),
      x.winrm ? null : h('p', { class: 'muted small-text' }, 'This PC does not accept remote PowerShell yet (port 5985 is closed). On it, run once in an administrator PowerShell: Enable-PSRemoting -Force'),
      h('p', { class: 'muted small-text' }, 'The new PC appears under Devices waiting for your approval.'));
    const ok = await modal('Install Helm', body, [{ label: 'Cancel', value: false }, { label: 'Install', value: true, cls: 'primary' }]);
    if (!ok) return;
    try {
      const r = await api('POST', '/api/network/install', { host: x.ip, user: user.value, password: pw.value, relay: relay.value });
      toast('Installing. Watch progress on the Activity page.', 'ok');
      location.hash = '#/activity';
    } catch (e) { toast(e.message, 'bad'); }
  };
  const go = actionButton('Scan', async () => {
    clear(out).append(h('div', { style: { padding: '16px 18px' } }, h('span', { class: 'spinner' }), ' Scanning ' + cidr.value + '. This takes up to a minute.'));
    try { drawHosts(await api('POST', '/api/network/scan', { source: src.value, cidr: cidr.value })); }
    catch (e) { clear(out).append(h('div', { style: { padding: '16px 18px' } }, 'Scan failed: ' + e.message)); }
  }, 'primary');
  clear(bar).append(h('label', null, 'Scan from ', src), h('label', null, 'Network ', cidr), go);
  if (!info.sources.length) clear(bar).append(h('span', { class: 'muted' }, 'No online PC or server network to scan from.'));
  if (info.last) drawHosts(info.last);
}

// Like winver: the logo, the product name and the exact version this server is running.
// The change log of one release: the console's own entry when it has one, otherwise the notes GitHub holds.
function relBody(x) {
  const e = typeof CHANGELOG !== 'undefined' && CHANGELOG.find(c => c.v === x.version);
  if (e) return changeBlock(e, 'h4');
  const notes = (x.notes || '').replace(/\*\*Full Changelog\*\*:.*$/m, '').trim();
  return h('pre', { class: 'relnotes' }, notes || 'No release log was written for this version.');
}

// Phone notifications: this browser or the installed app asks for alerts, delivered with the screen off.
function pushPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const u8 = (b) => { const p = '='.repeat((4 - b.length % 4) % 4), r = atob((b + p).replace(/-/g, '+').replace(/_/g, '/')); return Uint8Array.from(r, c => c.charCodeAt(0)); };
  const ios = /iPhone|iPad|iPod/.test(navigator.userAgent), standalone = window.matchMedia('(display-mode: standalone)').matches || navigator.standalone;
  const label = () => (ios ? 'iPhone' : /Android/.test(navigator.userAgent) ? 'Android phone' : 'Browser') + ' · ' + new Date().toLocaleDateString();
  const draw = async () => {
    const supported = 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;
    if (!supported) {
      clear(box).append(h('div', { class: 'notice warn' }, ios && !standalone ? 'On an iPhone or iPad, add Helm to the Home Screen first (Share, then Add to Home Screen), open it from there, and come back to this page.' : 'This browser cannot receive notifications. Use a current Chrome, Edge, Firefox or Safari, over https.'));
      return;
    }
    let reg, sub = null, st = { devices: 0, here: false };
    try { reg = await navigator.serviceWorker.ready; sub = await reg.pushManager.getSubscription(); st = await api('GET', '/api/push/status' + (sub ? '?endpoint=' + encodeURIComponent(sub.endpoint) : '')); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const denied = Notification.permission === 'denied', on = !!sub && st.here;
    clear(box).append(
      h('div', { class: 'updsetrow', style: { borderTop: 0, paddingTop: 0 } },
        h('div', null, h('b', null, on ? 'Notifications are on for this device' : 'Notifications are off for this device'),
          h('div', { class: 'muted small-text' }, denied ? 'The browser has blocked notifications for this site. Allow them in the site settings, then try again.' : 'New alerts appear on the lock screen, the same ones Telegram and e-mail get. ' + (st.devices ? st.devices + ' device' + (st.devices === 1 ? '' : 's') + ' of yours receive them.' : ''))),
        on ? null : actionButton('Turn on', async () => {
          const perm = await Notification.requestPermission();
          if (perm !== 'granted') throw new Error('Notifications were not allowed.');
          const key = (await api('GET', '/api/push/key')).key;
          const s2 = sub || await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: u8(key) });
          const j = s2.toJSON();
          await api('POST', '/api/push/subscribe', { endpoint: j.endpoint, p256dh: j.keys.p256dh, auth: j.keys.auth, label: label() });
          toast('Notifications are on for this device.', 'ok'); draw();
        }, 'primary')),
      on ? h('div', { class: 'row' },
        actionButton('Send a test', async () => { const r = await api('POST', '/api/push/test', {}); toast('Test sent to ' + r.sent + ' device' + (r.sent === 1 ? '' : 's') + '.', 'ok'); }),
        actionButton('Turn off', async () => { await api('POST', '/api/push/unsubscribe', { endpoint: sub.endpoint }); try { await sub.unsubscribe(); } catch (e) { /* already gone */ } toast('Notifications are off for this device.', 'ok'); draw(); }, 'danger')) : null,
      ios && !standalone ? h('div', { class: 'notice' }, 'On an iPhone or iPad, notifications only work from the app on the Home Screen (Share, then Add to Home Screen).') : null);
  };
  draw();
  return panel('Phone notifications', 'Alerts on your phone, even with the screen off', null, box);
}

// Logos you upload for PC makers and systems. Helm does not ship any: use the files the makers publish for this.
function makerLogosPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  (async () => {
    let logos = {}, devs = [];
    try { [logos, devs] = await Promise.all([api('GET', '/api/maker-logos'), getDevices()]); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    S.makerLogos = logos;
    const keys = new Set(['windows', 'macos', 'linux']);
    const label = k => ({ windows: 'Windows', linux: 'Linux', macos: 'macOS' })[k] || k.replace(/\b\w/g, c => c.toUpperCase());
    const draw = () => {
      clear(box).append(h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Helm does not include any company logos. Upload the official PNG for each system (up to 64 KB, transparent background works best) and it replaces the drawing for those PCs.'),
        table(['System', 'Logo', ''].map(x => ({ label: x })), [...keys].sort().map(k => {
          const file = h('input', { type: 'file', accept: 'image/png', class: 'hidden' });
          const set = async data => { await api('PUT', '/api/maker-logos', { key: k, logo: data }); if (data) logos[k] = data; else delete logos[k]; S.makerLogos = logos; draw(); };
          file.addEventListener('change', () => { const f = file.files[0]; if (!f) return; if (f.type !== 'image/png' || f.size > 64 * 1024) { toast('Use a PNG of at most 64 KB', 'bad'); return; } const rd = new FileReader(); rd.onload = () => set(String(rd.result)).catch(e => toast(e.message, 'bad')); rd.readAsDataURL(f); });
          return h('tr', null, h('td', null, label(k)), h('td', null, logos[k] ? h('img', { src: logos[k], alt: '', style: { height: '28px', maxWidth: '90px', objectFit: 'contain' } }) : h('span', { class: 'muted' }, 'none')),
            h('td', null, h('div', { class: 'row' }, h('button', { type: 'button', onclick: () => file.click() }, logos[k] ? 'Replace' : 'Upload'), file, logos[k] ? h('button', { type: 'button', class: 'danger', onclick: () => set('').catch(e => toast(e.message, 'bad')) }, 'Remove') : null)));
        }), {}));
    };
    draw();
  })();
  return panel('Maker logos', 'Show a system logo on its PCs', null, box);
}
