'use strict';
/* Helm console: the app store. A catalogue of common apps with their real logos, live search of winget and Homebrew,
   and install or removal on any PCs now or at a chosen time. (Loaded after ops.js; drawn by the Software page.) */

const STORE = { apps: null, cart: new Map(), cat: 'All', os: 'all', q: '', found: null };

const logoUrl = host => '/api/apps/logo/' + encodeURIComponent(host);
function letterTile(name) {
  let hue = 0; for (const c of name) hue = (hue * 31 + c.charCodeAt(0)) % 360;
  return h('span', { class: 'stletter', style: { background: `hsl(${hue} 42% 38%)` } }, (name.match(/[A-Za-z0-9]/) || ['?'])[0].toUpperCase());
}
// The real logo when the server could fetch one, otherwise a coloured letter.
function appLogo(name, host, size) {
  const box = h('span', { class: 'stlogo' + (size ? ' ' + size : '') });
  if (!host) { box.append(letterTile(name)); return box; }
  const img = h('img', { src: logoUrl(host), alt: '', loading: 'lazy', decoding: 'async' });
  img.addEventListener('error', () => { img.replaceWith(letterTile(name)); });
  box.append(img);
  return box;
}
const itemOf = a => ({ key: a.id, name: a.name, logo: a.logo, winget: a.winget || '', brew: a.brew || '' });
const osNote = a => a.winget && a.brew ? 'Windows · Mac' : a.winget ? 'Windows only' : 'Mac only';

