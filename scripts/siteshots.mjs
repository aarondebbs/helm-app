// Takes the pictures of the website's Home and Features pages, sharp enough for high-resolution screens and of the README (site/img and docs/img, *.webp).
// The console is the real one; the PCs in it are an invented example fleet (EXAMPLE below), and the site says so.
//   1. HELM_PREVIEW=600 go test ./internal/e2e -run TestPreviewConsole &     (writes /tmp/preview.txt)
//   2. node scripts/siteshots.mjs                                            (needs Playwright and ffmpeg)
import { createRequire } from 'node:module'; import { execFileSync } from 'node:child_process'; import fs from 'node:fs'; import path from 'node:path';
const { chromium, devices } = createRequire(import.meta.url)('playwright');
const OUT = path.join(path.dirname(path.dirname(new URL(import.meta.url).pathname)), 'site', 'img');
const [url, cookie] = fs.readFileSync('/tmp/preview.txt', 'utf8').trim().split('\n'), [cn, cv] = cookie.split('=');
const GB = 1 << 30, DAY = 86400e3, now = Date.now();
//          name             group           os        chassis    cpu mem ram disk% score online user
const EXAMPLE = [
  ['ACCOUNTS-02',    'Front office', 'windows', 'desktop', 12, 46, 16, 41, 96, 1, 'Maria'],
  ['RECEPTION-01',   'Front office', 'windows', 'desktop', 7, 38, 8, 55, 92, 1, 'Reception'],
  ['DESIGN-MBP',     'Studio',       'darwin',  'laptop', 34, 71, 32, 62, 100, 1, 'Dana'],
  ['STUDIO-IMAC',    'Studio',       'darwin',  'desktop', 18, 52, 24, 47, 98, 1, 'Luca'],
  ['MEETING-ROOM',   'Front office', 'windows', 'desktop', 3, 29, 8, 33, 94, 1, ''],
  ['WAREHOUSE-PC',   'Warehouse',    'windows', 'desktop', 22, 64, 8, 91, 74, 1, 'Stock'],
  ['SRV-FILE02',     'Servers',      'linux',   'server', 9, 41, 32, 68, 97, 1, ''],
  ['DANA-LAPTOP',    'Studio',       'windows', 'laptop', 0, 0, 16, 58, 88, 0, 'Dana'],
];
const strip = (i, online) => Array.from({ length: 30 }, (_, k) => (k === 29 && !online) ? 'd' : (i * 7 + k * 5) % 41 === 3 ? 'd' : 'u').join('');
const sec = score => ({ hasData: true, score, at: new Date(now - 5400e3).toISOString(), status: 'done', counts: { critical: score < 80 ? 1 : 0, high: score < 90 ? 1 : 0, medium: score < 97 ? 1 : 0, low: 2 } });
const OS = { windows: ['Pro', '11'], darwin: ['', '15.2'], linux: ['', 'Debian 12'] };
let ids = null;
const shape = d => (e, i) => ({ ...d, id: ids[i], name: e[0], group: e[1], tags: [], online: !!e[9], approved: true, onboarded: true, lastSeen: new Date(now - (e[9] ? 4000 : 5 * 3600e3)).toISOString(), security: sec(e[8]), createdAt: new Date(now - 90 * DAY).toISOString(),
  hello: { ...d.hello, hostname: e[0], os: e[2], edition: OS[e[2]][0], osVersion: OS[e[2]][1], chassis: e[3], user: e[10], model: '' },
  stats: { cpu: e[4], memUsed: e[6] * GB * e[5] / 100, memTotal: e[6] * GB, disks: [{ name: e[2] === 'windows' ? 'C:' : '/', total: 512 * GB, free: 512 * GB * (100 - e[7]) / 100 }], uptimeSec: 86400 * 3 + 7200 + i * 3600, user: e[10], userPresent: !!e[10] } });
// hardware health of the PC whose page is shown; the docs picture has a second, failing disk
let failing = false;
const HEALTH = () => ({ at: new Date(now - 2 * 3600e3).toISOString(), needsTool: false, batteries: [], disks: [
  { id: '1', model: 'Samsung SSD 980 500GB', bus: 'NVMe', kind: 'ssd', size: 500107862016, wear: 7, temp: 38, hours: 9120, state: 'ok', why: [] },
  ...(failing ? [{ id: '2', model: 'Seagate ST1000LM035', bus: 'SATA', kind: 'hdd', size: 1000204886016, temp: 41, hours: 28711, realloc: 24, state: 'critical', why: ['The disk itself reports that it is about to fail.', '8 read errors that could not be corrected.', '24 worn-out sectors replaced from the reserve.'] }] : [])] });
