'use strict';
/* Helm console: passkeys, maintenance, watched devices, and the settings for quiet hours, the outside alarm and backup copies. */

// ---------- passkeys ----------
const b64uTo = s => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0));
const toB64u = b => { let s = ''; for (const x of new Uint8Array(b)) s += String.fromCharCode(x); return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); };
const passkeysWork = () => !!(window.PublicKeyCredential && navigator.credentials && window.isSecureContext && !/^[\d.]+$|:/.test(location.hostname));
const passkeyError = e => e && (e.name === 'NotAllowedError' || e.name === 'AbortError') ? new Error('cancelled') : e && e.name === 'InvalidStateError' ? new Error('This device already has a passkey for Helm Cloud.') : e;
// Asks the device for a passkey and returns the signed answer for the server.
async function passkeyAnswer(o) {
  let c;
  try {
    c = await navigator.credentials.get({ publicKey: { challenge: b64uTo(o.challenge), rpId: o.rpId, userVerification: 'required', timeout: 120000,
      allowCredentials: (o.allow || []).map(id => ({ type: 'public-key', id: b64uTo(id) })) } });
  } catch (e) { throw passkeyError(e); }
  const r = c.response;
  return { id: toB64u(c.rawId), clientData: toB64u(r.clientDataJSON), authData: toB64u(r.authenticatorData), signature: toB64u(r.signature), userHandle: r.userHandle ? toB64u(r.userHandle) : '' };
}
async function passkeySignIn() {
  const a = await rawFetch('POST', '/api/passkey/challenge', {});
  if (!a.res.ok) throw new Error((a.data && a.data.error) || 'Sign-in failed');
  const { res, data } = await rawFetch('POST', '/api/passkey/login', await passkeyAnswer(a.data));
  if (!res.ok) throw new Error((data && data.error) || 'Sign-in failed');
  return data;
}
// Confirms a sensitive action. It returns false when this account has no passkey for this address.
async function passkeyStepUp() {
  const a = await rawFetch('POST', '/api/account/passkeys/stepup', {});
  if (!a.res.ok) throw new Error((a.data && a.data.error) || 'Could not confirm');
  if (!a.data.allow.length) return false;
  const { res, data } = await rawFetch('POST', '/api/account/passkeys/stepup', await passkeyAnswer(a.data));
  if (!res.ok) throw new Error((data && data.error) || 'Could not confirm');
  return true;
}
function deviceGuess() {
  const u = navigator.userAgent;
  return /iPhone/.test(u) ? 'iPhone' : /iPad/.test(u) ? 'iPad' : /Android/.test(u) ? 'Android phone' : /Mac/.test(u) ? 'Mac' : /Windows/.test(u) ? 'Windows PC' : 'This device';
}
function passkeyPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async v => {
    if (!v) try { v = await api('GET', '/api/account/passkeys'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const add = actionButton('Add a passkey', async () => {
      const name = h('input', { type: 'text', maxLength: 60, value: deviceGuess() });
      if (!await modal('Add a passkey', h('div', { class: 'stack' }, h('p', { class: 'muted', style: { margin: 0 } }, 'Your device asks for your fingerprint, face or PIN next. Give the passkey a name so you recognise it later.'), h('label', { class: 'field' }, h('span', null, 'Name'), name)),
        [{ label: 'Cancel', value: false }, { label: 'Continue', value: true, cls: 'primary' }])) return;
      const o = await api('POST', '/api/account/passkeys/begin', {});
      let c;
      try {
        c = await navigator.credentials.create({ publicKey: { challenge: b64uTo(o.challenge), rp: { id: o.rpId, name: 'Helm Cloud' }, user: { id: b64uTo(o.userId), name: o.user, displayName: o.displayName },
          pubKeyCredParams: o.algs.map(alg => ({ type: 'public-key', alg })), excludeCredentials: o.exclude.map(id => ({ type: 'public-key', id: b64uTo(id) })), timeout: 120000, attestation: 'none',
          authenticatorSelection: { residentKey: 'required', requireResidentKey: true, userVerification: 'required' } } });
      } catch (e) { throw passkeyError(e); }
      const r = await api('POST', '/api/account/passkeys', { name: name.value, clientData: toB64u(c.response.clientDataJSON), attestation: toB64u(c.response.attestationObject) });
      toast('Passkey added. Use it the next time you sign in.', 'ok'); draw(r);
    }, 'primary');
    clear(box).append(
      h('p', { class: 'muted', style: { margin: 0 } }, 'Sign in and confirm sensitive changes with your fingerprint, face or device PIN. No password or code to type. Your password and authenticator keep working.'),
      v.passkeys.length ? h('div', { class: 'stack', style: { gap: '10px' } }, v.passkeys.map(p => h('div', { class: 'row spread', style: { flexWrap: 'nowrap' } },
        h('div', null, h('b', null, p.name), h('div', { class: 'muted small-text' }, 'Added ' + fmtAgo(p.created) + (isZero(p.lastUsed) ? ' · not used yet' : ' · last used ' + fmtAgo(p.lastUsed)) + (p.rp !== v.address ? ' · works only at ' + p.rp : ''))),
        actionButton('Remove', async () => { if (await confirmDialog('Remove the passkey "' + p.name + '"? It can no longer be used to sign in. Delete it from the device or password manager too.', 'Remove', true)) draw(await api('DELETE', '/api/account/passkeys/' + encodeURIComponent(p.id))); }, 'small')))) : null,
      passkeysWork() && v.address ? h('div', null, add) : h('div', { class: 'notice' }, 'Passkeys need the console\'s own https address and a browser that supports them. Open the console by its name, not by an IP address.'));
  };
  draw();
  return panel('Passkeys', 'Fingerprint, face or PIN instead of a password', null, box);
}

// ---------- maintenance ----------
async function maintenanceDialog(dev) {
  const cur = dev.maintenance;
  if (cur) { await api('POST', `/api/devices/${dev.id}/maintenance`, { on: false }); toast('Maintenance is over for ' + dev.name, 'ok'); return true; }
  const len = h('select', null, [[1, '1 hour'], [2, '2 hours'], [4, '4 hours'], [8, '8 hours'], [24, '1 day'], [72, '3 days'], [168, '1 week'], [0, 'Until I switch it off']].map(([v, l]) => h('option', { value: v, selected: v === 2 }, l)));
  const note = h('input', { type: 'text', maxLength: 120, placeholder: 'e.g. New disk (optional)' });
  const ok = await modal('Maintenance for ' + dev.name, h('div', { class: 'stack' }, h('p', { class: 'muted', style: { margin: 0 } }, 'Helm raises no alerts for this PC until then. Requests for support still reach you, and everything else keeps working.'),
    h('label', { class: 'field' }, h('span', null, 'For'), len), h('label', { class: 'field' }, h('span', null, 'Reason'), note)), [{ label: 'Cancel', value: false }, { label: 'Start maintenance', value: true, cls: 'primary' }]);
  if (!ok) return false;
  await api('POST', `/api/devices/${dev.id}/maintenance`, { on: true, hours: Number(len.value), note: note.value.trim() });
  toast('No alerts for ' + dev.name + ' during maintenance', 'ok'); return true;
}
const maintenanceNotice = m => m ? h('div', { class: 'notice', style: { marginTop: '10px' } }, h('b', null, 'In maintenance'), isZero(m.until) ? ' until it is switched off' : ' until ' + fmtShort(m.until), m.note ? ': ' + m.note : '', '. No alerts are raised for this PC.') : null;

// Why a PC is offline, or why it was the last time.
function awayNotice(dev) {
  const a = dev.away || {};
  if (!dev.online && dev.approved) return h('div', { class: 'notice warn', style: { marginTop: '10px' } }, h('b', null, 'Offline since ' + fmtAgo(dev.lastSeen) + '. '), a.now || 'Commands work again when it reconnects.',
    a.tips && a.tips.length ? h('ul', { style: { margin: '6px 0 0', paddingLeft: '20px' } }, a.tips.map(t => h('li', null, t))) : null);
  if (dev.online && a.last && !isZero(a.to) && Date.now() - new Date(a.to) < 864e5) return h('div', { class: 'muted small-text', style: { marginTop: '8px' }, title: a.note || '' }, 'Was offline ' + fmtShort(a.from) + ' to ' + fmtShort(a.to) + ': ' + a.last);
  return null;
}

// ---------- settings: quiet hours ----------
function quietPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async v => {
    if (!v) try { v = await api('GET', '/api/settings/quiet'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const on = toggle(v.enabled), from = h('input', { type: 'time', value: v.from || '22:00' }), to = h('input', { type: 'time', value: v.to || '07:00' });
    clear(box).append(
      h('div', { class: 'row spread' }, h('span', null, 'Hold messages back at night'), on),
      h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'From'), from), h('label', { class: 'field' }, h('span', null, 'To'), to)),
      h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Critical alerts always come through. The rest waits and reaches you as one message in the morning. Your server\'s clock says ' + v.serverTime + ' (' + v.zone + ').'),
      v.now ? h('div', { class: 'notice' }, 'It is quiet now' + (v.waiting ? ', with ' + plural(v.waiting, 'message') + ' waiting.' : '.')) : null,
      h('div', null, actionButton('Save quiet hours', async () => { const r = await api('PUT', '/api/settings/quiet', { enabled: on.querySelector('input').checked, from: from.value, to: to.value }); toast('Quiet hours saved', 'ok'); draw(r && r.from ? r : null); }, 'primary')));
  };
  draw();
  return panel('Quiet hours', 'Sleep through what can wait', null, box);
}

