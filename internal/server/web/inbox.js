'use strict';
/* Helm console: chat with the person at a PC. The thread is shared by the Inbox page and each PC's Chat tab. */

const chatDay = t => { const d = new Date(t), n = new Date(); return d.toDateString() === n.toDateString() ? 'Today' : new Date(n - 864e5).toDateString() === d.toDateString() ? 'Yesterday' : d.toLocaleDateString([], { day: 'numeric', month: 'long' }); };
const chatClock = t => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

// One conversation: messages on top, a composer underneath. It polls while it is on screen.
function chatThread(id, name, opt) {
  opt = opt || {};
  const log = h('div', { class: 'bubbles', role: 'log', 'aria-live': 'polite' });
  const box = h('textarea', { rows: 1, maxLength: 2000, placeholder: 'Write to ' + name, 'aria-label': 'Message' });
  const state = h('span', { class: 'muted small-text' });
  let sig = '', alive = true, online = false, pin = true, pcKey = null, why = 'Loading'; // why: what keeps us from sending, '' when nothing does
  const pictures = new Map(); // file id -> address of the opened picture
  // Stay at the newest message when a picture arrives and makes the conversation longer, unless someone scrolled up to read.
  log.addEventListener('scroll', () => { pin = log.scrollHeight - log.scrollTop - log.clientHeight < 90; });
  log.addEventListener('load', () => { if (pin) log.scrollTop = log.scrollHeight; }, true);
  const send = async () => {
    const text = box.value.trim(); if (!text) return;
    if (why) throw new Error(why);
    box.value = ''; box.style.height = '';
    try { await api('POST', `/api/devices/${id}/chat`, { seal: await sealed({ text }) }); await load(true); } catch (e) { box.value = text; throw e; }
  };
  const sealed = body => { const own = chatKeys.rec.pub; return Seal.seal('to-pc', chatKeys.priv(own), own, pcKey, Object.assign({ id: Seal.b64(Seal.random(16)) }, body)); };
  const sendBtn = actionButton('Send', send, 'primary');
  // Files and pictures: the button, a drop on the conversation, or a paste. Text in the box goes along with the last one.
  let maxFile = 0;
  const sendFiles = async files => {
    files = [...files].slice(0, 5); if (!files.length || !maxFile || why) return;
    const big = files.find(f => f.size > maxFile); if (big) { toast(`${big.name} is too large (at most ${Math.round(maxFile / 1048576)} MB).`, 'bad'); return; }
    clipBtn.disabled = true;
    try {
      await ensureStepUp();
      for (let i = 0; i < files.length; i++) {
        const f = files[i], text = i === files.length - 1 ? box.value.trim() : '';
        progress.textContent = `Sending ${f.name || 'picture'}…`;
        const buf = await f.arrayBuffer(), kind = Seal.imageKind(new Uint8Array(buf, 0, Math.min(12, buf.byteLength)));
        if (!buf.byteLength) throw new Error(`${f.name} is empty.`);
        const file = { name: f.name || 'Picture.png', size: buf.byteLength, image: kind };
        if (kind) { try { const bm = await createImageBitmap(f); file.w = bm.width; file.h = bm.height; bm.close(); } catch (e) { /* shown without its size */ } }
        const s = await Seal.sealFile(buf), body = Seal.frame(await sealed({ text, file: Object.assign(file, { key: s.key }) }), s.data);
        const post = () => fetch(`/api/devices/${id}/chat/file`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf, 'Content-Type': 'application/octet-stream' }, body });
        let res = await post();
        if (res.status === 428) { await askStepUp(); res = await post(); }
        if (!res.ok) { const d = await res.json().catch(() => null); throw new Error((d && d.error) || 'The file could not be sent'); }
        if (text) { box.value = ''; box.style.height = ''; }
      }
      await load(true);
    } catch (e) { toast(e.message || String(e), 'bad'); } finally { progress.textContent = ''; clipBtn.disabled = false; }
  };
  const picker = h('input', { type: 'file', multiple: true, class: 'hidden', 'aria-label': 'Files to send', onchange: () => { sendFiles(picker.files); picker.value = ''; } });
  const clipBtn = h('button', { type: 'button', class: 'btn clipbtn hidden', title: 'Send a file or picture', 'aria-label': 'Send a file or picture', onclick: () => picker.click() });
  clipBtn.innerHTML = '<svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 11.2l-8 8a4.8 4.8 0 0 1-6.8-6.8l8.2-8.2a3.1 3.1 0 0 1 4.4 4.4l-7.7 7.7a1.4 1.4 0 0 1-2-2l7.1-7.1"/></svg>';
  const progress = h('span', { class: 'small-text', role: 'status' });
  // Files from before the encryption have no key.
  const fetchFile = async f => {
    const res = await fetch(`/api/devices/${id}/chat/file/${f.id}`, { credentials: 'same-origin' });
    if (!res.ok) throw new Error(f.name + ' is no longer stored');
    const buf = await res.arrayBuffer();
    return f.key ? Seal.openFile(buf, f.key) : buf;
  };
  const saveAs = (u, name) => { const a = h('a', { href: u, download: name }); document.body.append(a); a.click(); a.remove(); };
  const save = (buf, name) => { const u = URL.createObjectURL(new Blob([buf], { type: 'application/octet-stream' })); saveAs(u, name); setTimeout(() => URL.revokeObjectURL(u), 30000); };
  // The type of a picture comes from its first bytes, never from what the sender says.
  const picture = f => {
    if (!pictures.has(f.id)) pictures.set(f.id, fetchFile(f).then(buf => {
      const kind = Seal.imageKind(new Uint8Array(buf, 0, Math.min(12, buf.byteLength))); if (!kind) throw new Error(f.name + ' is not a picture');
      return URL.createObjectURL(new Blob([buf], { type: 'image/' + kind }));
    }));
    return pictures.get(f.id);
  };
  const near = new IntersectionObserver(l => l.forEach(e => { if (e.isIntersecting) { near.unobserve(e.target); e.target.fetchPic(); } }), { root: log, rootMargin: '600px' });
  const attachment = f => {
    if (f.gone) return h('div', { class: 'bfile gone' }, h('span', { class: 'bfname' }, f.name), h('span', { class: 'bfsize' }, 'No longer stored'));
    if (f.image) {
      const im = h('img', { alt: f.name }); if (f.w > 0 && f.h > 0) { im.width = f.w; im.height = f.h; }
      const b = h('button', { type: 'button', class: 'bpic', title: f.name, onclick: async () => {
        try {
          const u = await picture(f), full = h('img', { src: u, alt: f.name, class: 'picfull' });
          if (await modal(f.name, full, [{ label: 'Save', value: true }, { label: 'Close', value: false, cls: 'primary' }], { wide: true })) saveAs(u, f.name);
        } catch (e) { toast(e.message, 'bad'); }
      } }, im);
      im.fetchPic = () => picture(f).then(u => { im.src = u; }).catch(e => b.replaceWith(h('span', { class: 'bfsize' }, e.message)));
      near.observe(im); return b;
    }
    const sub = fmtBytes(f.size) + ' · Download', size = h('span', { class: 'bfsize' }, sub);
    return h('button', { type: 'button', class: 'bfile', title: 'Download ' + f.name, onclick: async e => {
      const b = e.currentTarget; b.disabled = true; size.textContent = 'Opening…';
      try { save(await fetchFile(f), f.name); } catch (x) { toast(x.message, 'bad'); } finally { b.disabled = false; size.textContent = sub; }
    } }, h('span', { class: 'bfname' }, f.name), size);
  };
  // The safety code, and what to do when the PC has another key than before.
  const lockBtn = h('button', { type: 'button', class: 'lockbtn hidden', onclick: async () => {
    const code = await Seal.safetyCode(chatKeys.rec.pub, pcKey);
    await modal('End-to-end encrypted', h('div', { class: 'stack' }, h('p', null, `Only your browsers and ${name} can read this chat.`), h('div', { class: 'codebox' }, code),
      h('p', { class: 'muted' }, 'To be sure that nobody sits in between, compare this safety code with the one at the top of the chat window on the PC, for example over the phone. Both must be the same.')));
  } });
  lockBtn.innerHTML = '<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/></svg>End-to-end encrypted';
  const warn = h('div', { class: 'keywarn hidden' });
  let gated = null; // the state of the chat key that the card on screen is for
  const lookAtKeys = async r => {
    if (((chatKeys.rec || {}).pub || null) !== (r.supportKey || null)) await chatKeys.load();
    const st = chatKeys.state();
    foot.classList.toggle('hidden', st !== 'ready');
    if (st !== 'ready') {
      if (gated !== st) { gated = st; clear(log).append(h('div', { class: 'chatgate' }, chatKeyCard(() => { gated = null; sig = ''; load(true); if (opt.onRead) opt.onRead(); }))); }
      return false;
    }
    if (gated) { gated = null; sig = ''; }
    const p = chatPins.get(id); if (!p && r.pcKey) chatPins.trust(id, r.pcKey);
    const changed = !!p && !!r.pcKey && p.key !== r.pcKey, show = changed ? r.pcKey : '';
    pcKey = r.pcKey && !changed ? r.pcKey : null;
    why = changed ? 'Confirm the new key of this PC first.' : pcKey ? '' : 'This PC needs the newest agent before you can write to it.';
    lockBtn.classList.toggle('hidden', !pcKey); box.disabled = sendBtn.disabled = !!why;
    warn.classList.toggle('hidden', !why);
    if (why && warn.dataset.for !== why + show) {
      warn.dataset.for = why + show;
      clear(warn).append(...(changed ? [h('span', null, `${name} has a new key. That is normal after Helm was installed again there. If it was not, call the person before you write anything private.`),
        actionButton('Use the new key', async () => { chatPins.trust(id, r.pcKey); warn.dataset.for = ''; await load(true); }, 'small')] : [h('span', null, 'Chats are end-to-end encrypted, and the agent on this PC is too old for that. Update it, then write here.')]));
    }
    return true;
  };
  let busy = false;
  const load = async force => {
    if (busy && !force) return; busy = true;
    try {
      const r = await api('GET', `/api/devices/${id}/chat`);
      if (!alive || !await lookAtKeys(r) || !alive) return;
      const l = await Promise.all(r.messages.map(chatOpen));
      if (alive) draw(r, l, force);
    } catch (e) { /* the next round tries again */ } finally { busy = false; }
  };
  const draw = (r, opened, force) => {
    online = r.online; maxFile = why ? 0 : r.maxFile; clipBtn.classList.toggle('hidden', !maxFile);
    const writes = !!r.typing; state.classList.toggle('typing', writes);
    state.textContent = writes ? name + ' is typing' : online ? 'Online. Messages arrive at once.' : 'Offline. Your message is delivered when the PC reconnects.';
    const s = JSON.stringify([r.messages.map(m => [m.id, m.read, m.sent, m.file && m.file.gone]), opened.map(b => !!b.closed), (chatPins.get(id) || {}).key]);
    if (!force && s === sig) return; sig = s;
    const close = log.scrollHeight - log.scrollTop - log.clientHeight < 90, had = new Set();
    clear(log);
    if (!r.messages.length) log.append(h('div', { class: 'bubbles-empty' }, 'No messages yet. What you write appears in the chat window on the PC, and replies come back here.'));
    let day = '';
    r.messages.forEach((m, i) => {
      const b = opened[i]; if (b.id) { if (had.has(m.from + b.id)) return; had.add(m.from + b.id); } // the same message handed over twice
      const dl = chatDay(m.at); if (dl !== day) { day = dl; log.append(h('div', { class: 'bday' }, dl)); }
      const note = b.closed ? 'Encrypted with an earlier chat key' : b.bad ? 'This message could not be opened' : '';
      const more = b.plain ? ' · not encrypted' : m.from === 'user' && !note && !chatPins.knows(id, m.seal.d) ? ' · from the new key' : '';
      log.append(h('div', { class: 'bubble ' + m.from }, note ? h('div', { class: 'btext bnote' }, note) : [b.file ? attachment(b.file) : null, b.text ? h('div', { class: 'btext' }, b.text) : null],
        h('div', { class: 'bmeta' }, chatClock(m.at) + (m.from === 'admin' ? (m.read ? ' · seen' : m.sent ? ' · delivered' : ' · waiting for the PC') : '') + more)));
    });
    if (close || force || !log.dataset.seen) { pin = true; log.scrollTop = log.scrollHeight; log.dataset.seen = '1'; }
    if (opt.onRead) opt.onRead();
  };
  box.addEventListener('keydown', e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendBtn.click(); } });
  let told = 0;
  box.addEventListener('input', () => {
    if (box.value && online && Date.now() - told > 3000) { told = Date.now(); fetch(`/api/devices/${id}/chat/typing`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf } }).catch(() => {}); }
    box.style.height = 'auto'; box.style.height = Math.min(140, box.scrollHeight) + 'px'; });
  const foot = h('div', { class: 'hidden' }, warn, h('div', { class: 'composer' }, clipBtn, picker, box, sendBtn), h('div', { class: 'composer-note' }, h('span', null, progress, state), lockBtn));
  const node = h('div', { class: 'thread' }, log, foot);
  box.addEventListener('paste', e => { const l = [...(e.clipboardData ? e.clipboardData.files : [])]; if (l.length && maxFile) { e.preventDefault(); sendFiles(l); } });
  node.addEventListener('dragover', e => { if (maxFile && e.dataTransfer && [...e.dataTransfer.types].includes('Files')) { e.preventDefault(); node.classList.add('drop'); } });
  node.addEventListener('dragleave', e => { if (!node.contains(e.relatedTarget)) node.classList.remove('drop'); });
  node.addEventListener('drop', e => { node.classList.remove('drop'); if (maxFile && e.dataTransfer.files.length) { e.preventDefault(); sendFiles(e.dataTransfer.files); } });
  load(true);
  const t = setInterval(() => load(false), 2000);
  const stop = () => { alive = false; clearInterval(t); near.disconnect(); for (const p of pictures.values()) p.then(u => URL.revokeObjectURL(u)).catch(() => {}); };
  onLeave(stop);
  return { node, focus: () => box.focus(), stop };
}

