'use strict';
/* Helm console: end-to-end encryption of the chats. The other half is internal/proto/chatseal.go.
   Messages are sealed here and in the agent on the PC; the server only passes on what it cannot open. */

const Seal = (() => {
  const EC = { name: 'ECDH', namedCurve: 'P-256' }, enc = new TextEncoder(), dec = new TextDecoder();
  const sub = () => globalThis.crypto.subtle;
  const b64 = u8 => { let s = ''; u8 = new Uint8Array(u8); for (let i = 0; i < u8.length; i += 8192) s += String.fromCharCode(...u8.subarray(i, i + 8192)); return btoa(s); };
  const raw = s => Uint8Array.from(atob(s), c => c.charCodeAt(0));
  const random = n => globalThis.crypto.getRandomValues(new Uint8Array(n));

  // 44 bytes from a secret: an AES-256 key and its nonce, used for one message only.
  async function derive(secret, salt, info, use) {
    const k = await sub().importKey('raw', secret, 'HKDF', false, ['deriveBits']);
    const bits = new Uint8Array(await sub().deriveBits({ name: 'HKDF', hash: 'SHA-256', salt, info: enc.encode(info) }, k, 352));
    return [await sub().importKey('raw', bits.slice(0, 32), 'AES-GCM', false, [use]), { name: 'AES-GCM', iv: bits.slice(32) }];
  }
  async function cipher(dir, priv, support, pc, salt, use) {
    const peer = await sub().importKey('raw', raw(pc), EC, false, []);
    const shared = await sub().deriveBits({ name: 'ECDH', public: peer }, priv, 256);
    return derive(shared, salt, `helm chat 1|${dir}|${support}|${pc}`, use);
  }
  // dir is 'to-pc' or 'to-support'; support and pc are public keys in base64, priv is support's private key.
  async function seal(dir, priv, support, pc, body) {
    const salt = random(32), [k, a] = await cipher(dir, priv, support, pc, salt, 'encrypt');
    return { v: 1, a: support, d: pc, s: b64(salt), c: b64(await sub().encrypt(a, k, enc.encode(JSON.stringify(body)))) };
  }
  async function open(dir, priv, m) {
    if (m.v !== 1) throw new Error('unknown version');
    const [k, a] = await cipher(dir, priv, m.a, m.d, raw(m.s), 'decrypt');
    return JSON.parse(dec.decode(await sub().decrypt(a, k, raw(m.c))));
  }

  // Files have a key of their own, which travels inside the message.
  const noIV = { name: 'AES-GCM', iv: new Uint8Array(12) };
  async function sealFile(buf) {
    const key = random(32), k = await sub().importKey('raw', key, 'AES-GCM', false, ['encrypt']);
    return { key: b64(key), data: await sub().encrypt(noIV, k, buf) };
  }
  async function openFile(buf, key) {
    return sub().decrypt(noIV, await sub().importKey('raw', raw(key), 'AES-GCM', false, ['decrypt']), buf);
  }
  function frame(m, data) {
    const j = enc.encode(JSON.stringify(m)), n = new Uint8Array(4);
    new DataView(n.buffer).setUint32(0, j.length);
    return new Blob([n, j, data]);
  }

  // Six groups of five digits, the same on both sides when nobody sits in between.
  async function safetyCode(support, pc) {
    const d = new Uint8Array(await sub().digest('SHA-256', enc.encode(`helm chat code 1|${support}|${pc}`))), g = [];
    for (let i = 0; i < 30; i += 5) g.push(String(d.subarray(i, i + 5).reduce((n, b) => n * 256 + b, 0) % 100000).padStart(5, '0'));
    return g.join(' ');
  }

  // The chat key: 160 random bits as 32 characters, without the letters that look like digits.
  const AB = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
  const newCode = () => [...random(32)].map(b => AB[b & 31]).join('').replace(/(.{4})(?=.)/g, '$1-');
  const cleanCode = s => s.toUpperCase().replace(/[^0-9A-Z]/g, '').replace(/O/g, '0').replace(/[IL]/g, '1');
  const lock = (code, salt, use) => derive(enc.encode(cleanCode(code)), salt, 'helm chat key 1', use);

  // A new key pair for support, with its private half locked by the chat key.
  async function make(code) {
    const p = await sub().generateKey(EC, true, ['deriveBits']), salt = random(32), [k, a] = await lock(code, salt, 'encrypt');
    const pkcs8 = await sub().exportKey('pkcs8', p.privateKey);
    return { pub: b64(await sub().exportKey('raw', p.publicKey)), salt: b64(salt), box: b64(await sub().encrypt(a, k, pkcs8)) };
  }
  // The private key of a record, for use only: it cannot be read out again. Fails when the chat key is wrong.
  async function unlock(rec, code) {
    const [k, a] = await lock(code, raw(rec.salt), 'decrypt');
    const pkcs8 = await sub().decrypt(a, k, raw(rec.box));
    const j = await sub().exportKey('jwk', await sub().importKey('pkcs8', pkcs8, EC, true, ['deriveBits']));
    const std = s => s.replace(/-/g, '+').replace(/_/g, '/'), pub = new Uint8Array(65);
    pub[0] = 4; pub.set(raw(std(j.x)), 1); pub.set(raw(std(j.y)), 33);
    if (b64(pub) !== rec.pub) throw new Error('this key does not belong to the chats');
    return sub().importKey('pkcs8', pkcs8, EC, false, ['deriveBits']);
  }
  const imageKind = u8 => {
    const s = String.fromCharCode(...u8.subarray(0, 12));
    return s.startsWith('\x89PNG\r\n\x1a\n') ? 'png' : s.startsWith('\xff\xd8\xff') ? 'jpeg' : /^GIF8[79]a/.test(s) ? 'gif' : s.startsWith('RIFF') && s.slice(8) === 'WEBP' ? 'webp' : '';
  };
  return { works: () => !!(globalThis.crypto && globalThis.crypto.subtle && globalThis.indexedDB), seal, open, sealFile, openFile, frame, safetyCode, newCode, cleanCode, make, unlock, imageKind, b64, random };
})();

