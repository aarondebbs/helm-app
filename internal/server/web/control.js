'use strict';
/* USB and app control for one PC: the drives that are plugged in, approved drives, the timed unlock and what was blocked.
   The rules themselves belong to the plan (plans.js). Loaded after modules.js. */

function tabControl(body, dev, id) {
  const host = h('div', { class: 'stack' }, h('span', { class: 'spinner' }));
  body.append(host);
  const my = routeToken, admin = S.role !== 'viewer';
  const STATE = { allow: ['ok', 'Works'], read: ['medium', 'Read only'], block: ['fail', 'Blocked'] };
  let ctl = null, log = [], drives = null, driveErr = '';
  const base = `/api/devices/${id}/control`;

  const loadDrives = async () => {
    if (!dev.online || !ctl.supported) return;
    try { drives = (await runCmd(id, 'usb.list', {}, { wait: 30 })).drives || []; driveErr = ''; } catch (e) { if (e.message === 'cancelled') return; driveErr = e.message; }
    if (my === routeToken) draw();
  };
  // the agent needs a moment to act on a change before its drives are read again
  const changed = async (r, text) => { ctl = r; toast(text, 'ok'); draw(); await sleep(3500); if (my === routeToken) await loadDrives(); };
  const isApproved = d => ctl.drives.some(x => x.id === d.id);
  const approve = (d, small) => actionButton('Approve', async () => {
    const all = h('input', { type: 'checkbox' });
    const ok = await modal('Approve ' + d.name + '?', h('div', { class: 'stack' },
      h('p', { style: { margin: 0 } }, 'This drive will work on ' + dev.name + ' although USB drives are ' + (ctl.control.usb === 'read' ? 'read only' : ctl.control.usb === 'block' ? 'blocked' : 'restricted by a plan') + '.'),
      d.noSerial || /:$/.test(d.id) ? h('div', { class: 'notice warn' }, 'This drive has no serial number, so every drive of the same model will work too.') : null,
      h('label', { class: 'row tight' }, all, h('span', null, 'Approve it on every PC'))), [{ label: 'Cancel', value: false }, { label: 'Approve', value: true, cls: 'primary' }]);
    if (!ok) return;
    await changed(await api('POST', base + '/drives', { id: d.id, name: d.name, everywhere: all.checked }), d.name + ' is approved');
  }, small ? 'small' : '');

  function draw() {
    const usb = ctl.control.usb, apps = ctl.control.apps, until = ctl.unlockUntil ? new Date(ctl.unlockUntil) : null;
    const unlock = hours => actionButton(hours === 1 ? 'Allow for 1 hour' : 'Allow for 24 hours', async () => changed(await api('POST', base + '/unlock', { hours }), 'USB drives work on ' + dev.name + ' for ' + (hours === 1 ? 'an hour' : '24 hours')));
    const rows = (drives || []).map(d => h('tr', null, h('td', null, h('b', null, d.name), d.noSerial ? h('div', { class: 'muted small-text' }, 'No serial number') : null),
      h('td', null, h('span', { class: 'badge ' + STATE[d.state][0] }, STATE[d.state][1])),
      h('td', { class: 'muted' }, d.system ? 'This PC runs from it, so it is never blocked' : isApproved(d) ? 'Approved' : '', !d.system && !isApproved(d) && admin ? approve(d, true) : null)));
    const recent = log.filter(r => r.kind === 'usb' || r.kind === 'apps').reverse().slice(0, 20);
    clear(host).append(
      ctl.supported ? null : h('div', { class: 'notice warn' }, dev.hello ? 'The agent on this PC is too old for this. Update it, and the rules below apply.' : 'This PC has not connected yet.'),
      h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Rules'),
        h('div', { class: 'setrow' }, h('span', null, h('b', null, 'USB drives'), h('span', { class: 'muted small-text' }, until ? 'Every drive works until ' + until.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' }) + ', then they are ' + (usb === 'read' ? 'read only' : 'blocked') + ' again.' : { allow: 'Every USB drive works.', read: 'Nothing can be saved to a drive you have not approved.', block: 'Only drives you approve open.' }[usb])),
          h('span', { class: 'badge ' + STATE[until ? 'allow' : usb][0] }, until ? 'Unlocked' : { allow: 'Allowed', read: 'Read only', block: 'Blocked' }[usb])),
        usb !== 'allow' && admin ? h('div', { class: 'row' }, until ? actionButton('End the unlock now', async () => changed(await api('POST', base + '/unlock', { hours: 0 }), 'The rules apply again')) : [unlock(1), unlock(24)]) : null,
        h('div', { class: 'field' }, h('span', null, 'Blocked programs'), apps.length ? h('div', { class: 'row tight' }, apps.map(a => h('span', { class: 'chip plain' }, a))) : h('span', { class: 'muted' }, 'None')),
        admin ? h('div', null, h('a', { class: 'btn', href: `#/d/${id}/plan` }, 'Change the rules')) : null),
      h('div', { class: 'panel stack' }, h('div', { class: 'row spread' }, h('h3', { style: { margin: 0 } }, 'USB drives plugged in'), dev.online && ctl.supported ? actionButton('Refresh', loadDrives, 'ghost small') : null),
        !dev.online ? h('p', { class: 'muted', style: { margin: 0 } }, 'Shown while the PC is online.') : !ctl.supported ? h('p', { class: 'muted', style: { margin: 0 } }, 'Needs a newer agent.')
          : driveErr ? h('div', { class: 'notice bad' }, driveErr) : drives === null ? h('span', { class: 'spinner' })
            : drives.length ? table(['Drive', 'Now', ''].map(x => ({ label: x })), rows) : h('p', { class: 'muted', style: { margin: 0 } }, 'No USB drives are plugged in.')),
      ctl.drives.length ? h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Approved drives'),
        table(['Drive', 'Works on', ''].map(x => ({ label: x })), ctl.drives.map(d => h('tr', null, h('td', null, h('b', null, d.name), h('div', { class: 'muted small-text mono' }, d.id)), h('td', null, d.device ? 'This PC' : 'Every PC'),
          h('td', null, admin ? actionButton('Remove', async () => {
            if (!(await confirmDialog('Stop approving ' + d.name + (d.device ? '' : ' on every PC') + '?', 'Remove', true))) return;
            await changed(await api('DELETE', base + '/drives?drive=' + encodeURIComponent(d.id)), d.name + ' is no longer approved');
          }, 'ghost small danger') : null))))) : null,
      h('div', { class: 'panel stack' }, h('h3', { style: { margin: 0 } }, 'Recently blocked'),
        recent.length ? h('div', { class: 'work' }, recent.map(r => h('div', { class: 'wrow' }, h('span', { class: 'edge', style: { background: r.ok ? 'var(--accent)' : 'var(--bad)' } }),
          h('div', null, h('b', null, r.detail), h('div', { class: 'muted small-text' }, fmtAgo(r.at))),
          r.drive && admin && usb !== 'allow' && !isApproved({ id: r.drive }) ? approve({ id: r.drive, name: r.name || 'USB drive' }, true) : null)))
          : h('p', { class: 'muted', style: { margin: 0 } }, 'Nothing yet.')));
  }
  (async () => {
    try { const [c, p] = await Promise.all([api('GET', base), api('GET', `/api/devices/${id}/plan`)]); ctl = c; log = p.log || []; } catch (e) { clear(host).append(h('div', { class: 'notice bad' }, e.message)); return; }
    if (my !== routeToken) return;
    draw(); loadDrives();
  })();
}
