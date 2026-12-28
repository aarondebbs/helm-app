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
  let sig = '', alive = true, online = false, pin = true;
  // Stay at the newest message when a picture arrives and makes the conversation longer, unless someone scrolled up to read.
  log.addEventListener('scroll', () => { pin = log.scrollHeight - log.scrollTop - log.clientHeight < 90; });
  log.addEventListener('load', () => { if (pin) log.scrollTop = log.scrollHeight; }, true);
  const send = async () => {
    const text = box.value.trim(); if (!text) return;
    box.value = ''; box.style.height = '';
    try { await api('POST', `/api/devices/${id}/chat`, { text }); await load(true); } catch (e) { box.value = text; throw e; }
  };
  const sendBtn = actionButton('Send', send, 'primary');
  // Files and pictures: the button, a drop on the conversation, or a paste. Text in the box goes along with the last one.
  let maxFile = 0;
  const sendFiles = async files => {
    files = [...files].slice(0, 5); if (!files.length || !maxFile) return;
    const big = files.find(f => f.size > maxFile); if (big) { toast(`${big.name} is too large (at most ${Math.round(maxFile / 1048576)} MB).`, 'bad'); return; }
    clipBtn.disabled = true;
    try {
      for (let i = 0; i < files.length; i++) {
        const f = files[i], text = i === files.length - 1 ? box.value.trim() : '';
        progress.textContent = `Sending ${f.name || 'picture'}…`;
        const url = `/api/devices/${id}/chat/file?name=${encodeURIComponent(f.name || 'Picture.png')}&text=${encodeURIComponent(text)}`;
        const post = () => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf, 'Content-Type': 'application/octet-stream' }, body: f });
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
  const attachment = m => {
    const f = m.file, url = `/api/devices/${id}/chat/file/${f.id}`;
    if (f.gone) return h('div', { class: 'bfile gone' }, h('span', { class: 'bfname' }, f.name), h('span', { class: 'bfsize' }, 'No longer stored'));
    if (f.image) {
      const im = h('img', { src: url, alt: f.name, loading: 'lazy', onerror: () => im.replaceWith(h('span', { class: 'bfsize' }, f.name + ' is no longer stored')) });
      if (f.w && f.h) { im.width = f.w; im.height = f.h; }
      return h('a', { class: 'bpic', href: url, target: '_blank', rel: 'noopener', title: f.name }, im);
    }
    return h('a', { class: 'bfile', href: url + '?save=1', download: f.name, title: 'Download ' + f.name }, h('span', { class: 'bfname' }, f.name), h('span', { class: 'bfsize' }, fmtBytes(f.size) + ' · Download'));
  };
  const load = async force => {
    let r; try { r = await api('GET', `/api/devices/${id}/chat`); } catch (e) { return; }
    if (!alive) return;
    online = r.online; maxFile = r.files ? r.maxFile : 0; clipBtn.classList.toggle('hidden', !maxFile);
    const writes = !!r.typing; state.classList.toggle('typing', writes);
    state.textContent = writes ? name + ' is typing' : online ? 'Online. Messages arrive at once.' : 'Offline. Your message is delivered when the PC reconnects.';
    const s = JSON.stringify(r.messages);
    if (!force && s === sig) return; sig = s;
    const near = log.scrollHeight - log.scrollTop - log.clientHeight < 90;
    clear(log);
    if (!r.messages.length) log.append(h('div', { class: 'bubbles-empty' }, 'No messages yet. What you write appears in the chat window on the PC, and replies come back here.'));
    let day = '';
    for (const m of r.messages) {
      const dl = chatDay(m.at); if (dl !== day) { day = dl; log.append(h('div', { class: 'bday' }, dl)); }
      log.append(h('div', { class: 'bubble ' + m.from }, m.file ? attachment(m) : null, m.text ? h('div', { class: 'btext' }, m.text) : null,
        h('div', { class: 'bmeta' }, chatClock(m.at) + (m.from === 'admin' ? (m.read ? ' · seen' : m.sent ? ' · delivered' : ' · waiting for the PC') : ''))));
    }
    if (near || force || !log.dataset.seen) { pin = true; log.scrollTop = log.scrollHeight; log.dataset.seen = '1'; }
    if (opt.onRead) opt.onRead();
  };
  box.addEventListener('keydown', e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendBtn.click(); } });
  let told = 0;
  box.addEventListener('input', () => {
    if (box.value && online && Date.now() - told > 3000) { told = Date.now(); fetch(`/api/devices/${id}/chat/typing`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': S.csrf } }).catch(() => {}); }
    box.style.height = 'auto'; box.style.height = Math.min(140, box.scrollHeight) + 'px'; });
  const node = h('div', { class: 'thread' }, log, h('div', { class: 'composer' }, clipBtn, picker, box, sendBtn), h('div', { class: 'composer-note' }, progress, state));
  box.addEventListener('paste', e => { const l = [...(e.clipboardData ? e.clipboardData.files : [])]; if (l.length && maxFile) { e.preventDefault(); sendFiles(l); } });
  node.addEventListener('dragover', e => { if (maxFile && e.dataTransfer && [...e.dataTransfer.types].includes('Files')) { e.preventDefault(); node.classList.add('drop'); } });
  node.addEventListener('dragleave', e => { if (!node.contains(e.relatedTarget)) node.classList.remove('drop'); });
  node.addEventListener('drop', e => { node.classList.remove('drop'); if (maxFile && e.dataTransfer.files.length) { e.preventDefault(); sendFiles(e.dataTransfer.files); } });
  load(true);
  const t = setInterval(() => load(false), 2000);
  onLeave(() => { alive = false; clearInterval(t); });
  return { node, focus: () => box.focus(), stop: () => { alive = false; clearInterval(t); } };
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
  const drawList = () => {
    clear(list);
    const online = devs.filter(d => d.approved && d.online && !convs.some(c => c.deviceId === d.id));
    const pick = h('select', { 'aria-label': 'Start a chat', onchange: e => { if (e.target.value) location.hash = '#/inbox/' + e.target.value; } },
      h('option', { value: '' }, 'Start a chat with…'), online.map(d => h('option', { value: d.id }, d.name)));
    list.append(h('div', { class: 'convhead' }, pick));
    if (!convs.length) list.append(h('p', { class: 'muted small-text', style: { padding: '14px 4px' } }, 'No conversations yet. They start when you write to a PC, or when someone uses Chat with support in the Helm tray.'));
    for (const c of convs) {
      list.append(h('a', { class: 'conv' + (c.deviceId === openId ? ' on' : '') + (c.unread ? ' unread' : ''), href: '#/inbox/' + c.deviceId },
        h('span', { class: 'statusdot' + (c.online ? ' on' : '') }),
        h('span', { class: 'cmain' }, h('b', null, c.name), h('span', { class: 'cprev' }, (c.last.from === 'admin' ? 'You: ' : '') + (c.last.text || (c.last.file ? c.last.file.name : '')))),
        h('span', { class: 'cside' }, h('span', { class: 'muted small-text' }, fmtAgo(c.last.at)), c.unread ? h('span', { class: 'count' }, String(c.unread)) : null)));
    }
  };
  const loadList = async () => {
    try { const r = await api('GET', '/api/chat'); if (my !== routeToken) return; convs = r.conversations || []; setChatCount(r.unread); drawList(); } catch (e) { /* ignore */ }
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