// ---------- settings: outside alarm ----------
function outsideAlarmPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async v => {
    if (!v) try { v = await api('GET', '/api/settings/outside-alarm'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const on = toggle(v.enabled), link = h('input', { type: 'url', maxLength: 500, value: v.url, placeholder: 'https://hc-ping.com/…', autocomplete: 'off', spellcheck: false });
    clear(box).append(
      h('p', { class: 'muted', style: { margin: 0 } }, 'Helm cannot tell you that Helm itself is down. A free service outside your network can: Helm reports to it every few minutes, and when the reports stop, because of a power cut, a broken router or a failed SD card, that service messages you.'),
      h('details', null, h('summary', null, 'How to set it up (2 minutes)'), h('ol', { style: { margin: '8px 0 0', paddingLeft: '20px' } },
        h('li', null, 'Make a free account at ', h('a', { href: 'https://healthchecks.io', target: '_blank', rel: 'noopener noreferrer' }, 'healthchecks.io'), ' (or a similar service that watches for regular visits to a link).'),
        h('li', null, 'Add a check with a period of 5 minutes and a grace time of 10 minutes, and choose there how it should reach you.'),
        h('li', null, 'Copy its ping link into the box below, switch this on and save.'))),
      h('div', { class: 'row spread' }, h('span', null, 'Report to an outside service'), on),
      h('label', { class: 'field' }, h('span', null, 'Ping link'), link, h('span', { class: 'hint' }, 'Only a visit to this link is sent, nothing about you or your PCs.')),
      v.enabled ? h('div', { class: 'notice ' + (v.err ? 'bad' : 'ok') }, v.err ? 'The last report failed: ' + v.err : isZero(v.lastOk) ? 'The first report is on its way.' : 'Working. Last report ' + fmtAgo(v.lastOk) + '.') : null,
      h('div', null, actionButton('Save outside alarm', async () => { const r = await api('PUT', '/api/settings/outside-alarm', { enabled: on.querySelector('input').checked, url: link.value.trim() }); toast('Saved', 'ok'); draw(r && 'url' in r ? r : null); }, 'primary')));
  };
  draw();
  return panel('Outside alarm', 'Know when Helm itself is down', null, box);
}

// ---------- settings: shorter route for remote screens ----------
// Tries the port from this browser: how long the server takes to answer over it, or -1.
async function tryShortRoute(ice) {
  if (!window.RTCPeerConnection || !ice.length) return -1;
  const pc = new RTCPeerConnection({ iceServers: ice, iceTransportPolicy: 'relay' });
  try {
    return await new Promise(async res => {
      const t0 = performance.now(); setTimeout(() => res(-1), 8000);
      pc.onicecandidate = e => { if (e.candidate && / typ relay /.test(e.candidate.candidate)) res(performance.now() - t0); };
      pc.createDataChannel('x'); await pc.setLocalDescription(await pc.createOffer());
    });
  } catch (e) { return -1; } finally { pc.close(); }
}
function shortRoutePanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async (v, checked) => {
    if (!v) try { v = await api('GET', '/api/settings/short-route'); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const on = toggle(v.enabled), router = toggle(v.enabled ? v.router : true);
    const port = h('input', { type: 'number', min: 1024, max: 65535, value: v.port, inputMode: 'numeric' });
    const addr = h('input', { type: 'text', maxLength: 253, value: v.address, placeholder: v.public && v.publicFrom !== 'you' ? v.public + ' (found by itself)' : 'found by itself', autocomplete: 'off', spellcheck: false });
    const state = () => {
      if (!v.enabled) return null;
      if (v.err) return h('div', { class: 'notice bad' }, v.err);
      if (v.behind) return h('div', { class: 'notice bad' }, h('b', null, 'Your router is not directly on the internet. '), 'Its own address is ' + v.routerIP + ', so another router or your provider sits in front of it, and a port opened here cannot be reached from outside. Open the port on the router in front too, or ask your provider for a public IPv4 address. Remote screens work as before meanwhile.');
      if (v.router && v.routerErr) return h('div', { class: 'notice warn' }, h('b', null, 'Helm could not open the port. '), cap(v.routerErr) + '. Open it by hand with the steps above, switch “Let Helm open the port” off, save, and press Check the route.');
      if (!v.public) return h('div', { class: 'notice warn' }, 'Helm could not find out your address on the internet. Enter it above.');
      return h('div', { class: 'notice' }, h('b', null, 'On. '), 'Meeting point: ', h('code', null, v.public + ':' + v.port), v.router ? '. The router has opened the port.' : '.', v.bytes ? ' ' + fmtBytes(v.bytes) + ' passed on since the server started.' : '');
    };
    const result = h('div', { class: 'stack', 'aria-live': 'polite' });
    if (checked) {
      const c = checked, away = c.pcs.filter(p => !p.here), good = away.filter(p => p.ms), ms = n => (n < 10 ? n.toFixed(1) : Math.round(n)) + ' ms';
      const works = good.length > 0;
      result.append(h('div', { class: 'notice ' + (works ? 'ok' : away.some(p => !p.old) ? 'bad' : 'warn') }, works ? h('b', null, 'It works from outside.') : away.some(p => !p.old) ? h('span', null, h('b', null, 'Nobody outside reaches the port. '), 'Check the port on the router, and a firewall on the server.')
        : h('span', null, h('b', null, 'Not proven yet. '), 'No PC outside the server\'s own network could try it. Check again when one is online.')),
      h('div', { class: 'stack', style: { gap: '8px' } }, h('div', { class: 'row spread' }, h('span', null, 'This browser'), h('span', { class: 'muted' }, c.mine < 0 ? 'no answer' : 'reaches it')),
        c.pcs.map(p => h('div', { class: 'row spread' }, h('span', null, p.name), h('span', { class: 'muted' }, p.ms ? 'answers in ' + ms(p.ms) + (p.here ? ' · same network as the server' : '') : p.old ? 'needs the newest agent first' : p.here ? 'no answer from inside your own network' : p.err || 'no answer')))));
    }
    clear(box).append(
      h('p', { class: 'muted', style: { margin: 0 } }, 'Remote screens go through the web address of your Helm server. With Tailscale Funnel that is a detour, and every click waits for it. Switch this on and the picture takes one open port of your own server instead, or goes straight from the PC to you when both sides manage that. If neither works, the session stays on the usual way.'),
      h('div', { class: 'row spread' }, h('span', null, 'Use the shorter route'), on),
      h('div', { class: 'row spread', style: { flexWrap: 'nowrap' } }, h('span', null, 'Let Helm open the port on the router', h('div', { class: 'muted small-text' }, 'Works with routers that have UPnP or NAT-PMP switched on.')), router),
      h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'UDP port'), port), h('label', { class: 'field' }, h('span', null, 'Your address on the internet'), addr)),
      h('details', { open: !!(v.enabled && v.router && v.routerErr) }, h('summary', null, 'Open the port by hand'), h('ol', { style: { margin: '8px 0 0', paddingLeft: '20px' } },
        h('li', null, 'Open your router\'s settings page and find “Port forwarding” (also called “NAT” or “Virtual server”).'),
        h('li', null, 'Add a rule: protocol ', h('b', null, 'UDP'), ', outside port ', h('code', null, String(v.port)), ', inside port ', h('code', null, String(v.port)), ', to ', v.lan ? h('span', null, 'the address ', h('code', null, v.lan)) : 'the address of the Helm server', '.'),
        h('li', null, 'Give the server a fixed address in the router (“DHCP reservation”), so the rule keeps pointing to it.'),
        h('li', null, 'Come back here and press Check the route.'))),
      h('p', { class: 'muted small-text', style: { margin: 0 } }, 'The port lets in only the two sides of a remote screen that you have opened, with a password made for that session. It leads nowhere else in your network, and the picture stays encrypted between the PC and you.'),
      state(),
      h('div', { class: 'row' }, actionButton('Save', async () => {
        const body = { enabled: on.querySelector('input').checked, router: router.querySelector('input').checked, port: Number(port.value), address: addr.value.trim() };
        if (body.enabled) await ensureStepUp();
        const r = await api('PUT', '/api/settings/short-route', body); toast('Saved', 'ok'); draw(r);
      }, 'primary'), v.enabled && !v.err ? actionButton('Check the route', async () => {
        const c = await api('POST', '/api/settings/short-route/check', {}); c.mine = await tryShortRoute(c.ice); draw(null, c);
      }) : null), result);
  };
  draw();
  return panel('Shorter route', 'A faster remote screen, over one port of your own', null, box);
}

