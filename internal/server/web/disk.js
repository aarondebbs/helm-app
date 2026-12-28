'use strict';
/* Helm console: disk encryption and recovery keys. A key is only fetched when someone asks to see it, and leaves the page
   with the dialog that shows it. */

const DISK_NAME = { bitlocker: 'BitLocker', filevault: 'FileVault', luks: 'LUKS' };
const diskTech = v => DISK_NAME[v.disk.kind] || { windows: 'BitLocker', darwin: 'FileVault', linux: 'LUKS' }[v.os] || 'Encryption';
const mayAct = () => S.role !== 'viewer';

// What to say about a disk: [heading, explanation, tone]
function diskSays(v) {
  const d = v.disk, t = diskTech(v), pct = d.percent ? ' ' + d.percent + '% done.' : '';
  if (!v.known) return ['Not known yet', v.online ? 'This PC has not answered yet. If it stays like this, its agent needs an update (Settings, Updates).' : 'The PC is offline. Helm asks it when it is back.', ''];
  switch (d.state) {
    case 'on': return v.os === 'linux' ? ['Encrypted', 'The system drive is encrypted with LUKS. Helm does not hold its passphrase.', 'ok']
      : v.keyReady ? ['Encrypted', 'The recovery key is stored in Helm.', 'ok']
        : ['Encrypted, no recovery key stored', v.os === 'darwin' ? 'macOS does not show the key of a Mac that was already encrypted. Enter it here if you have it.' : 'Windows has no recovery key for this drive, or has not sent it yet.', 'warn'];
    case 'encrypting': return ['Encrypting', 'The PC can be used as usual.' + pct, 'run'];
    case 'decrypting': return ['Being decrypted', 'Someone turned encryption off at the PC.' + pct, 'warn'];
    case 'restart': return ['Starts after a restart', 'The recovery key is stored. Windows tests the security chip at the next restart and then starts to encrypt.', 'run'];
    case 'waiting': return ['Waiting for the person at the Mac', 'macOS asks for their password when they next sign out or in. Then it encrypts, and Helm stores the key.', 'run'];
    case 'paused': return ['Encrypted, but protection is off', 'The drive opens without a key until protection is turned back on at the PC, in the BitLocker settings.', 'warn'];
    case 'off': return ['Not encrypted', d.why || 'Whoever takes the drive out can read everything on it.', v.os === 'linux' ? '' : 'warn'];
  }
  return ['Cannot be read', d.why || 'The PC did not say why.', ''];
}

// A BitLocker screen shows the whole ID, but the first eight characters are enough to compare.
const keyShort = k => (k.kind === 'filevault' ? 'FileVault key' : 'Key ID ' + k.id.slice(0, 8));

async function showDiskKey(dev, k) {
  const r = await api('POST', '/api/devices/' + dev.id + '/disk/key', { ref: k.ref });
  const groups = r.key.split('-');
  await modal('Recovery key for ' + dev.name, h('div', { class: 'stack' },
    k.kind === 'filevault' ? h('p', { class: 'muted', style: { margin: 0 } }, 'On the Mac\u2019s sign-in screen, choose the question mark or type a wrong password three times, then enter this key.')
      : h('p', { class: 'muted', style: { margin: 0 } }, 'Check that the blue screen shows the key ID ', h('b', { class: 'mono' }, r.id.slice(0, 8)), ', then type these digits.'),
    k.gone ? h('div', { class: 'notice warn' }, 'This key was replaced ' + fmtAgo(k.gone) + '. It opens only an older copy of the drive.') : null,
    h('div', { class: 'diskkey', 'aria-label': 'Recovery key' }, groups.map(g => h('span', null, g))),
    h('div', null, copyButton(() => r.key, 'Copy the key')),
    k.kind === 'bitlocker' && !k.gone ? h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Helm replaces this key by a new one once the PC is back online. This viewing is in the activity log.')
      : h('p', { class: 'muted small-text', style: { margin: 0 } }, 'This viewing is in the activity log.')));
}

