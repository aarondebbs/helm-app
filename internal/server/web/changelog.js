'use strict';
/* Helm console: What's new. Newest first. Each entry lists what is New, Improved or Fixed in plain words. */
const CHANGELOG = [
  { v: '2.1.16', date: '2027-01-01', title: 'Helm Viewer updates itself', new: [
    'Helm Viewer on Windows keeps itself up to date. It gets new versions from your own server, checks their signature and installs them while no remote screen is open, without asking for permission. Install this version once by hand; after that it goes by itself.',
    'Helm Viewer has an icon of its own: the Helm Cloud mark on a screen. You see it in the Start menu, on the taskbar and in the list of installed apps.',
    'Opened from the Start menu, Helm Viewer shows its version, looks for a newer one and installs it with Update now.',
  ], better: [
    'The View menu of a remote screen shows the version of Helm Viewer, and whether a newer one follows when you close it.',
    'The portable Helm Viewer replaces itself with the new version when you close it.',
  ], fixed: [
    'Helm-Server.msi, the server installer for Windows, could stop with an error instead of installing.',
    'A Helm Cloud server on Windows now stops when Windows asks it to. Before, stopping the service or installing a newer version over it could hang.',
    'Running the Windows installer of the agent over an agent that was already there could remove it and leave nothing in its place. The server installer and Helm Viewer are protected from this too.',
  ] },
  { v: '2.1.15', date: '2026-12-28', title: 'A calmer console', new: [
    'Everything that switches a PC off, on or to sleep is behind one Power button at the top of its page. It also wakes a PC that is offline.',
    'One Edit button changes the name, group, tags and notes of a PC.',
  ], better: [
    'Home starts with what needs you, before the numbers and the chart. A layout you changed yourself stays as it is.',
    'The menu of a PC starts with Overview, Remote screen, Chat and Files. The rest is in three groups.',
    'On a phone the top of a PC page takes less than half the room, the processor, memory and drive numbers fit in two rows, and the labels of the chart can be read.',
    'Windows, Mac and Linux PCs have marks in the style of the console, and Antivirus has an icon of its own.',
    'Colour is kept for the main button and the page you are on. Tags and filters are quiet.',
    'RMM is now called Remote management and EDR is called Threat detection.',
  ], fixed: [
    'Restart and Shut down ignored the time and the message you had chosen, and always used 30 seconds without a message.',
  ] },
  { v: '2.1.14', date: '2026-12-28', title: 'Macs that update themselves completely', new: [
    'Macs now update the Helm app in the menu bar, with its chat window and the screen capture, together with the agent. Nobody has to open the Helm package again, also on Macs that run an older version now.',
    'If the new app does not stay open, the Mac goes back to the one before by itself. The app follows your test PC and the Release button like the agent does.',
  ], better: [
    'Screen Recording and Accessibility now belong to the Helm app on a Mac, under the name HelmMenu in System Settings, and stay allowed after an update. After this one the Mac asks for both once more.',
    'The page of a Mac shows the version of its Helm app.',
  ], fixed: [
    'A Mac could lose its remote screen after an update, because macOS tied the permissions to one version of the agent.',
    'The Helm icon did not appear on a Mac that was set up with the script first and got the Helm package later.',
    'Uninstalling the agent from a Mac also removes the Helm icon from the menu bar.',
  ] },
  { v: '2.1.13', date: '2026-12-28', title: 'Your name while you type', better: [
    'The chat window on the PC now says who is typing, with your name, under the last message and at the top. It is the full name from My account.',
  ] },
  { v: '2.1.12', date: '2026-12-28', title: 'Agents that start without the server', new: [
    'Agents remember your name, colours, logo and support text, so a PC that starts while your server is off looks the same as always and says that the server does not answer.',
  ], better: [
    'Agents are back about a minute after your server is. It could take more than seven minutes after a longer break.',
    'A good agent update stays when your server or the internet goes away in the middle of it. Before it goes back, the PC now checks that the previous agent could connect.',
    'Restarting a PC several times during such a break no longer counts against a new agent.',
  ], fixed: [
    'When a Windows PC started while the server was off, the Helm icon did not appear, as if the agent had not started. It now shows, and explains what is wrong.',
  ] },
  { v: '2.1.11', date: '2026-12-28', title: 'A shorter route for remote screens', new: [
    'Remote screens can take one open port of your own server instead of the detour through its web address, so clicks and typing answer sooner. Switch it on under Settings > Remote screen; it is off until you do.',
    'Helm can open the port on your router by itself, and shows the exact steps when the router does not allow that.',
    'Check the route has your PCs and your browser try the port and tells you whether it works from outside.',
  ], better: [
    'A direct connection now often works between two different networks, not only within one.',
    'The status line names the way the picture takes: direct, or short route. When neither works, the session stays on the usual way.',
  ] },
  { v: '2.1.10', date: '2026-12-28', title: 'Updates that cannot lock you out', new: [
    'Try new versions on a test PC first: choose a PC of your own under Settings > Updates. A new agent goes there first, and the other PCs wait until you press Release, or follow by themselves after 1 hour, 24 hours or 3 days without problems.',
    'You get an alert when a version runs well on the test PC, and when one was stopped because it did not.',
    'Windows PCs go back to the previous agent by themselves when a new one does not start, cannot reach your server or is removed by an antivirus program. Mac and Linux PCs could already do this. It works for every update after this one.',
  ], better: [
    'An alert names the PC when an update was taken back there, with the reason.',
    'PCs never get an agent version that your server has just taken back itself.',
    'A laptop that sleeps during an update no longer counts that time as a failed connection.',
  ], fixed: [
    'The server stopped with an error at every restart, before the changes of the last seconds were saved.',
  ] },
  { v: '2.1.9', date: '2026-12-28', title: 'Chats only you can read', new: [
    'Support chats are end-to-end encrypted, with their pictures and files. They are locked in your browser and opened only on the PC, and the other way round. Your server and its backups cannot read them.',
    'One chat key opens the chats in your browsers. Make it the first time you open the Inbox and save it well: every other browser or phone asks for it once, and nobody can restore it.',
    'A safety code on both sides shows that nobody sits in between. Click End-to-end encrypted under a chat to see it.',
  ], better: [
    'Telegram, e-mail and phone alerts for a chat message say who wrote, not what was written.',
    'Pictures in a chat open in front of the conversation, with a button to save them.',
    'Pictures sent from the console now ask for a fresh code like other files, because the server can no longer see what a file is.',
    'Update your PCs before you write to them: older agents cannot read encrypted messages.',
  ] },
  { v: '2.1.8', date: '2026-12-28', title: 'Remote screens that stay connected', new: [
    'A remote screen reconnects by itself when the connection breaks, in Helm Viewer and in the browser. The picture is back within seconds, and the person at the PC is not asked again.',
    'It also continues when the PC loses its connection, restarts, or when someone signs out or switches user there. Helm waits up to 5 minutes for the PC.',
  ], better: [
    'A connection that has gone dead is noticed within about 15 seconds. Before, the picture could stand still for minutes.',
    'A large picture on a slow connection no longer counts as a broken connection.',
    'Agents wait with their automatic update until the remote screen is closed, and so does the scheduled update of your server.',
    'When a session does end, Helm says who or what ended it, for example the person at the PC.',
  ], fixed: [
    'An administrator who clicked something under the red banner on a Windows PC ended their own session. The banner now moves aside; only a click by the person at the PC ends it.',
    'After a lost connection, the PC could refuse a new remote screen for some minutes because the old one still counted as open.',
    'On a Mac, one slow picture, for example while the display wakes up, ended the session.',
  ] },
  { v: '2.1.7', date: '2026-12-28', title: 'See who is typing', new: [
    'The chat shows when the other person is typing: you see it in the Inbox, and the person at the PC sees it in their chat window. Only the fact that someone is typing is passed on, never the text before it is sent.',
  ], better: [
    'New messages show up in the Inbox a second sooner.',
  ] },
  { v: '2.1.6', date: '2026-12-28', title: 'USB drives and programs under control', new: [
    'A plan can block USB drives or make them read only. Keyboards, mice, printers and charging keep working. Set it under Plans > USB and programs; it is off until you turn it on.',
    'Approve a client\u2019s own drive once, for one PC or for every PC, or allow all drives on a PC for 1 or 24 hours. The lock comes back by itself.',
    'A plan can name programs that may not run. Helm closes them as soon as they open.',
    'Every PC has a USB and programs page with the drives that are plugged in, the approved ones and what was blocked.',
    'The person at the PC is told why a drive or program does not open, with your support contact.',
  ], better: [
    'The rules are kept on the PC, so they also hold while it cannot reach your server.',
  ] },
  { v: '2.1.5', date: '2026-12-28', title: 'Know before a disk fails', new: [
    'Hardware health: twice a day every PC reports what its disks and battery say about themselves. You see it on the PC\u2019s Overview, and Check now asks again.',
    'An alert when a disk shows early signs of failure, and a critical one when it is failing or getting worse quickly. The critical one also reaches you during quiet hours.',
    'An alert when a laptop battery holds less than 70% of its original capacity. Change the limit in Settings > Alerts > Thresholds.',
    'A plan can show a message on the PC when one of its disks is failing. It is off until you turn it on.',
    'On Linux, disks are checked with the free tool smartmontools. Helm installs it when you press the button on the PC\u2019s page.',
  ], better: [
    'The hardware report (CSV) has columns for disk health and battery capacity.',
  ] },
  { v: '2.1.4', date: '2026-12-28', title: 'Encrypted drives, keys at hand', new: [
    'Disk encryption: turn BitLocker or FileVault on from a PC\u2019s Findings page, or for a whole plan. Helm stores the recovery key.',
    'Locked out? Show key gives you the recovery key, even while the PC is offline. It asks for a fresh code or passkey, and every viewing is logged.',
    'Windows PCs that are already encrypted send their recovery key by themselves, and a key that was looked at is replaced afterwards.',
    'Security has a Disk encryption page with every PC, its state and whether its key is stored.',
    'See which app is in use: a status bar at the bottom of a PC\u2019s pane names the active app on Windows PCs and Macs, or says that the PC is at its sign-in or lock screen. Window titles never leave the PC, nothing is stored, and the activity log keeps who looked.',
  ], better: [
    'Backups contain the recovery keys, so a restored server can still help a locked-out PC. Keep downloaded backups safe.',
  ] },
  { v: '2.1.3', date: '2026-12-28', title: 'Reliable scans, a fairer score', new: [], better: [
    'Vulnerabilities that have no update no longer lower the security score. They stay in the list, marked \u201cno update available\u201d, and count again as soon as an update appears.',
    'Each scan checks which programs have a newer version, so Helm offers Update only when there is one.',
    'When a check fails, Helm says which one and why in plain words. The full error report is under Technical details.',
  ], fixed: [
    'Security scans of some Windows PCs failed with \u201cThe string is missing the terminator\u201d. Scripts that started at the same moment overwrote each other on the PC, so a check could also run with the text of another one. This is repaired for every script Helm runs on Windows.',
  ] },
  { v: '2.1.2', date: '2026-12-27', title: 'Support chat as an app', new: [
    'The chat at the PC is now a window of its own on Windows, Mac and Linux instead of a web page. It has your brand colour and follows the light or dark setting of the computer.',
    'Pictures and files go both ways: use the paper clip, drop them on the conversation or paste them. Files can be up to 25 MB and are stored on your Helm server for 30 days.',
    'The person at the PC can send a picture of the screen with one click. They see it first, and it is only sent when they press Send.',
    'The conversation stays on the PC for 30 days, also after a restart or without a connection.',
    'Linux desktops have \u201cChat with support\u201d among their programs.',
  ], better: [
    'People at a PC see when you have read their message.',
    '\u201cSeen\u201d now means that the chat was in front of the person, not only open somewhere in the background.',
    'The Inbox stays at the newest message while pictures load.',
    'Macs: open the new Helm package once on each Mac to get the chat window. Until then the chat keeps opening in the browser.',
  ], fixed: [
    'On Linux, the agent now keeps the status it shares with the desktop in a folder that only the system can write to.',
    'Deleting a PC now also deletes its conversation.',
  ] },
  { v: '2.1.1', date: '2026-12-27', title: 'Fixes in one click, screens without waiting', new: [
    'Apply recommended fixes: one button on a PC\u2019s Findings page updates vulnerable programs, installs missing updates and corrects risky settings. Afterwards Helm scans the PC again, so \u201cDone\u201d means the finding is gone.',
    'The same button on the Security page does it for several PCs at once, and every finding Helm can fix has its own button.',
    'More can be fixed: password length and lockout, Windows Update turned off, PowerShell 2.0, LSA protection, automatic sign-in, ASLR on Linux, and open ports, which Helm can block and unblock in Windows Firewall.',
    'A Python that no longer gets updates can be replaced with the current one, and a program without updates can be removed. Both wait for your tick.',
    'Connect now: when nobody answers the question on the PC, an administrator can start the remote screen without waiting. It asks for your code if you have not entered it in the last few minutes, the PC shows that you are connected, and the activity log keeps it. PCs set to always ask are left out.',
    'A PC that nobody has touched for 5 minutes no longer asks: the remote screen starts straight away.',
    'Helm Viewer looks like the console, with its own bar for Ctrl+Alt+Del, clipboard, displays and full screen.',
  ], better: [
    'All vulnerabilities of one program are one row, because one update fixes them. Open the row to see each of them.',
    'What can only be done at the PC, such as BitLocker, is marked \u201cBy hand\u201d.',
    'Remote screen opens in Helm Viewer on Windows computers. The page follows what happens there, and one click uses the browser instead. Your choice is remembered.',
    'Helm Viewer keeps showing the state of the connection while nothing moves on the screen.',
  ], fixed: [
    'Ctrl+Alt+Del now works on locked PCs and servers without changing a Windows setting first. If a policy forbids it, Helm tells you.',
    'If the direct route opens but carries nothing, for example through some VPNs, the remote screen goes back to the way through the server within seconds.',
    'The display of a locked PC no longer switches off during a remote session.',
    'Open in Helm Viewer said \u201cApplication not found\u201d after a portable copy had been deleted. Installing Helm Viewer repairs the link.',
    'AnyDesk was reported with every vulnerability it ever had, whatever version was installed, because Helm misread its version number.',
    'Vulnerabilities that only concern another operating system are no longer reported. The vulnerability data is downloaded again once after this update.',
    'Windows Server 2025 was reported as out of support, with the end date of Windows 11 24H2.',
    'An update that failed on the PC was sometimes shown as successful. Now you see the reason.',
    'Updating a program could pick another one with a similar name.',
    'The Linux fix for automatic security updates now also turns them on when they were installed but switched off.',
  ] },
  { v: '2.1.0', date: '2026-12-27', title: 'Nine new features', new: [
    'Passkeys: sign in and confirm sensitive changes with your fingerprint, face or device PIN. Add one in My account.',
    'Backup copies: every daily backup can also be stored on one of your PCs, in a synced folder or on a shared drive (NAS), encrypted with your own passphrase.',
    'Outside alarm: a free monitoring service can tell you when the Helm server itself is down.',
    'A real terminal on Windows and Macs, as on Linux: colours, arrow keys, tab completion and full-screen programs.',
    'Direct route for the remote screen: when your computer and the PC can reach each other, the picture no longer travels through the server.',
    'Watched devices: a PC checks routers, printers, cameras and NAS boxes on its network and you get an alert when one stops answering.',
    'Repair script on an alert: a custom rule can run one of your scripts and tells you whether it helped.',
    'An offline PC says why: shut down from the console, stopped in an orderly way, or connection lost. When it is back, it reports what was wrong, for example a DNS problem.',
    'Quiet hours, one message when several PCs drop together, and a maintenance mode for a PC you are working on.',
    'A Christmas look for the console and the agent from 1 December to 6 January. It goes away by itself, and you can switch it off for your account in Settings > Look.',
  ], better: [
    'Pages with several panels and a PC\u2019s page fit small phones better.',
  ] },
  { v: '2.0.7', date: '2026-12-27', title: 'Safer and steadier', new: [
    'The activity log and the list of remote sessions show which console user did what, also in the CSV exports.',
    'Scripts can be written in Bash for Macs and Linux machines, with ready-made examples. A script skips PCs it is not written for. Scripts you saved earlier keep running as before until you edit them.',
    'A server update that does not work is undone: Helm Cloud goes back to the previous version and tells you. The new version is also tried once before it is installed.',
    'If a data file is damaged, for example by a failing SD card, the server repairs it from the newest good backup, keeps the damaged file and tells you.',
  ], better: [
    'The server writes to its disk far less often while nothing changes, which is easier on a Raspberry Pi\u2019s SD card.',
    'Mac and Linux agents check an update before installing it, and go back to the previous version if the new one keeps stopping or cannot reach the server.',
    'The safety copy made before a server update is now in the list of backups, so you can restore it. Daily backups are no longer pushed out by other copies.',
    'Built with a newer, supported version of the Go tools, with its latest security fixes.',
  ], fixed: [
    'Signing out, removing or resetting a user, or changing a password or two-step verification now also ends the remote screens, terminals, file transfers and tunnels that are open.',
    'The Files page refuses to delete or rename the system folders of Macs and Linux machines, as it already did for Windows.',
    'No more false \u201cPC offline\u201d alerts right after the server restarts.',
    'Scripts, scans and remote sessions that a server restart cut off no longer show as running for ever.',
    'The sign-in page takes the same time for a wrong name as for a wrong password.',
    'Texts that spoke only of Windows are right for Macs and Linux too, and more fields have a name for screen readers.',
  ] },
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