// ---------- settings: backup copies ----------
function backupCopyPanel() {
  const box = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  const draw = async v => {
    let devs;
    try { [v, devs] = await Promise.all([v || api('GET', '/api/settings/backup-copy'), getDevices()]); } catch (e) { clear(box).append(h('div', { class: 'notice bad' }, e.message)); return; }
    devs = devs.filter(d => d.approved);
    const on = toggle(v.enabled), sh = v.share || {};
    let where = v.share ? 'share' : v.folder ? 'folder' : 'pc';
    const chosen = new Set(v.devices || []);
    const pick = h('div', { class: 'pills' }, devs.map(d => {
      const b = h('button', { type: 'button', class: 'pill' + (chosen.has(d.id) ? ' on' : ''), 'aria-pressed': String(chosen.has(d.id)) }, d.name);
      b.addEventListener('click', () => {
        if (!chosen.has(d.id) && chosen.size >= v.maxPcs) { toast('Choose up to ' + v.maxPcs + ' PCs', 'bad'); return; }
        chosen.has(d.id) ? chosen.delete(d.id) : chosen.add(d.id); b.classList.toggle('on', chosen.has(d.id)); b.setAttribute('aria-pressed', String(chosen.has(d.id)));
      });
      return b;
    }));
    const folder = h('input', { type: 'text', maxLength: 240, value: v.folder || '', placeholder: 'e.g. C:\\Users\\you\\OneDrive\\Helm', spellcheck: false });
    const addr = h('input', { type: 'text', maxLength: 240, value: sh.address || '', placeholder: '\\\\nas\\backups\\helm', spellcheck: false, autocomplete: 'off' });
    const user = h('input', { type: 'text', maxLength: 120, value: sh.user || '', autocomplete: 'off', placeholder: 'user name on the share' });
    const pass = h('input', { type: 'password', autocomplete: 'new-password', placeholder: sh.passSet ? '•••••••• (saved; leave blank to keep)' : '' });
    const p1 = h('input', { type: 'password', autocomplete: 'new-password', placeholder: v.passSet ? '•••••••• (saved; leave blank to keep)' : 'at least 12 characters' }), p2 = h('input', { type: 'password', autocomplete: 'new-password' });
    const secs = { pc: h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Each chosen PC keeps the copies in a folder of Helm\'s own: ' + v.defaults.windows + ' on Windows, ' + v.defaults.darwin + ' on a Mac.'),
      folder: h('label', { class: 'field' }, h('span', null, 'Folder on the chosen PC'), folder, h('span', { class: 'hint' }, 'Choose a folder that OneDrive, Google Drive, Dropbox or iCloud keeps in sync, and the copy goes to the cloud by itself. A folder on another drive or a USB disk works too.')),
      share: h('div', { class: 'stack' }, h('label', { class: 'field' }, h('span', null, 'Address of the shared drive'), addr, h('span', { class: 'hint' }, 'Like \\\\nas\\backups\\helm or smb://nas/backups/helm. The chosen PCs must be on the same network; Helm uses the first one that is online.')),
        h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'User name'), user), h('label', { class: 'field' }, h('span', null, 'Password'), pass))) };
    const opts = h('div', { class: 'seg' }), who = h('span');
    const sync = () => {
      clear(opts).append([['pc', 'On a PC'], ['folder', 'Synced or own folder'], ['share', 'Shared drive (NAS)']].map(([k, l]) => h('button', { type: 'button', class: where === k ? 'on' : '', 'aria-pressed': String(where === k), onclick: () => { where = k; sync(); } }, l)));
      for (const k in secs) secs[k].classList.toggle('hidden', k !== where);
      who.textContent = where === 'share' ? 'PCs that bring the copy there (up to ' + v.maxPcs + ')' : 'PCs that keep a copy (up to ' + v.maxPcs + ')';
    };
    sync();
    const name = id => id === 'share' ? 'Shared drive' : (devs.find(d => d.id === id) || {}).name || 'Removed PC';
    const states = Object.entries(v.state || {}).filter(([k]) => v.share ? k === 'share' : (v.devices || []).includes(k));
    clear(box).append(
      h('p', { class: 'muted', style: { margin: 0 } }, 'Backups stay on the Helm server, so they are lost when its disk fails. Switch this on and every daily backup is also stored somewhere else, locked with a passphrase only you know.'),
      h('div', { class: 'row spread' }, h('span', null, 'Keep a copy somewhere else'), on),
      h('div', { class: 'field' }, h('span', null, 'Where'), opts), secs.pc, secs.folder, secs.share,
      h('div', { class: 'field' }, who, devs.length ? pick : h('span', { class: 'muted' }, 'Add a PC first.')),
      h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'Passphrase'), p1), h('label', { class: 'field' }, h('span', null, 'Repeat it'), p2)),
      h('div', { class: 'notice warn' }, h('b', null, 'Write the passphrase down somewhere safe, not only on this server. '), 'Nobody can open the copies without it, and it cannot be recovered.'),
      v.enabled ? states.map(([k, s]) => h('div', { class: 'notice ' + (s.err ? 'bad' : isZero(s.at) ? '' : 'ok') }, h('b', null, name(k) + ': '), s.err ? s.err + (isZero(s.at) ? '' : ' Last good copy ' + fmtAgo(s.at) + '.') : isZero(s.at) ? 'no copy yet' : 'copied ' + fmtAgo(s.at) + ', read back and compared.', s.path ? h('div', { class: 'mono small-text', style: { overflowWrap: 'anywhere' } }, s.path) : null)) : null,
      v.enabled && !states.length ? h('div', { class: 'notice' }, 'The first copy is made within ten minutes.') : null,
      h('div', { class: 'row' }, actionButton('Save backup copies', async () => {
        if (p1.value !== p2.value) throw new Error('The two passphrases do not match.');
        const body = { enabled: on.querySelector('input').checked, devices: [...chosen], folder: where === 'folder' ? folder.value.trim() : '', passphrase: p1.value, share: where === 'share' ? { address: addr.value.trim(), user: user.value.trim(), pass: pass.value } : null };
        if (body.enabled && where === 'folder' && !body.folder) throw new Error('Type the folder first.');
        await api('PUT', '/api/settings/backup-copy', body); toast('Saved', 'ok'); draw();
      }, 'primary'), v.enabled ? actionButton('Copy now', async () => { await api('POST', '/api/settings/backup-copy/now', {}); toast('Copied and checked', 'ok'); draw(); }) : null),
      h('p', { class: 'muted small-text', style: { margin: 0 } }, 'The newest ' + v.keep + ' copies are kept. To get one back, press Upload a backup above, also on a brand-new Helm server, and type the passphrase.'));
  };
  draw();
  return panel('Backup copies', 'A second, encrypted copy away from the server', null, box);
}