function keyList(dev, keys) {
  const row = k => h('div', { class: 'keyrow' }, h('div', null, h('b', null, keyShort(k)), k.typed && !k.checked ? h('span', { class: 'badge' }, 'not checked') : null,
    h('div', { class: 'muted small-text' }, (k.gone ? 'Replaced ' + fmtAgo(k.gone) : 'Stored ' + fmtAgo(k.stored)) + (k.viewed ? ' \u00b7 seen by ' + k.viewedBy + ' ' + fmtAgo(k.viewed) : ''))),
  mayAct() ? actionButton('Show key', async () => { await showDiskKey(dev, k); window.dispatchEvent(new CustomEvent('helm-disk-refresh')); }, 'small') : null);
  const now = keys.filter(k => !k.gone), old = keys.filter(k => k.gone);
  return [now.map(row), old.length ? h('details', { class: 'cves' }, h('summary', null, plural(old.length, 'older key')), old.map(row)) : null];
}

async function encryptDisk(v) {
  const mac = v.os === 'darwin';
  const ok = await modal((mac ? 'Turn on FileVault on ' : 'Turn on BitLocker on ') + v.name, h('div', { class: 'stack' },
    h('p', { style: { margin: 0 } }, mac ? 'The person at the Mac is asked for their password when they next sign out or in. macOS then encrypts the drive while they work, and Helm stores the recovery key.'
      : 'Helm makes a recovery key and stores it here first. Windows then tests the security chip at the next restart and encrypts the system drive while the PC is in use.'),
    v.server ? h('div', { class: 'notice warn' }, 'This is a server. If its hardware changes, it stops at the recovery screen after a restart, and everyone who uses it waits until someone types the key there.') : null),
  [{ label: 'Cancel', value: false }, { label: 'Turn on', value: true, cls: 'primary' }]);
  if (!ok) return;
  await runCmd(v.id, 'disk.encrypt', {}, { wait: 90 });
  toast(mac ? 'Done. The person at the Mac is asked at the next sign-out or sign-in.' : 'The key is stored. Encryption starts after the next restart.', 'ok');
}

async function typeMacKey(v) {
  const i = h('input', { type: 'text', autocomplete: 'off', spellcheck: false, placeholder: 'ABCD-1234-EFGH-5678-IJKL-9012', class: 'mono', oninput: e => { e.target.value = e.target.value.toUpperCase(); } });
  if (!(await modal('Enter the recovery key of ' + v.name, h('div', { class: 'stack' }, h('p', { class: 'muted', style: { margin: 0 } }, 'The key that macOS showed when FileVault was turned on. The Mac checks it before Helm stores it.'), i),
    [{ label: 'Cancel', value: false }, { label: 'Store key', value: true, cls: 'primary' }]))) return;
  const r = await api('POST', '/api/devices/' + v.id + '/disk/adopt', { key: i.value.trim() });
  toast(r.checked ? 'The Mac confirmed the key. It is stored.' : 'Stored, but the Mac could not check the key.', r.checked ? 'ok' : 'bad');
}

function diskCard(v, reload) {
  const [title, text, tone] = diskSays(v), d = v.disk;
  const act = fn => async () => { await fn(); reload(); };
  const acts = [];
  if (mayAct() && v.online && v.allowed) {
    if (d.state === 'off' && d.canTurn) acts.push(actionButton('Turn on ' + diskTech(v), act(() => encryptDisk(v)), 'primary'));
    if (d.state === 'restart') acts.push(actionButton('Restart PC now', act(async () => { if (await confirmDialog('Restart ' + v.name + '? The person at the PC gets one minute to save their work.', 'Restart')) { await runCmd(v.id, 'power', { action: 'restart', delay: 60, message: 'Your administrator is restarting this PC to encrypt its drive.' }, { wait: 30 }); toast('The PC restarts within a minute', 'ok'); } })));
    if (v.os === 'darwin' && d.state === 'on' && !v.keyReady) acts.push(actionButton('Enter key', act(() => typeMacKey(v))));
  }
  if (mayAct() && v.online) acts.push(actionButton('Check now', async () => { await api('POST', '/api/devices/' + v.id + '/disk/check', {}); await sleep(3500); reload(); }, 'ghost'));
  return h('div', { class: 'panel diskcard ' + tone },
    h('div', { class: 'phead' }, h('div', null, h('h3', null, d.state === 'encrypting' ? h('span', { class: 'spinner' }) : null, 'Disk encryption: ' + title), h('div', { class: 'sub' }, text)), acts.length ? h('div', { class: 'row' }, acts) : null),
    v.byPlan && d.state === 'off' ? h('p', { class: 'muted small-text', style: { margin: 0 } }, v.server ? 'The plan asks for encryption, but plans never encrypt a server. Use the button if you want it here.' : d.failed ? 'The plan does not try again on its own after a failed test.' : 'The plan of this PC turns encryption on by itself.') : null,
    v.keys.length ? h('div', { class: 'keyrows' }, keyList(v, v.keys)) : null);
}

