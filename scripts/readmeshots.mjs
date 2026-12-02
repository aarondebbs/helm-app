// Takes the README and website screenshots (docs/img and site/img).
//   1. HELM_PREVIEW=600 go test ./internal/e2e -run TestPreviewConsole &     (writes /tmp/preview.txt)
//   2. node scripts/readmeshots.mjs
import { spawn } from 'node:child_process'; import fs from 'node:fs'; import path from 'node:path';
const ROOT = path.dirname(path.dirname(new URL(import.meta.url).pathname));
const [url, cookie] = fs.readFileSync('/tmp/preview.txt', 'utf8').trim().split('\n'); const [cn, cv] = cookie.split('=');
const chrome = spawn('google-chrome', ['--headless=new', '--no-sandbox', '--disable-gpu', '--remote-debugging-port=9433', 'about:blank'], { stdio: 'ignore' });
const sleep = ms => new Promise(r => setTimeout(r, ms)); let ws, id = 0; const pend = new Map();
for (let i = 0; i < 40 && !ws; i++) { try { const t = await (await fetch('http://127.0.0.1:9433/json')).json(); const p = t.find(x => x.type === 'page'); if (p) { ws = new WebSocket(p.webSocketDebuggerUrl); await new Promise((a, b) => { ws.onopen = a; ws.onerror = b; }); } } catch (e) { ws = null; await sleep(250); } }
ws.onmessage = e => { const m = JSON.parse(e.data); if (m.id && pend.has(m.id)) { pend.get(m.id)(m); pend.delete(m.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; pend.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async e => (await send('Runtime.evaluate', { expression: e, awaitPromise: true, returnByValue: true })).result?.result?.value;
const size = (w, h, mobile = false) => send('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: mobile ? 2 : 1, mobile });
const go = async (hash, ms = 2600) => { await send('Page.navigate', { url: 'about:blank' }); await send('Page.navigate', { url: url + '/' + hash }); await sleep(ms); };
const shot = async (name, dirs = ['docs/img']) => { const r = await send('Page.captureScreenshot', { format: 'png' }); for (const d of dirs) fs.writeFileSync(path.join(ROOT, d, name + '.png'), Buffer.from(r.result.data, 'base64')); console.log(name); };
await send('Page.enable'); await send('Network.enable');
await size(1360, 860); await go('', 3400); await shot('login', ['docs/img']);
await send('Network.setCookie', { name: cn, value: cv, url });
const devs = await (await fetch(url + '/api/devices', { headers: { cookie } })).json();
const pc = devs.find(d => d.approved && d.planId) || devs.find(d => d.approved);
const both = ['docs/img', 'site/img'];
await size(1440, 900);
await go('#/', 3200); await shot('home', both);
await go('#/devices', 2800); await shot('pcs', both);
await go('#/d/' + pc.id, 3200); await shot('pc-detail', both);
await go('#/security', 2400); await ev(`[...document.querySelectorAll('button')].find(b=>/Scan all PCs/.test(b.textContent))?.click()`); await sleep(9000); await go('#/security', 2600); await shot('security', both);
await go('#/software', 3200); await shot('app-store', both);
await size(1360, 1000); await go('#/plans', 2800); await shot('plans');
await size(393, 852, true);
await go('#/', 3200); await shot('phone-home', both);
await go('#/d/' + pc.id, 3200); await shot('phone-pc', both);
chrome.kill(); process.exit(0);