async function drawStore(host, my) {
  if (!STORE.apps) STORE.apps = await api('GET', '/api/apps/catalogue');
  if (my !== routeToken) return;
  const cats = ['All', ...[...new Set(STORE.apps.map(a => a.cat))]];
  const grid = h('div', { class: 'stgrid' });
  const catRow = h('div', { class: 'stcats' });
  const found = h('div');
  const bar = h('div', { class: 'stbar hidden' });
  const jobsBox = h('div');

  const toggleItem = it => { STORE.cart.has(it.key) ? STORE.cart.delete(it.key) : STORE.cart.set(it.key, it); paintCart(); drawGrid(); drawFound(); };
  const tile = a => {
    const on = STORE.cart.has(a.id);
    return h('button', { class: 'sttile' + (on ? ' on' : ''), type: 'button', 'aria-pressed': on ? 'true' : 'false', onclick: () => toggleItem(itemOf(a)) },
      appLogo(a.name, a.logo),
      h('span', { class: 'sttext' }, h('b', null, a.name), h('span', { class: 'stdesc' }, a.desc), h('span', { class: 'stos' }, osNote(a))),
      h('span', { class: 'stcheck', 'aria-hidden': 'true' }, on ? '✓' : ''));
  };
  const drawGrid = () => {
    const q = STORE.q.toLowerCase();
    const list = STORE.apps.filter(a => (STORE.cat === 'All' || a.cat === STORE.cat) && (!q || (a.name + ' ' + a.desc + ' ' + a.cat).toLowerCase().includes(q))
      && (STORE.os === 'all' || (STORE.os === 'windows' ? a.winget : a.brew)));
    clear(grid).append(...(list.length ? list.map(tile) : [h('div', { class: 'stnone' }, q ? 'Nothing in the catalogue matches "' + STORE.q + '". Use "Search everything" below to look in winget and Homebrew.' : 'Nothing here for that filter.')]));
  };
  const drawCats = () => {
    clear(catRow).append(...cats.map(c => h('button', { class: 'pill' + (STORE.cat === c ? ' on' : ''), type: 'button', onclick: () => { STORE.cat = c; drawCats(); drawGrid(); } }, c)));
  };
  const paintCart = () => {
    const n = STORE.cart.size;
    bar.classList.toggle('hidden', !n);
    if (!n) return;
    const items = [...STORE.cart.values()];
    clear(bar).append(h('div', { class: 'stlogos' }, items.slice(0, 4).map(it => appLogo(it.name, it.logo, 'sm')), items.length > 4 ? h('span', { class: 'stmore' }, '+' + (items.length - 4)) : null),
      h('span', { class: 'stcount' }, h('b', null, plural(n, 'app')), ' selected'),
      h('span', { class: 'spacer' }),
      h('button', { type: 'button', onclick: () => { STORE.cart.clear(); paintCart(); drawGrid(); drawFound(); } }, 'Clear'),
      actionButton('Remove from PCs…', () => pushDialog('uninstall', paintJobs), ''),
      actionButton('Install on PCs…', () => pushDialog('install', paintJobs), 'primary'));
  };

  // live search of the package managers
  const searchNow = async () => {
    const q = STORE.q.trim();
    if (q.length < 2) { toast('Type at least 2 letters first', 'bad'); return; }
    clear(found).append(h('div', { class: 'panel' }, h('span', { class: 'spinner' }), ' Searching winget and Homebrew…'));
    const ask = async os => { try { return Object.assign({ os }, await api('GET', '/api/apps/search?os=' + os + '&q=' + encodeURIComponent(q))); } catch (e) { return { os, error: e.message, hits: [] }; } };
    const [w, m] = await Promise.all([ask('windows'), ask('darwin')]);
    if (my !== routeToken) return;
    STORE.found = { q, w, m };
    drawFound();
  };
  const drawFound = () => {
    const f = STORE.found;
    if (!f) { clear(found); return; }
    const sect = (r, label, key) => {
      const rows = (r.hits || []).map(x => {
        const k = key + ':' + x.id, on = STORE.cart.has(k);
        const it = { key: k, name: x.name, logo: '', winget: key === 'w' ? x.id : '', brew: key === 'm' ? x.id : '' };
        return h('div', { class: 'stfound' + (on ? ' on' : '') }, appLogo(x.name, '', 'sm'), h('span', { class: 'sttext' }, h('b', null, x.name), h('span', { class: 'stdesc mono' }, x.id + (x.version ? '  ·  ' + x.version : ''))),
          h('button', { type: 'button', class: 'small' + (on ? '' : ' primary'), onclick: () => toggleItem(it) }, on ? 'Selected' : 'Select'));
      });
      return h('div', { class: 'stfsect' }, h('h4', null, label),
        r.error ? h('div', { class: 'muted small-text' }, r.error) : rows.length ? rows : h('div', { class: 'muted small-text' }, 'No results.'),
        r.via ? h('div', { class: 'muted small-text' }, 'Searched through ' + r.via) : null);
    };
    clear(found).append(h('div', { class: 'panel' }, h('div', { class: 'phead' }, h('h3', null, 'Results for "' + f.q + '"'), h('span', { class: 'sub' }, 'Anything in winget or Homebrew can be installed')),
      h('div', { class: 'stfcols' }, sect(f.w, 'Windows (winget)', 'w'), sect(f.m, 'Mac (Homebrew)', 'm'))));
  };

  const paintJobs = async () => {
    let jobs = []; try { jobs = await api('GET', '/api/apps/jobs'); } catch (e) { /* none */ }
    if (my !== routeToken) return;
    clear(jobsBox).append(...jobs.map(j => h('div', { class: 'notice info stjob' },
      h('span', null, h('b', null, (j.action === 'install' ? 'Install ' : 'Remove ') + j.items.map(i => i.name).join(', ')), ' on ' + describeTarget(j.target) + ' at ' + fmtShort(j.at)),
      actionButton('Cancel', async () => { await api('DELETE', '/api/apps/jobs/' + j.id); toast('Cancelled', 'ok'); paintJobs(); }, 'small'))));
  };

  const search = h('input', { type: 'search', placeholder: 'Search apps, e.g. Zoom, 7-Zip, VLC', 'aria-label': 'Search apps', value: STORE.q, class: 'stsearch' });
  search.addEventListener('input', () => { STORE.q = search.value; drawGrid(); });
  search.addEventListener('keydown', e => { if (e.key === 'Enter') searchNow(); });
  clear(host).append(
    h('div', { class: 'stwrap' },
      jobsBox,
      h('div', { class: 'sttop' }, h('div', { class: 'stsearchbox' }, icon('search'), search, h('button', { type: 'button', onclick: searchNow }, 'Search everything')),
        segmented([['all', 'All systems'], ['windows', 'Windows'], ['mac', 'Mac']], STORE.os, v => { STORE.os = v; drawGrid(); })),
      catRow, grid, found,
      h('p', { class: 'muted small-text' }, 'Windows apps install with winget, silently, as SYSTEM. Mac apps install with Homebrew and cannot install anything that asks for an admin password. Offline PCs are skipped; install again when they are back.')));
  // the selection bar lives on the page itself, not inside the animated content, so it stays pinned to the screen
  document.body.append(bar);
  onLeave(() => bar.remove());
  drawCats(); drawGrid(); paintCart(); drawFound(); paintJobs();
}