// The card on a PC's Security tab.
function diskPanel(id) {
  const box = h('div', { class: 'diskbox' }), my = routeToken;
  let last = '';
  const load = async () => {
    try {
      const v = await api('GET', '/api/devices/' + id + '/disk');
      const sig = JSON.stringify(v);
      if (my === routeToken && sig !== last) { last = sig; clear(box).append(diskCard(v, load)); }
    } catch (e) { if (my === routeToken) { last = ''; clear(box).append(h('div', { class: 'notice bad' }, 'Disk encryption could not be loaded: ' + e.message)); } }
  };
  window.addEventListener('helm-disk-refresh', load); cleanups.push(() => window.removeEventListener('helm-disk-refresh', load));
  load(); every(10000, load);
  return box;
}

// The tab on the Security page: every PC, and the PCs that were removed but whose keys are kept.
function diskFleet(host) {
  const my = routeToken;
  let last = '';
  const load = async () => {
    let list;
    try { list = await api('GET', '/api/disks'); } catch (e) { clear(host).append(h('div', { class: 'notice bad' }, e.message)); return; }
    const sig = JSON.stringify(list);
    if (my !== routeToken || sig === last) return;
    last = sig;
    const here = list.filter(v => !v.removed), gone = list.filter(v => v.removed), can = here.filter(v => v.os !== 'linux');
    const on = here.filter(v => v.disk.state === 'on').length, noKey = can.filter(v => v.disk.state === 'on' && !v.keyReady).length, off = can.filter(v => v.disk.state === 'off').length;
    const kpi = (label, n, note, tone) => h('div', { class: 'kpi ' + (tone || '') }, h('div', { class: 'lbl' }, label), h('div', { class: 'val' }, String(n)), h('div', { class: 'note' }, note));
    clear(host).append(
      h('div', { class: 'kpis' }, kpi('Encrypted', on, 'of ' + plural(here.length, 'PC'), on && on === here.length ? 'ok' : ''), kpi('Not encrypted', off, 'Windows and Mac', off ? 'warn' : ''), kpi('No key stored', noKey, 'encrypted, but Helm could not help', noKey ? 'bad' : '')),
      h('div', { class: 'panel flush' }, table(['PC', 'System drive', 'Recovery key'].map(x => ({ label: x })), here.map(v => {
        const [title, , tone] = diskSays(v);
        return h('tr', { class: 'clickable', onclick: () => { location.hash = '#/d/' + v.id + '/security'; } },
          h('td', null, h('div', { class: 'row tight' }, h('span', { class: 'statusdot' + (v.online ? ' on' : '') }), h('b', null, v.name))),
          h('td', null, h('span', { class: 'chip ' + ({ ok: 'ok', warn: 'warn' }[tone] || 'plain') }, title)),
          h('td', { class: 'muted' }, v.keyReady ? 'Stored' : v.os === 'linux' ? 'Not used on Linux' : 'None'));
      }), { empty: 'No approved PCs yet' })),
      gone.length ? [h('h2', { class: 'plansec' }, 'Removed PCs'), h('p', { class: 'muted', style: { margin: '0 0 12px' } }, 'These are no longer in Helm, but their drives may still be locked with these keys.'),
        gone.map(v => h('div', { class: 'panel diskcard' }, h('div', { class: 'phead' }, h('h3', null, v.name || 'Unnamed PC'), mayAct() ? actionButton('Delete keys', async () => {
          if (!(await confirmDialog('Delete every recovery key of ' + (v.name || 'this PC') + '? If its drive is still encrypted, nobody can open it without them.', 'Delete keys', true))) return;
          await api('DELETE', '/api/disks/' + v.id); toast('Keys deleted', 'ok'); load();
        }, 'ghost danger') : null), h('div', { class: 'keyrows' }, keyList(v, v.keys))))] : []);
  };
  window.addEventListener('helm-disk-refresh', load); cleanups.push(() => window.removeEventListener('helm-disk-refresh', load));
  load(); every(12000, load);
}