// ---------- the keys this browser holds ----------
const chatKeys = (() => {
  let rec, mine = null, asked = null;
  const db = () => new Promise((ok, no) => {
    const r = indexedDB.open('helm-chat', 1);
    r.onupgradeneeded = () => r.result.createObjectStore('keys');
    r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error);
  });
  const tx = async (mode, fn) => { const d = await db(); try { return await new Promise((ok, no) => { const t = d.transaction('keys', mode), r = fn(t.objectStore('keys')); t.oncomplete = () => ok(r && r.result); t.onerror = t.onabort = () => no(t.error); }); } finally { d.close(); } };
  const readMine = async () => {
    mine = new Map();
    const names = await tx('readonly', s => s.getAllKeys()), vals = await tx('readonly', s => s.getAll());
    names.forEach((n, i) => mine.set(n, vals[i]));
  };
  const load = () => asked || (asked = (async () => {
    if (Seal.works() && !mine) await readMine();
    rec = (await api('GET', '/api/chat/key')).key;
  })().finally(() => { asked = null; }));
  return {
    load,
    ready: async () => { if (rec === undefined) await load(); },
    get rec() { return rec; },
    state: () => !Seal.works() ? 'http' : !rec ? 'none' : mine.has(rec.pub) ? 'ready' : 'locked',
    priv: pub => mine && mine.get(pub),
    async keep(r, code) { const k = await Seal.unlock(r, code); await tx('readwrite', s => s.put(k, r.pub)); mine.set(r.pub, k); rec = r; },
    async forget() { await tx('readwrite', s => s.clear()); mine.clear(); },
  };
})();

// Which key belongs to which PC, as this browser first saw it. A change is shown before anything is sent to the new key.
const chatPins = {
  get: id => store.get('chatpc.' + id, null),
  trust(id, key) { const p = this.get(id); store.set('chatpc.' + id, { key, old: p ? [p.key, ...(p.old || [])].slice(0, 20) : [] }); },
  knows(id, key) { const p = this.get(id); return !!p && (p.key === key || (p.old || []).includes(key)); },
};

// Opens a message as the server gives it. The result is kept, because a message never changes.
const chatOpened = new Map();
async function chatOpen(m) {
  if (!m.seal) return { text: m.text || '', file: m.file, plain: true };
  let b = chatOpened.get(m.id);
  if (!b) {
    const priv = chatKeys.priv(m.seal.a);
    if (!priv) return { text: '', closed: true };
    try {
      const p = await Seal.open(m.from === 'admin' ? 'to-pc' : 'to-support', priv, m.seal);
      b = { id: String(p.id || ''), text: String(p.text || ''), body: p.file || null };
    } catch (e) { b = { text: '', bad: true }; }
    chatOpened.set(m.id, b);
  }
  return Object.assign({}, b, { file: m.file ? Object.assign({ name: 'File' }, b.body, m.file.gone ? { gone: true } : null, { id: m.file.id }) : null });
}
// One line for lists. It never asks for the key.
async function chatPeek(m) {
  try { await chatKeys.ready(); const b = await chatOpen(m); return b.text || (b.file ? b.file.name : '') || 'Encrypted message'; } catch (e) { return m.text || 'Encrypted message'; }
}