// Uploads a backup, asking for the passphrase when it is an encrypted copy.
async function uploadBackup(f) {
  await ensureStepUp();
  let phrase = null;
  for (;;) {
    const headers = { 'X-CSRF-Token': S.csrf, 'Content-Type': 'application/octet-stream' };
    if (phrase !== null) headers['X-Helm-Passphrase'] = btoa(String.fromCharCode(...new TextEncoder().encode(phrase)));
    const res = await fetch('/api/backups/upload', { method: 'POST', credentials: 'same-origin', headers, body: f });
    const d = await res.json().catch(() => ({}));
    if (res.ok) return true;
    if (!(res.status === 422 && d.error === 'passphrase_required')) { if (phrase === null) throw new Error(d.error || 'upload failed'); toast(d.error || 'upload failed', 'bad'); }
    const p = h('input', { type: 'password', autocomplete: 'off' });
    if (!await modal('This copy is encrypted', h('div', { class: 'stack' }, h('p', { class: 'muted', style: { margin: 0 } }, 'Type the passphrase you chose for backup copies.'), h('label', { class: 'field' }, h('span', null, 'Passphrase'), p)), [{ label: 'Cancel', value: false }, { label: 'Open', value: true, cls: 'primary' }])) return false;
    phrase = p.value;
  }
}