route(/^\/inbox(?:\/([^/]+))?$/, viewInbox);
async function viewInbox(openId) {
  const my = routeToken;
  const list = h('div', { class: 'convs' }), pane = h('div', { class: 'convpane' });
  const wrap = h('div', { class: 'inbox' + (openId ? ' open' : '') }, h('aside', null, list), pane);
  shell('inbox', [pageHead('Inbox', 'Messages from the people at your PCs'), wrap]);
  let devs = []; try { devs = await getDevices(true); } catch (e) { /* api() reported it */ }
  let convs = [], thread = null;
  const nameOf = id => (devs.find(d => d.id === id) || {}).name || 'this PC';
  let drawn = '';
  const drawList = () => {
    const now = JSON.stringify([convs.map(c => [c.deviceId, c.name, c.online, c.unread, c.peek, c.last.from, fmtAgo(c.last.at)]), devs.length]);
    if (now === drawn) return; drawn = now; // a list that is built again fades in again
    clear(list);
    const online = devs.filter(d => d.approved && d.online && !convs.some(c => c.deviceId === d.id));
    const pick = h('select', { 'aria-label': 'Start a chat', onchange: e => { if (e.target.value) location.hash = '#/inbox/' + e.target.value; } },
      h('option', { value: '' }, 'Start a chat with…'), online.map(d => h('option', { value: d.id }, d.name)));
    list.append(h('div', { class: 'convhead' }, pick));
    if (!convs.length) list.append(h('p', { class: 'muted small-text', style: { padding: '14px 4px' } }, 'No conversations yet. They start when you write to a PC, or when someone uses Chat with support in the Helm tray.'));
    for (const c of convs) {
      list.append(h('a', { class: 'conv' + (c.deviceId === openId ? ' on' : '') + (c.unread ? ' unread' : ''), href: '#/inbox/' + c.deviceId },
        h('span', { class: 'statusdot' + (c.online ? ' on' : '') }),
        h('span', { class: 'cmain' }, h('b', null, c.name), h('span', { class: 'cprev' }, (c.last.from === 'admin' ? 'You: ' : '') + c.peek)),
        h('span', { class: 'cside' }, h('span', { class: 'muted small-text' }, fmtAgo(c.last.at)), c.unread ? h('span', { class: 'count' }, String(c.unread)) : null)));
    }
  };
  const loadList = async () => {
    try { const r = await api('GET', '/api/chat'); if (my !== routeToken) return; const l = r.conversations || []; await Promise.all(l.map(async c => { c.peek = await chatPeek(c.last); })); if (my !== routeToken) return; convs = l; setChatCount(r.unread); drawList(); } catch (e) { /* ignore */ }
  };
  if (openId) {
    clear(pane).append(h('div', { class: 'convtop' }, h('a', { class: 'back', href: '#/inbox' }, '← All chats'), h('h2', null, nameOf(openId)), h('a', { class: 'btn small', href: '#/d/' + openId }, 'Open PC')));
    thread = chatThread(openId, nameOf(openId), { onRead: loadList }); pane.append(thread.node); thread.focus();
  } else pane.append(emptyState('💬', 'Pick a conversation', 'Messages from your PCs show up on the left. Chats are kept for 30 days.'));
  await loadList(); every(5000, loadList);
}

// Chat tab on a PC's page.
function tabChat(body, dev, id) {
  if (!dev.online && !dev.approved) { body.append(h('div', { class: 'notice' }, 'Approve this PC first.')); return; }
  const t = chatThread(id, dev.name);
  body.append(h('div', { class: 'chatpage' }, t.node));
}
