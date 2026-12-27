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
const at = i => ({ id: ids[i], name: EXAMPLE[i][0] });
const FINDINGS = () => [
  ['cve', 'critical', '7-Zip 23.01 has a known vulnerability', 'A crafted archive can run code. Update to 24.09 or later.', [5], true, 'CVE-2025-0411'],
  ['patch', 'high', '3 security updates are waiting', 'Install them in the next update window, or now.', [5, 7]],
  ['config', 'medium', 'Remote Desktop accepts connections from any network', 'Limit it to your own network, or switch it off.', [1]],
  ['patch', 'medium', 'A restart is pending', 'Updates finish installing after a restart.', [0]],
  ['port', 'low', 'A file-sharing port is open', 'Normal on a file server. Accept the risk if you use it.', [6]],
].map(([kind, severity, title, detail, on, exploited, cve], i) => ({ key: 'k' + i, kind, severity, title, detail, exploited, cve, devices: on.map(at), fix: '' }));
const answers = {
  '/api/uptime': () => ({ days: 30, strips: Object.fromEntries(EXAMPLE.map((e, i) => [ids[i], strip(i, e[9])])), fleet: Array.from({ length: 168 }, (_, k) => ({ t: Math.floor(now / 1000) - (167 - k) * 3600, pct: k > 162 ? 87.5 : [40, 41, 90].includes(k) ? 87.5 : 100 })) }),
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
    if (r.request().method() !== 'GET') return r.fulfill({ json: {} });
    if (u === '/api/devices') return send(list());
    if (u === '/api/devices/' + base.id) return send(list()[0]);
    if (u === '/api/prefs') return send({ look: { mode: 'dark', accent: 'brass', density: 'comfortable', shape: 'round', nav: 'ink', motion: 'off', status: 'default', text: 'default', festive: 'off' } });
    if (u === '/api/dashboard') { const l = list(), alerts = answers['/api/alerts'](); return send({ alerts, avgCpu: 15, avgMem: 49, avgScore: Math.round(l.reduce((a, d) => a + d.security.score, 0) / l.length), buckets: { good: 7, fair: 1, poor: 0, unscanned: 0 }, counts: { critical: 1, high: 2, medium: 2, low: 1 }, cve: { products: 214, queue: 0, lastOk: new Date(now - 3600e3).toISOString(), hasKey: true }, groups: { 'Front office': 3, Studio: 3, Warehouse: 1, Servers: 1 }, lowDisks: [], offline: 1, online: 7, os: { Windows: 5, macOS: 2, Linux: 1 }, pending: 0, runs: [], scored: 8, total: 8, worst: [] }); }
    if (u === '/api/security') return send({ assessed: 214, cve: { products: 214, queue: 0, lastOk: new Date(now - 3600e3).toISOString(), hasKey: true }, devices: list().map(d => ({ id: d.id, name: d.name, group: d.group, online: d.online, security: d.security })), findings: FINDINGS(), pending: 0, scanned: 8, total: 8, unassessed: 12, unavailable: 0 });
    if (answers[u]) return send(answers[u]());
    return r.continue();
  });
  return { p, id: base.id, close: () => c.close() };
}
const save = async (p, name, q = 88) => { const f = `/tmp/shot-${name}.png`; await p.screenshot({ path: f }); execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-i', f, '-c:v', 'libwebp', '-quality', String(q), path.join(OUT, name + '.webp')]); if (name !== 'phone-pcs') fs.copyFileSync(path.join(OUT, name + '.webp'), path.join(OUT, '..', '..', 'docs', 'img', name + '.webp')); console.log(name, fs.statSync(path.join(OUT, name + '.webp')).size); };
const go = async (p, h) => { await p.goto('about:blank'); await p.goto(url + '/' + h); await p.waitForTimeout(1800); };
{ const { p, id, close } = await open({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
  await go(p, '#/'); await save(p, 'home'); await go(p, '#/devices'); await save(p, 'pcs'); await go(p, '#/d/' + id); await save(p, 'pc-detail'); await go(p, '#/security'); await save(p, 'security'); await close(); }
{ const { p, id, close } = await open({ ...devices['iPhone 13'], defaultBrowserType: undefined, viewport: { width: 390, height: 844 } });
  await go(p, '#/'); await save(p, 'phone-home'); await go(p, '#/devices'); await save(p, 'phone-pcs'); await go(p, '#/d/' + id); await save(p, 'phone-pc'); await close(); }
await b.close();