// the USB and programs page, for the picture in the docs
const STICK = { id: '0781:5581:4C530001230987', name: 'SanDisk Ultra' }, DISK = { id: '0BC2:2322:NA9QKXYZ', name: 'Seagate Expansion' };
const CONTROL = { control: { usb: 'block', apps: ['Steam', 'uTorrent'] }, supported: true, drives: [{ ...DISK, device: 'x', at: new Date(now - 9 * DAY).toISOString() }] };
const BLOCKED = [{ kind: 'apps', ok: true, detail: 'Closed Steam', at: new Date(now - 26 * 3600e3).toISOString() }, { kind: 'usb', ok: true, detail: 'Blocked the USB drive SanDisk Ultra', drive: STICK.id, name: STICK.name, at: new Date(now - 240e3).toISOString() }];
const at = i => ({ id: ids[i], name: EXAMPLE[i][0], online: !!EXAMPLE[i][9] });
const step = (what, target, label, title, safe, note = '') => ({ id: what + '|' + target, do: what, label, title, safe, note });
const FINDINGS = () => [
  ['cve', 'critical', '7-Zip 23.01 has a known vulnerability', 'A crafted archive can run code. Update to 24.09 or later.', [5], true, 'CVE-2025-0411', step('program', '7zip', 'Update', 'Update 7-Zip', true)],
  ['patch', 'high', '3 security updates are waiting', 'Install them in the next update window, or now.', [5, 7], false, '', step('update', 'all', 'Install', 'Install 3 security updates', true)],
  ['config', 'medium', 'Remote Desktop accepts connections from any network', 'Limit it to your own network, or switch it off.', [1], false, '', step('rdpoff', '', 'Turn off', 'Turn off Remote Desktop', false)],
  ['patch', 'medium', 'A restart is pending', 'Updates finish installing after a restart.', [0], false, '', step('restart', '', 'Restart', 'Restart the PC', false)],
  ['port', 'low', 'A file-sharing port is open', 'Normal on a file server. Accept the risk if you use it.', [6]],
].map(([kind, severity, title, detail, on, exploited, cve, st], i) => ({ key: 'k' + i, kind, severity, title, detail, exploited, cve, devices: on.map(i => ({ ...at(i), step: st })), software: cve ? '7-Zip' : undefined, version: cve ? '23.01' : undefined, fix: '' }));
// the Findings page of one PC, for the picture in the docs
const PC_STEPS = [
  { ...step('setting', 'firewall', 'Fix', 'Turn the firewall on', true), severity: 'high', findings: 1 },
  { ...step('program', 'vlc', 'Update', 'Update VLC media player', true), severity: 'critical', findings: 4 },
  { ...step('update', 'kb', 'Install', 'Install 2026-12 Cumulative Update for Windows 11 (KB5072033)', true), severity: 'high', findings: 1 },
  { ...step('replace', 'python', 'Replace\u2026', 'Replace Python 3.8.10 with the current Python', false, 'Installs the current Python, then removes Python 3.8.10. Scripts and packages that need the old version stop working until they are set up again.'), severity: 'high', findings: 6 },
  { ...step('port', '445', 'Block port', 'Block port 445 for other computers', false, 'Other computers can no longer open shared folders or printers on this PC.'), severity: 'medium', findings: 1 },
];
const PC_FINDINGS = () => PC_STEPS.map((x, i) => ({ key: 'p' + i, kind: 'config', severity: x.severity, title: x.title, detail: '', fix: '', step: x }));
// disk encryption: [kind, state, percent, key stored]
const DISKS = [['bitlocker', 'on', 0, 1], ['bitlocker', 'on', 0, 1], ['filevault', 'on', 0, 1], ['filevault', 'waiting', 0, 0], ['bitlocker', 'encrypting', 64, 1], ['bitlocker', 'off', 0, 0], ['luks', 'on', 0, 0], ['bitlocker', 'on', 0, 1]];
const answers = {
  '/api/disks': () => EXAMPLE.map((e, i) => ({ id: ids[i], name: e[0], os: e[2], online: !!e[9], known: true, server: e[3] === 'server', allowed: true, byPlan: false, disk: { kind: DISKS[i][0], state: DISKS[i][1], percent: DISKS[i][2], canTurn: DISKS[i][1] === 'off' }, keys: [], keyReady: !!DISKS[i][3] })),
  '/api/uptime': () => ({ days: 30, strips: Object.fromEntries(EXAMPLE.map((e, i) => [ids[i], strip(i, e[9])])), fleet: Array.from({ length: 168 }, (_, k) => ({ t: Math.floor(now / 1000) - (167 - k) * 3600, pct: k > 162 ? 87.5 : [40, 41, 90].includes(k) ? 87.5 : 100 })) }),
  '/api/settings/short-route': () => ({ enabled: true, port: 47800, address: '', router: true, running: true, err: '', public: '203.0.113.24', publicFrom: 'router', lan: '192.168.1.20', routerErr: '', routerIP: '203.0.113.24', behind: false, bytes: 734003200 }),
  '/api/settings/short-route/check': () => ({ address: '203.0.113.24:47800', ice: [], pcs: [{ device: ids[0], name: EXAMPLE[0][0], ms: 14.2 }, { device: ids[1], name: EXAMPLE[1][0], ms: 21.6 }, { device: ids[5], name: EXAMPLE[5][0], ms: .8, here: true }] }),
  '/api/alerts': () => [{ id: 'a1', kind: 'disk', deviceId: ids[5], deviceName: 'WAREHOUSE-PC', severity: 'warning', title: 'Drive C: is almost full', detail: '46 GB free of 512 GB', opened: new Date(now - 2 * 3600e3).toISOString(), resolved: '0001-01-01T00:00:00Z', acked: false }],
  '/api/watches': null,
};
const b = await chromium.launch();
async function open(opts) {
  const c = await b.newContext(opts); await c.addCookies([{ name: cn, value: cv, url }]);
  await c.addInitScript(() => { if (location.protocol === 'http:') localStorage.setItem('helm.look', JSON.stringify({ festive: 'off', motion: 'off' })); });
  const p = await c.newPage(); p.on('pageerror', e => console.log('PAGE ERROR', e.message));
  const real = await (await c.request.get(url + '/api/devices')).json(), base = real.find(d => d.planId === 'everything') || real[0];
  ids = EXAMPLE.map((_, i) => i === 0 ? base.id : 'e' + i);
  const list = () => EXAMPLE.map(shape(base));
  await p.route('**/api/**', async r => {
    const u = new URL(r.request().url()).pathname, send = o => r.fulfill({ json: o });
    if (u.endsWith('/focus')) return send({ app: 'Microsoft Excel', secure: false });
    if (u.endsWith('/cmd') && r.request().postDataJSON().name === 'usb.list') return send({ status: 'ok', data: { drives: [{ ...STICK, state: 'block' }, { ...DISK, state: 'allow' }] } });
    if (u.endsWith('/control')) return send(CONTROL);
    if (u.endsWith('/plan')) return send({ log: BLOCKED });
    if (r.request().method() !== 'GET' && answers[u]) return send(answers[u]());
    if (r.request().method() !== 'GET') return r.fulfill({ json: {} });
    if (u === '/api/devices') return send(list());
    if (u === '/api/devices/' + base.id) return send({ ...list()[0], health: HEALTH() });
    if (u === '/api/prefs') return send({ look: { mode: 'dark', accent: 'brass', density: 'comfortable', shape: 'round', nav: 'ink', motion: 'off', status: 'default', text: 'default', festive: 'off' } });
    if (u === '/api/dashboard') { const l = list(), alerts = answers['/api/alerts'](); return send({ alerts, avgCpu: 15, avgMem: 49, avgScore: Math.round(l.reduce((a, d) => a + d.security.score, 0) / l.length), buckets: { good: 7, fair: 1, poor: 0, unscanned: 0 }, counts: { critical: 1, high: 2, medium: 2, low: 1 }, cve: { products: 214, queue: 0, lastOk: new Date(now - 3600e3).toISOString(), hasKey: true }, groups: { 'Front office': 3, Studio: 3, Warehouse: 1, Servers: 1 }, lowDisks: [], offline: 1, online: 7, os: { Windows: 5, macOS: 2, Linux: 1 }, pending: 0, runs: [], scored: 8, total: 8, worst: [] }); }
    if (u === '/api/security') return send({ assessed: 214, cve: { products: 214, queue: 0, lastOk: new Date(now - 3600e3).toISOString(), hasKey: true }, devices: list().map(d => ({ id: d.id, name: d.name, group: d.group, online: d.online, security: d.security })), findings: FINDINGS(), pending: 0, scanned: 8, total: 8, unassessed: 12, unavailable: 0 });
    if (u === '/api/devices/' + base.id + '/scan') return send({ status: 'done', hasData: true, at: new Date(now - 5400e3).toISOString(), score: 58, counts: { critical: 1, high: 3, medium: 1, low: 0 }, findings: PC_FINDINGS(), software: [], checks: [], ports: [], assessed: 41, pending: 0, unavailable: 0, errors: [] });
    if (u === '/api/devices/' + base.id + '/fixes') return send({ steps: PC_STEPS, manual: [], run: null, online: true, allowed: true });
    if (answers[u]) return send(answers[u]());
    return r.continue();
  });
  return { p, id: base.id, close: () => c.close() };
}
// lossless: small text in a picture of a screen goes soft otherwise, and these pictures stay small anyway.
// At most 2560 wide: a phone unpacks the whole picture into memory, and a page full of larger ones stutters
const save = async (p, name) => { const f = `/tmp/shot-${name}.png`; await p.screenshot({ path: f }); execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-i', f, '-vf', "scale='min(2560,iw)':-1:flags=lanczos", '-c:v', 'libwebp', '-lossless', '1', '-compression_level', '6', path.join(OUT, name + '.webp')]); if (!['phone-pcs', 'docs-fixes', 'docs-encryption', 'docs-hardware', 'docs-usb', 'docs-route'].includes(name)) fs.copyFileSync(path.join(OUT, name + '.webp'), path.join(OUT, '..', '..', 'docs', 'img', name + '.webp')); console.log(name, fs.statSync(path.join(OUT, name + '.webp')).size); };
const saveScene = async (what, name) => { const f = `/tmp/scene-${name}.png`; await what.screenshot({ path: f }); execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-i', f, '-vf', 'scale=2560:-1:flags=lanczos', '-c:v', 'libwebp', '-lossless', '1', '-compression_level', '6', path.join(OUT, 'scene', name + '.webp')]); console.log('scene', name, fs.statSync(path.join(OUT, 'scene', name + '.webp')).size); };
const go = async (p, h) => { await p.goto('about:blank'); await p.goto(url + '/' + h); await p.waitForTimeout(1800); };
{ const { p, id, close } = await open({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 3 });
  await go(p, '#/'); await save(p, 'home'); await go(p, '#/devices'); await save(p, 'pcs'); await go(p, '#/d/' + id); await save(p, 'pc-detail'); await go(p, '#/security'); await save(p, 'security');
  // the PC list of the home page's scene: every row on its own, then the page without its rows (site/img/scene)
  await go(p, '#/devices'); const rows = p.locator('.pcitem'), n = await rows.count();
  for (let i = 0; i < n; i++) await saveScene(rows.nth(i), 'row' + i);
  await p.evaluate(() => document.querySelectorAll('.pcitem').forEach(e => { e.style.visibility = 'hidden'; })); await saveScene(p, 'fleet'); await close(); }
{ const { p, id, close } = await open({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2 });
  await go(p, '#/d/' + id + '/security'); await p.click('text=Apply recommended fixes'); await p.waitForSelector('.fixpick'); await p.waitForTimeout(500); await save(p, 'docs-fixes'); await go(p, '#/security/disks'); await save(p, 'docs-encryption');
  failing = true; await go(p, '#/d/' + id); await p.locator('h3', { hasText: 'Hardware health' }).evaluate(e => e.scrollIntoView({ block: 'center' })); await p.waitForTimeout(500); await save(p, 'docs-hardware'); failing = false;
  await go(p, '#/d/' + id + '/control'); await p.waitForTimeout(500); await save(p, 'docs-usb');
  await go(p, '#/settings'); await p.evaluate(() => { tryShortRoute = async () => 40; }); await p.locator('.setnav a', { hasText: 'Remote screen' }).click(); await p.waitForTimeout(400);
  await p.getByRole('button', { name: 'Check the route' }).click(); await p.getByText('This browser', { exact: true }).waitFor(); await p.locator('.toast').first().waitFor({ state: 'detached' }).catch(() => {}); await p.evaluate(() => scrollTo(0, 230)); await p.waitForTimeout(400); await save(p, 'docs-route'); await close(); }
{ const { p, id, close } = await open({ ...devices['iPhone 13'], defaultBrowserType: undefined, viewport: { width: 390, height: 844 } });
  await go(p, '#/'); await save(p, 'phone-home'); await go(p, '#/devices'); await save(p, 'phone-pcs'); await go(p, '#/d/' + id); await save(p, 'phone-pc'); await close(); }
await b.close();