// ---------- setting up, unlocking and replacing the chat key ----------
// The card shows what this browser needs. onReady runs once it can read the chats. In Settings it stays and shows the state.
function chatKeyCard(onReady, settings) {
  const box = h('div', { class: 'stack chatkey' });
  const say = (title, ...body) => clear(box).append(...(title ? [h('h3', null, title)] : []), ...body.filter(Boolean));
  const p = t => h('p', { class: 'muted' }, t);
  const done = () => { draw(); if (onReady) onReady(); };

  const setup = old => {
    const code = Seal.newCode(), tail = Seal.cleanCode(code).slice(-4);
    const last = h('input', { type: 'text', maxLength: 4, autocomplete: 'off', spellcheck: false, class: 'codetail', 'aria-label': 'Last four characters of the chat key' });
    const save = async () => {
      if (Seal.cleanCode(last.value) !== tail) throw new Error('These are not the last four characters of the key above.');
      const r = await Seal.make(code);
      const got = await api('PUT', '/api/chat/key', Object.assign({ old: old || null }, r));
      await chatKeys.keep(got.key, code); toast('Chats are now end-to-end encrypted.', 'ok'); done();
    };
    const btn = actionButton('Turn on encryption', save, 'primary');
    last.addEventListener('keydown', e => { if (e.key === 'Enter') btn.click(); });
    const file = () => { const u = URL.createObjectURL(new Blob([`Helm Cloud chat key\n${location.host}\n\n${code}\n\nEnter this key once in every browser or phone that should read the support chats. Nobody can restore it.\n`], { type: 'text/plain' })), a = h('a', { href: u, download: 'helm-chat-key.txt' }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(u), 5000); };
    say('Save your chat key', p('You enter it once in every other browser or phone that should read the chats. Helm does not store it and cannot show it again, so keep it in your password manager.'),
      h('div', { class: 'codebox' }, code), h('div', { class: 'row' }, copyButton(() => code, 'Copy key'), h('button', { type: 'button', class: 'small', onclick: file }, 'Save as a file')),
      h('label', { class: 'field' }, h('span', null, 'Type the last four characters to confirm that you saved it'), last), h('div', { class: 'row' }, btn, settings ? h('button', { type: 'button', onclick: draw }, 'Cancel') : null));
    last.focus();
  };
  const replace = async () => {
    if (await confirmDialog('Make a new chat key? Every browser and phone needs the new key afterwards. Messages sent until now can only be read in browsers that already have the old one.', 'Make a new key', true)) setup(chatKeys.rec.pub);
  };
  const viewer = () => S.role === 'viewer';
  const draw = () => {
    const st = chatKeys.state(), rec = chatKeys.rec;
    if (st === 'http') { say('Chats need a secure address', p('Support chats are end-to-end encrypted, and browsers only do that on an https address. Open this console on its https address to read and write chats.')); return; }
    if (st === 'none') {
      if (viewer()) { say('Not set up yet', p('An administrator sets up the chat key first.')); return; }
      say('End-to-end encrypted chats', p('Messages, pictures and files are locked in this browser and opened only on the PC, and the other way round. Your server passes them on without being able to read them.'),
        p('For that you need one chat key, which this browser makes now.'), h('div', { class: 'row' }, actionButton('Make the chat key', async () => setup(null), 'primary')));
      return;
    }
    if (st === 'locked') {
      const code = h('input', { type: 'text', autocomplete: 'off', autocapitalize: 'characters', spellcheck: false, maxLength: 60, placeholder: 'XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX', class: 'codefield', 'aria-label': 'Chat key' });
      const btn = actionButton('Unlock chats', async () => {
        if (Seal.cleanCode(code.value).length !== 32) throw new Error('The chat key has 32 letters and digits.');
        try { await chatKeys.keep(rec, code.value); } catch (e) { throw new Error('That is not the chat key in use.'); }
        done();
      }, 'primary');
      code.addEventListener('keydown', e => { if (e.key === 'Enter') btn.click(); });
      say('Enter your chat key', p('This browser cannot read the chats yet. Enter the chat key that you saved on ' + new Date(rec.at).toLocaleDateString([], { day: 'numeric', month: 'long', year: 'numeric' }) + '. It is needed once per browser.'), code,
        h('div', { class: 'row' }, btn, viewer() ? null : actionButton('I no longer have it', replace)));
      return;
    }
    say('', h('div', { class: 'notice ok' }, 'On. This browser can read the chats.'),
      p('Set up on ' + new Date(rec.at).toLocaleDateString([], { day: 'numeric', month: 'long', year: 'numeric' }) + (rec.by ? ' by ' + rec.by : '') + '. Other browsers and phones ask for the chat key once.'),
      h('div', { class: 'row' }, viewer() ? null : actionButton('Make a new key', replace),
        actionButton('Lock chats in this browser', async () => { if (await confirmDialog('Lock the chats in this browser? You need the chat key to read them here again.', 'Lock')) { await chatKeys.forget(); chatOpened.clear(); draw(); } })));
  };
  say('', h('span', { class: 'spinner' }));
  chatKeys.load().then(draw).catch(e => say('', h('div', { class: 'notice bad' }, e.message)));
  return box;
}
const chatKeyPanel = () => panel('Chat encryption', 'Support chats are readable only in your browsers and on the PC', null, chatKeyCard(null, true));