async function pushDialog(action, after) {
  const items = [...STORE.cart.values()];
  const devs = await getDevices();
  const picker = targetPicker(devs);
  const verb = action === 'install' ? 'Install' : 'Remove';
  let when = 'now';
  const dt = h('input', { type: 'datetime-local', class: 'hidden' });
  const soon = new Date(Date.now() + 3600e3); soon.setMinutes(0, 0, 0);
  const pad = n => String(n).padStart(2, '0');
  dt.value = `${soon.getFullYear()}-${pad(soon.getMonth() + 1)}-${pad(soon.getDate())}T${pad(soon.getHours())}:00`;
  const whenSeg = segmented([['now', 'Now'], ['later', 'At a set time']], 'now', v => { when = v; dt.classList.toggle('hidden', v !== 'later'); });
  const form = h('div', { class: 'stack' },
    h('div', { class: 'stlist' }, items.map(it => h('div', { class: 'stlrow' }, appLogo(it.name, it.logo, 'sm'), h('b', null, it.name), h('span', { class: 'muted small-text' }, it.winget && it.brew ? 'Windows · Mac' : it.winget ? 'Windows only' : 'Mac only')))),
    h('div', { class: 'field' }, h('span', null, verb + ' on'), picker.el),
    h('div', { class: 'field' }, h('span', null, 'When'), whenSeg, dt),
    h('div', { class: 'notice ' + (action === 'install' ? 'info' : 'warn') }, action === 'install'
      ? 'Installs run silently with no prompts. Apps install one after another on each PC. A PC that is off at the start time is skipped.'
      : 'Removing an app deletes it from every selected PC. Files the app created are normally kept.'));
  const ok = await modal(verb + ' ' + (items.length === 1 ? items[0].name : plural(items.length, 'app')), form, [{ label: 'Cancel', value: false }, { label: verb, value: true, cls: action === 'install' ? 'primary' : 'danger' }], { wide: true });
  if (!ok) return;
  if (!picker.valid()) { toast('Choose at least one PC', 'bad'); return; }
  const body = { items: items.map(i => ({ name: i.name, winget: i.winget, brew: i.brew })), action, target: picker.get() };
  if (when === 'later') {
    const t = new Date(dt.value);
    if (isNaN(t) || t < new Date(Date.now() + 60e3)) { toast('Pick a time at least a minute from now', 'bad'); return; }
    body.at = t.toISOString();
  }
  try {
    const r = await api('POST', '/api/apps/push', body);
    STORE.cart.clear();
    if (r.scheduled) toast('Scheduled for ' + fmtShort(r.scheduled.at), 'ok');
    else if (r.runs.length === 1) await showRun(r.runs[0], verb);
    else { toast(verb + ' started on ' + plural(r.runs.length, 'run') + '. Follow them under Automation > Run history.', 'ok'); location.hash = '#/automation/runs'; }
    if (r.left && r.left.length) toast('Left out: ' + r.left.join('; '));
    viewSoftware('store');
  } catch (e) { toast(e.message, 'bad'); }
}
