'use strict';
/* Helm console: the direct route of the remote screen. The session starts and stays on the server's route (ws). Over it,
   the browser proposes a WebRTC data channel to the PC. When both reach each other directly the traffic moves there, and
   back when it breaks. The PC's side is internal/direct; the messages are described there. */
function directRoute(ws, opt) {
  const LAST = 1, TEXT = 2, CHUNK = 32768, TRIES = 6;
  let cur = null, tries = 0, over = false;
  const enc = new TextEncoder(), dec = new TextDecoder();
  const signal = o => { if (ws.readyState === 1) ws.send(JSON.stringify(Object.assign({ t: 'rtc' }, o))); };
  const fail = w => {
    if (!w || w.dead) return;
    w.dead = true; clearTimeout(w.timer);
    const used = w.using; w.using = false;
    try { w.pc.close(); } catch (e) { /* closed already */ }
    if (over) return;
    if (used) { signal({ id: w.id, off: true }); opt.changed(false); }
    setTimeout(start, 30000);
  };
  const receive = (w, buf) => {
    if (w.dead) return;
    const b = new Uint8Array(buf); if (!b.length) return;
    w.parts.push(b.subarray(1)); w.size += b.length - 1;
    if (!(b[0] & LAST)) return;
    let all = w.parts[0];
    if (w.parts.length > 1) { all = new Uint8Array(w.size); let o = 0; for (const p of w.parts) { all.set(p, o); o += p.length; } }
    w.parts = []; w.size = 0;
    const msg = b[0] & TEXT ? dec.decode(all) : all.slice().buffer;
    if (w.open) opt.message(msg); else w.early.push(msg); // what was sent over the server before the change comes first
  };
  // which way it is, straight or over the server's port: a better one may turn up while it is in use
  const name = async w => {
    if (w.dead || !w.using) return;
    try {
      const all = await w.pc.getStats(); let pair = null;
      all.forEach(s => { if (s.type === 'transport' && s.selectedCandidatePairId) pair = all.get(s.selectedCandidatePairId); });
      if (!pair) all.forEach(s => { if (s.type === 'candidate-pair' && (s.selected || (s.nominated && s.state === 'succeeded'))) pair = s; });
      const ends = pair ? [all.get(pair.localCandidateId), all.get(pair.remoteCandidateId)] : [];
      if (pair && w.using) opt.changed(true, ends.some(c => c && c.candidateType === 'relay') ? 'short route' : 'direct');
    } catch (e) { /* only a name */ }
    setTimeout(() => name(w), 5000);
  };
  async function start() {
    if (over || tries >= TRIES || ws.readyState !== 1 || (cur && !cur.dead) || !window.RTCPeerConnection) return;
    const w = cur = { id: ++tries, parts: [], size: 0, early: [], open: false, using: false, dead: false };
    try {
      w.pc = new RTCPeerConnection({ iceServers: opt.ice ? opt.ice() : [] }); // no outside service: only addresses both sides can reach, and the Helm server's own port when that is switched on
      w.dc = w.pc.createDataChannel('helm', { ordered: true }); w.dc.binaryType = 'arraybuffer';
      w.timer = setTimeout(() => { if (w.dc.readyState !== 'open') fail(w); }, 15000);
      w.dc.onopen = () => { if (w.dead || over) return; signal({ id: w.id, go: true }); w.using = true; opt.changed(true, 'direct'); name(w); };
      w.dc.onclose = w.dc.onerror = () => fail(w);
      w.dc.onmessage = ev => receive(w, ev.data);
      w.pc.onconnectionstatechange = () => { if (['failed', 'closed', 'disconnected'].includes(w.pc.connectionState)) fail(w); };
      await w.pc.setLocalDescription(await w.pc.createOffer());
      if (w.pc.iceGatheringState !== 'complete') await new Promise(r => { let t = setTimeout(r, 3000); w.pc.onicecandidate = e => { if (e.candidate && / typ relay /.test(e.candidate.candidate)) { clearTimeout(t); t = setTimeout(r, 400); w.pc.onicecandidate = null; } }; w.pc.onicegatheringstatechange = () => { if (w.pc.iceGatheringState === 'complete') { clearTimeout(t); r(); } }; });
      if (!w.dead) signal({ id: w.id, offer: w.pc.localDescription.sdp });
    } catch (e) { fail(w); }
  }
  return {
    start,
    // every message from the server goes through here; true means that it was about the route
    handle(m) {
      if (m.t !== 'rtc') return false;
      const w = cur; if (!w || w.id !== m.id || w.dead) return true;
      if (m.answer) w.pc.setRemoteDescription({ type: 'answer', sdp: m.answer }).catch(() => fail(w));
      else if (m.go) { w.open = true; const q = w.early; w.early = []; q.forEach(opt.message); }
      else if (m.off) fail(w);
      return true;
    },
    // true when the text was sent directly
    send(text) {
      const w = cur; if (!w || !w.using || w.dc.readyState !== 'open') return false;
      const b = enc.encode(text);
      try {
        for (let o = 0; ; o += CHUNK) {
          const part = b.subarray(o, o + CHUNK), last = o + CHUNK >= b.length, out = new Uint8Array(part.length + 1);
          out[0] = TEXT | (last ? LAST : 0); out.set(part, 1); w.dc.send(out);
          if (last) return true;
        }
      } catch (e) { fail(w); return false; }
    },
    // the PC's side has started again and knows nothing of the direct route in use: look for a new one with start
    reset() {
      const w = cur; cur = null; tries = 0;
      if (!w || w.dead) return;
      w.dead = true; clearTimeout(w.timer);
      try { w.pc.close(); } catch (e) { /* closed already */ }
      if (w.using) { w.using = false; opt.changed(false); }
    },
    close() { over = true; if (cur) fail(cur); },
  };
}
