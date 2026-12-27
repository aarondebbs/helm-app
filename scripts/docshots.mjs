// Takes the screenshots and short clips used in the website's Docs page.
//   1. HELM_PREVIEW=900 go test ./internal/e2e -run TestPreviewConsole &     (writes /tmp/preview.txt)
//   2. node scripts/docshots.mjs                                             (writes site/img/docs-*.png and *.gif)
// Needs google-chrome and ffmpeg. Run it, then python3 scripts/build-site.py, as part of every release.
import { spawn, execSync } from 'node:child_process'; import fs from 'node:fs'; import path from 'node:path';
const OUT = path.join(path.dirname(path.dirname(new URL(import.meta.url).pathname)), 'site', 'img');
const [url, cookie] = fs.readFileSync('/tmp/preview.txt', 'utf8').trim().split('\n'); const [cn, cv] = cookie.split('=');
const chrome = spawn('google-chrome', ['--headless=new', '--no-sandbox', '--disable-gpu', '--remote-debugging-port=9411', 'about:blank'], { stdio: 'ignore' });
const sleep = ms => new Promise(r => setTimeout(r, ms)); let ws, id = 0; const pend = new Map();
for (let i = 0; i < 40 && !ws; i++) { try { const t = await (await fetch('http://127.0.0.1:9411/json')).json(); const p = t.find(x => x.type === 'page'); if (p) { ws = new WebSocket(p.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r); } } catch (e) { await sleep(250); } }
ws.onmessage = e => { const m = JSON.parse(e.data); if (m.id && pend.has(m.id)) { pend.get(m.id)(m); pend.delete(m.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; pend.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async e => (await send('Runtime.evaluate', { expression: e, awaitPromise: true, returnByValue: true })).result?.result?.value;
const png = async n => { const r = await send('Page.captureScreenshot', { format: 'webp', quality: 86 }); fs.writeFileSync(path.join(OUT, `docs-${n}.webp`), Buffer.from(r.result.data, 'base64')); console.log('docs-' + n + '.webp'); };
const go = async (hash, ms = 2200) => { await send('Page.navigate', { url: 'about:blank' }); await send('Page.navigate', { url: url + '/' + hash }); await sleep(ms); };
const hideNotes = () => ev(`(()=>{const st=document.createElement('style');st.textContent='.setmain .notice.warn, .setmain .notice.bad{display:none!important}';document.head.append(st)})()`);
const click = (text, scope = 'button, a, .plancard, .tile, label') => ev(`(()=>{const e=[...document.querySelectorAll(${JSON.stringify(scope)})].find(x=>x.textContent.trim().includes(${JSON.stringify(text)}));if(e)e.click();return !!e})()`);
await send('Page.enable'); await send('Network.enable');
await send('Emulation.setDeviceMetricsOverride', { width: 1280, height: 800, deviceScaleFactor: 2, mobile: false });
// signed out: the sign-in page
await send('Page.addScriptToEvaluateOnNewDocument', { source: "if(location.protocol==='http:'&&!localStorage.getItem('helm.look'))localStorage.setItem('helm.look','{\"festive\":\"off\"}')" });
await go('', 2600); await png('signin');
await send('Network.setCookie', { name: cn, value: cv, url });
const devs = await (await fetch(url + '/api/devices', { headers: { cookie } })).json();
const pending = devs.find(d => !d.approved), self = devs.find(d => d.planId === 'self');
await go('#/enroll'); await png('addpc');
if (pending) { await go('#/d/' + pending.id, 2600); await png('onboarding'); }
await go('#/plans'); await png('plans');
await ev(`window.scrollTo(0,0)`); await click('Customise', '.selfplan button'); await sleep(900); await click('Self management', '.plantabs button'); await sleep(500); await png('plan-edit');
if (self) { await go('#/d/' + self.id + '/plan', 2800); await png('pc-plan'); }
await go('#/settings', 2200); await click('Updates', '.setnav a'); await sleep(1800); await hideNotes(); await sleep(200); await png('updates');
await go('#/settings', 2200); await click('Backups and health', '.setnav a'); await sleep(1800); await click('Back up now', 'button'); await sleep(2500); await hideNotes(); await sleep(200); await png('backups');
await go('#/security', 2200); await click('Scan all PCs', 'button'); await sleep(9000); await go('#/security', 2400); await png('security');
// clip: make a plan
fs.rmSync('/tmp/docgif', { recursive: true, force: true }); fs.mkdirSync('/tmp/docgif', { recursive: true });
await send('Emulation.setDeviceMetricsOverride', { width: 1100, height: 700, deviceScaleFactor: 1, mobile: false });
let n = 0; const frame = async (hold = 1) => { const r = await send('Page.captureScreenshot', { format: 'jpeg', quality: 84 }); const b = Buffer.from(r.result.data, 'base64'); for (let i = 0; i < hold; i++) fs.writeFileSync(`/tmp/docgif/f${String(n++).padStart(3, '0')}.jpg`, b); };
await go('#/plans', 2000); await frame(6);
await click('New plan'); await sleep(700); await frame(5);
await ev(`(()=>{const i=document.querySelector('.modal input');i.focus()})()`);
for (const t of ['Front desk', 'Front desk PCs']) { await ev(`(()=>{const i=document.querySelector('.modal input');i.value=${JSON.stringify(t)};i.dispatchEvent(new Event('input'))})()`); await sleep(120); await frame(2); }
await click('Everything', '.modal button'); await sleep(400); await frame(6);
await click('Remote management', '.plantabs button'); await sleep(500); await frame(8);
await click('Antivirus', '.plantabs button'); await sleep(500); await frame(8);
await click('Self management', '.plantabs button'); await sleep(500); await frame(10);
execSync(`ffmpeg -y -loglevel error -framerate 5 -i /tmp/docgif/f%03d.jpg -vf "fps=5,scale=900:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=96[p];[b][p]paletteuse=dither=bayer:bayer_scale=4" ${path.join(OUT, 'docs-new-plan.gif')}`);
console.log('docs-new-plan.gif', n, 'frames');
chrome.kill(); process.exit(0);
