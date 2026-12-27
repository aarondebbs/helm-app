'use strict';
/* Helm console: What's new. Newest first. Each entry lists what is New, Improved or Fixed in plain words. */
const CHANGELOG = [
  { v: '2.0.6', date: '2026-12-27', title: 'Remote screen on Macs', fixed: [
    'Remote screen is back in the side menu of a Mac\u2019s page. It was hidden there by mistake.',
    'Dropping a file on a Mac\u2019s remote screen saves it in the folder you choose.',
  ] },
  { v: '2.0.5', date: '2026-12-27', title: 'Faster remote screen', better: [
    'The remote screen is much smoother on slow and long connections, for Windows PCs and Macs, in the browser and in Helm Viewer. One large picture no longer drops it to a few pictures a second.',
    'Scrolling sends only the new lines instead of the whole window, and typing sends only the letters.',
    'Text and photos sharpen again even while something else on the screen keeps moving.',
    'Macs: the picture is captured faster and the mouse and keyboard no longer wait for it. Open the new Mac package once on each Mac to get this part.',
    'The status line shows how much your connection carries.',
  ], fixed: [
    'The Mac package for Intel Macs contained a remote screen and a menu-bar app built for Apple silicon only.',
  ] },
  { v: '2.0.4', date: '2026-12-02', title: 'Software tab fix', better: [
    'A PC\u2019s Software tab is no longer empty before its first security scan: if the PC is online, the list is read from it straight away.',
  ] },
  { v: '2.0.3', date: '2026-12-02', title: 'Software list fix', better: [
    'A PC\u2019s software list and the fleet inventory now include programs installed for a single user (Chrome, Teams, VS Code and similar), including users who are not signed in at the moment.',
  ] },
  { v: '2.0.2', date: '2026-12-02', title: 'Remove software', new: [
    'Remove a program from your PCs: on Software > Installed everywhere, press Remove\u2026, choose the PCs and confirm.',
  ], better: [
    'Programs are removed silently with their own uninstaller. Helm waits for it to finish and tells you if a restart is needed.',
  ] },
  { v: '2.0.1', date: '2026-12-02', title: 'Helm Cloud', new: [
    'A new name and look: Helm Cloud, with a new logo (a hub with a ring of PCs) and a navy and brass colour scheme.',
    'New app icons for the phone app, the browser tab and the icon in each PC\u2019s notification area.',
  ], better: [
    'Brass is the new default accent. Teal and the other accents are still in Appearance.',
    'Warnings are now orange, so they never look like the brass accent.',
    'Loading indicators now use the new mark, with a light that chases around the ring.',
    'The console is always Helm Cloud: the custom name and logo option is gone. The brand colour stays.',
  ] },
  { v: '2.0.0', date: '2026-12-02', title: 'First release', new: [
    'Manage every Windows PC, Mac and Linux machine from one console you host yourself, from a browser or your phone.',
    'Remote management: live vitals, remote screen, terminal (a real one on Linux), files, processes, services, event logs, chat with the person at the PC, power actions, Wake-on-LAN, scripts and schedules.',
    'Plans: five default plans plus your own, with settings per module (Remote management, Antivirus, EDR, Self management) and per-PC overrides.',
    'Self management: the agent installs updates, applies safe fixes, removes threats and keeps the PC healthy on its own, even when the server cannot be reached if you allow it.',
    'Security: vulnerability scanning with CVE matching, one-click fixes, antivirus control (Defender, ClamAV, XProtect) and EDR with network isolation.',
    'App store: install or remove common apps on any PCs, now or at a set time.',
    'Alerts by phone, e-mail and Telegram, reports, users with roles, daily backups, branding and an installable phone app.',
    'Signed releases: the server and agents refuse an update whose signature does not match.',
  ] },
];

const seenKey = 'helm-seen-version';
const unseenVersion = () => { try { return !!S.version && localStorage.getItem(seenKey) !== S.version; } catch (e) { return false; } };
const markSeen = () => { try { if (S.version) localStorage.setItem(seenKey, S.version); } catch (e) { /* private mode */ } const d = $('#verdot'); if (d) d.remove(); };

function changeBlock(entry, tag) {
  const part = (cls, label, items) => items && items.length ? h('div', { class: 'chg ' + cls }, h('h4', null, label), h('ul', null, items.map(t => h('li', null, t)))) : null;
  return h('article', { class: 'release' },
    h('header', null, h(tag || 'h2', null, entry.title), h('span', { class: 'rel-meta' }, 'Version ' + entry.v + (entry.date ? ' · ' + new Date(entry.date + 'T12:00').toLocaleDateString([], { day: 'numeric', month: 'long', year: 'numeric' }) : ''))),
    part('new', 'New', entry.new), part('better', 'Improved', entry.better), part('fixed', 'Fixed', entry.fixed));
}

route(/^\/whatsnew$/, () => {
  shell('whatsnew', [h('div', { class: 'pagehead' }, h('h1', null, 'What\'s new')), h('div', { class: 'releases' }, CHANGELOG.map(e => changeBlock(e)))]);
  markSeen();
});

// Shown once after the console updates to a new version.
async function maybeShowWhatsNew() {
  if (!unseenVersion()) return;
  const e = CHANGELOG.find(x => x.v === S.version);
  let had = false; try { had = !!localStorage.getItem(seenKey); } catch (x) { /* ignore */ }
  if (!e || !had) { markSeen(); return; } // a first visit gets no popup
  markSeen();
  const r = await modal('Helm was updated', changeBlock(e, 'h3'), [{ label: 'Close', value: null }, { label: 'See everything', value: true, cls: 'primary' }], { wide: true });
  if (r) location.hash = '#/whatsnew';
}