// ---------- watched devices ----------
const WATCH_KINDS = [['any', 'It answers at all (router, printer, camera…)'], ['port', 'A service on it answers (a port)'], ['web', 'A web page opens']];
async function watchDialog(x) {
  const r = Object.assign({ name: '', host: '', kind: 'any', port: 80, url: '', source: '', everyMin: 5, severity: 'warning', enabled: true }, x);
  const devs = (await getDevices().catch(() => [])).filter(d => d.approved);
  const sel = (opts, val) => h('select', null, opts.map(([v, l]) => h('option', { value: v, selected: String(v) === String(val) }, l)));
  const name = h('input', { type: 'text', maxLength: 80, value: r.name, placeholder: 'e.g. Office printer' }), kind = sel(WATCH_KINDS, r.kind);
  const host = h('input', { type: 'text', maxLength: 250, value: r.host, placeholder: '192.168.1.50', spellcheck: false, autocomplete: 'off' });
  const port = h('input', { type: 'number', min: 1, max: 65535, value: r.port || 80, style: { width: '7em' } }), url = h('input', { type: 'url', maxLength: 500, value: r.url, placeholder: 'https://192.168.1.2/' });
  const source = sel([['', 'Choose…']].concat(devs.map(d => [d.id, d.name + (d.online ? '' : ' (offline now)')]), [['server', 'The Helm server itself']]), r.source);
  const every = sel([[1, 'every minute'], [5, 'every 5 minutes'], [15, 'every 15 minutes'], [60, 'every hour']].concat([1, 5, 15, 60].includes(r.everyMin) ? [] : [[r.everyMin, 'every ' + r.everyMin + ' minutes']]), r.everyMin);
  const sev = sel([['info', 'Information'], ['warning', 'Warning'], ['critical', 'Critical']], r.severity);
  const fHost = h('label', { class: 'field' }, h('span', null, 'Its address (IP or name)'), host), fPort = h('label', { class: 'field' }, h('span', null, 'Port'), port), fURL = h('label', { class: 'field' }, h('span', null, 'Web address'), url);
  const sync = () => { fHost.classList.toggle('hidden', kind.value === 'web'); fURL.classList.toggle('hidden', kind.value !== 'web'); fPort.classList.toggle('hidden', kind.value !== 'port'); };
  kind.addEventListener('change', sync); sync();
  const ok = await modal(r.id ? 'Edit watched device' : 'Watch a device', h('div', { class: 'stack' },
    h('label', { class: 'field' }, h('span', null, 'Name'), name), h('label', { class: 'field' }, h('span', null, 'Check that'), kind), fHost, fPort, fURL,
    h('label', { class: 'field' }, h('span', null, 'Checked by'), source, h('span', { class: 'hint' }, 'A PC on the same network as the device, best one that is always on. While that PC is off, the device cannot be checked and no alert is raised.')),
    h('div', { class: 'grid two' }, h('label', { class: 'field' }, h('span', null, 'How often'), every), h('label', { class: 'field' }, h('span', null, 'How serious'), sev))),
  [{ label: 'Cancel', value: false }, { label: 'Save', value: true, cls: 'primary' }]);
  if (!ok) return false;
  const out = { name: name.value.trim(), host: host.value.trim(), kind: kind.value, port: Number(port.value) || 0, url: url.value.trim(), source: source.value, everyMin: Number(every.value), severity: sev.value, enabled: r.enabled };
  try { await api(r.id ? 'PUT' : 'POST', '/api/watches' + (r.id ? '/' + r.id : ''), out); toast('Saved. The first check takes a few seconds.', 'ok'); return true; }
  catch (e) { if (e.message === 'cancelled') return false; toast(e.message, 'bad'); return watchDialog(Object.assign({}, r, out)); }
}
function watchPanel() {
  const host = h('div', { class: 'panel flush', style: { marginTop: '16px' } });
  const load = async () => {
    let list, devs;
    try { [list, devs] = await Promise.all([api('GET', '/api/watches').then(r => r.watches), getDevices().catch(() => [])]); } catch (e) { clear(host).append('Could not load the watched devices: ' + e.message); return; }
    const by = id => id === 'server' ? 'the Helm server' : (devs.find(d => d.id === id) || {}).name || 'a removed PC';
    const chip = x => !x.enabled ? h('span', { class: 'chip plain' }, 'Off') : h('span', { class: 'chip ' + ({ up: 'ok', down: 'bad' }[x.state] || 'warn') }, { up: 'Answers', down: 'No answer', unknown: 'Not checked' }[x.state] || 'Checking…');
    const row = x => h('div', { class: 'finding', style: { gridTemplateColumns: '1fr auto' } },
      h('div', null, h('div', { class: 'ft' }, x.name, ' ', chip(x)),
        h('div', { class: 'fd' }, [x.kind === 'web' ? x.url : x.host + (x.kind === 'port' ? ' port ' + x.port : ''), 'checked by ' + by(x.source), x.state === 'up' && !isZero(x.since) ? 'up since ' + fmtShort(x.since) : x.state === 'down' ? 'down since ' + fmtShort(x.since) : null, isZero(x.checked) ? null : 'last check ' + fmtAgo(x.checked) + (x.state === 'up' ? ' (' + x.ms + ' ms)' : '')].filter(Boolean).join(' · ')),
        x.enabled && x.state === 'unknown' ? h('div', { class: 'muted small-text' }, by(x.source) + ' is offline or has an older agent, so this cannot be checked now.') : x.err && x.state === 'down' ? h('div', { class: 'muted small-text' }, cap(x.err)) : null),
      h('div', { class: 'row tight' }, x.enabled ? actionButton('Check now', async () => { await api('POST', `/api/watches/${x.id}/check`, {}); load(); }, 'small') : null,
        actionButton(x.enabled ? 'Switch off' : 'Switch on', async () => { await api('PUT', '/api/watches/' + x.id, Object.assign({}, x, { enabled: !x.enabled })); load(); }, 'small'),
        h('button', { class: 'small', onclick: async () => { if (await watchDialog(x)) load(); } }, 'Edit'),
        actionButton('Delete', async () => { if (await confirmDialog('Stop watching "' + x.name + '"?', 'Delete', true)) { await api('DELETE', '/api/watches/' + x.id); load(); } }, 'small')));
    clear(host).append(h('div', { class: 'phead' }, h('h3', null, 'Watched devices'), h('button', { class: 'primary small', onclick: async () => { if (await watchDialog({})) load(); } }, 'Watch a device')),
      list.length ? list.map(row) : emptyState('📡', 'Nothing watched yet', 'Routers, printers, storage boxes, cameras and web pages have no Helm agent, but a PC near them can check that they answer. You get an alert when one stops.'));
  };
  load(); every(20000, load);
  return host;
}
