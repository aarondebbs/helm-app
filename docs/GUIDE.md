# Helm Cloud guide

How the features work and what to know before relying on them. Installing is in [INSTALL.md](INSTALL.md).

## Plans, onboarding and tokens

Every PC joins by installing the agent from **Download agent** (pick the OS, then create the installer). Each installer
is made for **one PC**, works once and expires after 30 minutes. When the PC connects, the console opens its
**onboarding**: choose a plan, name, group and tags. As soon as a plan is saved,
Helm Cloud sets the PC up by itself: it installs the antivirus engine (ClamAV on Linux, a Defender check on Windows), makes sure
the firewall tool for isolation is there, turns on Wake-on-LAN and fetches the first definitions. **PC → Plan → Set up
this PC** runs the same steps again. The server enforces the plan: a PC with only Antivirus cannot be sent a remote management command.

**Plans** (Fleet → Plans) are named and reusable: change a plan and every PC on it follows. A plan sets the modules
(Remote management, Antivirus, Threat detection), the update window, the antivirus schedule, automatic fixes and the PC options. On a PC's **Plan**
tab you can override any single section for that PC only. Five **default plans** come built in and never change; **Customise** makes a copy you can edit.
Your own plans can be edited, duplicated or deleted (a plan in use cannot be deleted). The editor has a tab for General
(name and modules) and one for each of Remote management, Antivirus, Threat detection and Self management; a tab is greyed out until its
module is ticked.

**USB drives and programs.** A plan can leave USB drives allowed, make them **read only** or **block** them, and list programs that
may not run. Only drives are affected: keyboards, mice, printers and charging keep working, and a disk the PC runs from is never
touched. On a PC's **USB and programs** page you see the drives that are plugged in, approve a single drive for that PC or for every
PC, or allow all drives for 1 or 24 hours. Approve USB disks used for backups before you switch blocking on. Helm closes a blocked
program as soon as it opens, also when its file was renamed on Windows. One that is open when you add the rule stays until it is
closed. The person at the PC gets a message with your support contact, and the page lists what was blocked. The rules stay on the
PC, so they also hold when the server cannot be reached. Phones connected as a camera or media player are not USB drives and are not
blocked. On a Mac, a drive appears for up to a few seconds before Helm closes it.

**Self management** is a built-in plan where the agent looks after the PC on its own: it installs updates inside the
window and restarts, applies the safe one-click fixes when a check fails, removes active malware and quarantines what
scans find (a strong sign of an attack cuts the PC off the network for 2 hours and notifies you), and keeps apps and services
healthy overnight. Per plan you choose what happens when the server cannot be reached: keep working by its own rules,
or only act while connected. Everything it does shows in the PC's history and the activity log.

PC details open in a **side pane**. Terminal and Remote screen open in their own browser tab.

## Fleet management and security

* **Dashboard** – fleet health, average security score, open alerts, recent activity. **Devices** – cards/list, search (press `/`),
  groups and tags, bulk actions.
* **Vulnerability scanner** – per PC: installed software matched against NVD CVEs (CISA KEV-flagged ones are marked actively
  exploited), pending Windows patches, security-configuration audit (firewall, Defender, UAC, BitLocker, SMBv1, RDP/NLA…),
  and listening ports. Results are scored 0–100; vulnerabilities that have no update do not lower the score. CVE matches are *potentially affected* (version-range matching, no exploit
  verification); a CVE that only concerns another operating system is left out. The Pi downloads NVD data and caches it for 7 days; a free NVD API key in Settings speeds the first fill.
* **Alerts** – offline PCs, low disk, new critical/KEV findings, etc., with optional **Telegram** notifications (bot token + chat id in Settings).
* **Automation** – script library, schedules (interval/daily/weekly; all PCs, a group, a tag or chosen PCs), run history. A script is written for Windows (PowerShell or Command Prompt) or
  for Macs and Linux (Bash); PCs with another system are skipped. Scripts saved before 2.0.7 run on every PC until they are edited.
* **Software** – catalog and fleet-wide inventory (machine-wide and per-user installs, for every user on the PC); deploy via winget or an uploaded .msi/.exe (SHA-256 verified by the agent).
  Remove a program from every PC that has it with **Remove…** on the *Installed everywhere* tab. Helm runs the program's own
  uninstaller silently (Windows) or `apt remove` (Linux). Some Windows programs have no silent uninstaller and cannot be removed this way;
  Macs are skipped (use the App store tab for Homebrew apps); a restart may be needed to finish.
* **Sessions** – history of screen/terminal/file/RDP sessions (metadata only; no video recording). **Reports** – CSV exports and a printable summary.

## Sign in with Google (optional)

1. In the Google Cloud console create a project, open APIs & Services, OAuth consent screen, choose External and add
   your Gmail address as a test user.
2. Credentials, Create credentials, OAuth client ID, type Web application. Add the redirect address shown in
   Settings, Sign-in as an authorized redirect URI. It must match the address you open the console on (for example
   your Tailscale Funnel host) exactly.
3. Paste the client ID and secret into Settings, Sign-in, enter your Gmail address and save.

Only that one address can sign in. Sensitive changes still ask for the authenticator code.

## Console users

The first administrator is the **owner**. In *My account* the owner can add more users: an **admin** (full access) or a **viewer** (can look, but cannot change anything, open a remote screen or terminal, or see enrollment tokens, settings and backups). Each user has their own password and authenticator. Adding a user shows their authenticator key once; removing a user signs them out immediately and ends what they have open (remote screens, terminals, file transfers, tunnels). The same happens on sign-out, and to your other sign-ins when you change your password. Google sign-in still maps to the owner account.

## Authenticator in a password manager

When you turn on two-step verification, Helm Cloud shows the QR code, the **key** and a **setup link**. To keep the code in 1Password, Bitwarden, Proton Pass or Apple Passwords, copy the key (or the link) into the one-time-password field of a Helm login item.

## Passkeys

*My account → Passkeys → Add a passkey* lets you sign in with a fingerprint, a face or the PIN of your phone or PC, with no
password or code to type. A passkey also answers the question for the authenticator code before a critical action. Your
password and authenticator keep working, so losing a device never locks you out. A passkey belongs to the address of the
console: add it at the address you normally use (it needs `https`, or `localhost` on the server itself). Remove a passkey on
the same page when a device is lost or sold.

## When the authenticator code is asked for

Routine actions (installing updates, one-click fixes, restarts, service and process control, approving a PC, settings,
patch window) never ask for the code. Critical ones do, then stay unlocked for 30 minutes: running commands and
scripts, the terminal, the remote screen, file transfer and deleting, RDP tunnels, removing a PC or the agent,
backups, updating this server, turning on disk encryption, and the sign-in and account settings. Showing a disk recovery
key asks again when your last code is more than five minutes old.

## Backups and health

Settings, Backups and health shows disk space, memory, uptime and the state of the data files. The server makes a
backup every day (the newest 14 are kept) and one before every restore and server update (the newest 5 of each). You can
create, download and restore backups from the same page. A restore asks for a fresh authenticator code. When a data file
cannot be read at start-up, the server puts back the copy from the newest good backup, keeps the damaged file next to it
(`*.damaged-<date>`) and raises an alert. `GET /healthz` answers `{"status":"ok"}` without signing in and returns 503 when
the data folder cannot be written, so an uptime monitor can watch the Pi.

### A second copy, away from the server

Backups on the server are lost when its disk fails. *Settings → Backups and health → Backup copies* also stores every daily
backup somewhere else, encrypted (AES-256) with a passphrase that you choose. Pick where:

- **On a PC:** up to three managed PCs each keep the copies in a folder that only administrators can open.
- **Synced or own folder:** a folder on a PC that OneDrive, Google Drive, Dropbox or iCloud keeps in sync, or one on another
  drive or a USB disk.
- **Shared drive (NAS):** an address such as `\\nas\backups\helm` with a user name and password. The chosen PCs must be on the
  same network; the first one that is online does the work. A Linux machine needs the `cifs-utils` package for this.

Helm Cloud reads every copy back to check it, keeps the newest 14, and raises an alert when no copy has worked. The PC and the
share only ever see the encrypted file.

**Write the passphrase down away from the server.** Nobody can recover it, and without it a copy cannot be opened. To restore on
a new server: install Helm Cloud, sign in, choose *Upload a backup*, pick the `.helmbackup` file, type the passphrase and
restore it.

### Outside alarm

Helm Cloud cannot tell you that Helm Cloud itself is down. *Settings → Backups and health → Outside alarm* takes a check-in link
from a monitoring service outside your network, for example healthchecks.io or Uptime Kuma. The server opens the link while all
is well. When it stops, because of a power cut, a broken router or a failed SD card, that service messages you. Nothing about
your PCs is sent.

## New versions of Helm Cloud

New agents can go to a test PC of yours first, and reach the other PCs only when you press **Release**. Choose the PC under
*Settings → Updates → Try new versions on a test PC first*. A PC on which a new agent does not start or cannot connect goes back to
the version before by itself, and so does the server. [INSTALL.md](INSTALL.md#try-new-agents-on-a-test-pc-first) has the details.

## Patch window

Settings, Updates, Patch window installs pending updates by itself on online PCs: pick the days, start time and length,
and whether to allow restarts or limit it to security updates. PCs are patched one at a time, at most once a day each,
and results appear in the activity log. Times use the server's local time.

## Alerts by e-mail and Telegram

Settings → Alerts and notifications has an **E-mail** panel next to Telegram. Enter your SMTP server (STARTTLS on 587 or
TLS on 465; plain port 25 works only without a password), a From address and up to 10 recipients, then press *Send test
e-mail*. Passwords are only sent over an encrypted connection. A new **Restart pending** rule raises an alert when a PC is
waiting for a restart, and the PC's Overview shows a banner with a *Restart in 1 minute* button.

On the Remote screen tab you can drag a file onto the picture to send it to the PC (default: the shared Public Desktop).

### Quiet hours, grouped messages and maintenance

- **Quiet hours** (*Settings → Alerts*): between the times you choose only critical alerts reach your phone, e-mail and Telegram.
  The others arrive together in one message when the quiet hours end. Times use the server's local time.
- When several PCs drop off at the same moment you get one message for all of them, not one each.
- **Maintenance** (a button on a PC's page) stops new alerts about that PC for the time you choose, for example while you
  repair it. A maintained PC carries a badge, and alerts start again by themselves.

### Repair script on an alert

A custom alert rule can run a script from your library on the PC when the rule raises an alert, for example to empty the
temporary folders when a drive is almost full. Choose how long the problem may take to clear. The alert then says whether the
script helped, and it closes by itself when the problem is gone. A script runs at most three times a day for the same PC and
rule. Saving such a rule asks for the authenticator code.

### Watched devices

Routers, printers, cameras and NAS boxes cannot run the agent. On the Alerts page, *Watched devices* lets a PC on the same
network check them: does it answer at all, is a port open, or does a web page load. After two failed checks in a row you get an
alert, and another when the device is back. While the checking PC is off, the device shows as unknown and raises no alert, so
choose a PC that is always on.

## Hardware health

Twice a day every PC reports what its disks and battery say about their own condition. The **Hardware health** panel on a
PC's Overview shows it, *Check now* asks again, and the hardware report (CSV) has a column for each.

| What Helm Cloud sees | Alert |
|---|---|
| The disk says it is about to fail, has become read-only or unreliable, has 50 or more read errors, or gained 10 bad sectors within 30 days | *Disk failing*, critical. It also reaches you during quiet hours. |
| The first bad sectors or read errors, or an SSD that has used 90% of its rated life | *Disk failing*, warning |
| A battery that holds less than 70% of its original capacity, or that the system wants serviced | *Battery worn*, warning |

Both rules are under *Settings → Alerts → Alert rules*, and the battery limit is under *Thresholds*. A plan can also show a message
on the PC when a disk is failing (*PC and agent → Tell the person at the PC when a disk is failing*). It is off at first.

- **Windows and macOS** need nothing extra.
- **Linux** needs the free package `smartmontools` for disks. The panel offers to install it; nothing is installed until you press the button.
- Virtual machines, SD cards and many USB drives do not report their condition. They show as *Not reported*, not as good.
- Some disks fail without any sign beforehand, so these warnings do not replace a backup.

## Why a PC is offline

The page of an offline PC says what Helm Cloud knows: it was shut down or restarted from the console, it was stopped in an orderly
way, or the connection was lost, and whether other PCs behind the same connection dropped at the same moment. When the PC is
back, its agent reports what it ran into: no network, no internet, a name (DNS) problem, a wrong clock, or a server it could not
reach.

A PC does not need the server to start. The agent runs, shows its icon (unless you hid it) with your name and support text, and
says what is wrong. It tries again about every minute, so PCs return by themselves soon after the server does.

## Terminal

The terminal is a real one on Windows (10 version 1809 or later), Mac and Linux: colours, arrow keys, tab completion, Ctrl+C and
full-screen programs work, and it follows the size of the window. On Windows choose PowerShell or Command Prompt. Older Windows
versions, and PCs whose agent is older than 2.1.0, get the simpler line-by-line terminal.

## Chat with the person at a PC

Open **Inbox** (or a PC's **Chat** tab) and write to a PC. A chat window opens at the PC, and the person replies from there;
the reply comes back to your Inbox, and you get a Telegram or e-mail alert if you have those on (rule *New chat message*).
The alert says who wrote, never what was written.
While one side writes, the other side sees that they are typing; the text itself is only passed on when it is sent.
The person at the PC reads your name, such as *Anna is typing*, under the last message and at the top of the window. It is the full name from **My account**, or your user name
when that is empty; a user called `admin` without a full name shows as *Support*. This needs agent 2.1.13.
Your messages show *delivered* and then *seen* once the person has the chat in front of them, and the person sees when you
have read theirs. Chat follows the *Request support* setting of the install profile.

**The chat window is part of the agent**, not a web page. It has your brand colour, follows the light or dark setting of the
computer, and stays in the background when a message arrives while the person is typing somewhere else. To open it:

- **Windows:** the Helm icon in the taskbar, *Chat with support*. The taskbar button flashes for a new message.
- **Mac:** the Helm icon in the menu bar, *Chat with support*. Macs set up before 2.1.2 keep showing the chat in the browser
  until you open the new Helm package on them once, because an update of the agent does not replace the menu-bar app.
- **Linux:** *Chat with support* among the programs, or `helm-agent chat`. It uses GTK 3 for Python (`python3-gi`,
  `python3-gi-cairo` and `gir1.2-gtk-3.0` on Debian and Ubuntu), which most desktops already have. Without it, the chat opens in a browser.

Nothing opens when nobody is signed in at a screen.

**Pictures and files** go both ways. Use the paper clip, drop files on the conversation, or paste a picture. The person at the PC
also has a camera button that takes a picture of the screen; it waits above the text field, where they can look at it, and is
only sent when they press Send. On a Mac, macOS asks once for permission to record the screen. Sending a
file or picture from the console asks for a fresh authenticator code. A file that arrives is saved in Downloads when the person asks for it and is
never opened by itself.

| Limit | |
|---|---|
| Largest file | 25 MB |
| All files of one PC | 300 MB, then the oldest are removed |
| All files on the server | 2 GB, then the oldest are removed |
| Messages and files | kept for 30 days |

The encrypted files are stored on your Helm server, in `chatfiles` in its data folder. They are not part of the backups. The PC keeps its own copy
of the conversation for 30 days too, so the chat is still there after a restart or without a connection. Whoever uses that PC
can read it. Deleting a PC in the console deletes its messages and files on the server.

### End-to-end encryption

Messages, pictures and files are encrypted in your browser and opened only on the PC, and the other way round. The server stores
and forwards them without being able to read them; that holds for its backups too. It still sees which PC a message belongs to, when it
was sent, how large it is and whether it was read.

**Set it up once.** Open **Inbox** (or **Settings > Support chat**) and choose *Make the chat key*. Helm shows a key of 32 letters and
digits one time. Save it in your password manager and confirm it with its last four characters. From then on all chats are encrypted; there
is nothing to switch on per PC. Until the key exists, a message written at a PC waits there, and you get an alert that somebody wants to chat.

**Every other browser or phone** asks for the chat key once. *Settings > Support chat > Lock chats in this browser* takes it away again, for
example on a borrowed computer. Browsers only encrypt on an `https` address (or `localhost`), so open the console there.

**A lost chat key** cannot be restored. *I no longer have it* (or *Make a new key*) makes another one. Earlier messages then stay readable
only in browsers that already had the old key, and on the PC itself. The chat window on each PC says that support has a new key.

**The safety code** shows that nobody sits in between. Click *End-to-end encrypted* under a chat and compare the 30 digits with those at the top of the chat
window on the PC, for example over the phone. If a PC gets another key, the console asks you before it sends anything there. That is
normal after Helm was installed again on that PC.

**Agents need 2.1.9.** You can still read what an older agent sends, marked *not encrypted*, but you can write to that PC only after
its update. Messages from before the encryption keep that mark and go away after 30 days like all others.

What the encryption does not cover: whoever uses the PC can read the chat on it, and the console page itself comes from your server, so
the server and its updates must stay in your hands.

## Updates on each operating system

The Updates tab only offers what exists on that PC. Windows: Windows Update and winget. Linux: apt or dnf system updates
(no app updater). macOS: Apple's `softwareupdate` for system updates and Homebrew for apps (needs Homebrew installed;
casks that ask for an administrator password may fail). *Update* on a vulnerability finding upgrades the program with the
matching tool on that OS, and says so plainly when no fix is available. Scheduled jobs skip PCs they do not apply to.

## Applying the recommended fixes

**Apply recommended fixes** on a PC's Findings page lists everything Helm can do about its findings, and does what you tick.
The same button on the Security page does the safe steps on several PCs at once. Each finding also has a button of its own.

* **Recommended**, ticked for you: update programs with known vulnerabilities (winget, Homebrew, apt or dnf), install missing
  system updates, and correct settings (Windows Firewall, Defender, SMBv1, UAC, Guest account, password length and lockout,
  Windows Update, PowerShell 2.0; Gatekeeper and update checks on a Mac; automatic updates, time sync and ASLR on Linux).
* **Your decision**, never ticked for you: replace an old Python with the current one, remove a program that gets no more
  updates, block a port in Windows Firewall, turn off Remote Desktop or automatic sign-in, turn on LSA protection, restart the PC.
* **By hand**: Secure Boot, SSH settings and similar, where a remote change could lock you out or lose data.

The work goes on when you close the page. At the end Helm scans the PC again, and only then calls a step done:

| Result | Meaning |
|---|---|
| Done | The step ran and the finding is gone. |
| Restart needed | It finishes at the next restart. **Restart PC to finish** does that, with a minute's notice for the person at the PC. |
| Still found | The step ran, but the scan still finds the problem. The line says why, where Helm can tell. |
| No update | There is no newer version for this PC. Helm then offers to remove or replace the program, and looks again with every scan. |
| Failed | The reason is in the line, for example that the program is open. |

A port that Helm blocked is marked under *Network-facing ports*, with **Unblock** next to it. The PC itself, and Helm's own
RDP tunnel, still reach a blocked port.

The console only sends the name of a step. The server checks it against the PC's current findings, and the agent maps it to
a fixed command and refuses anything else. Automatic fixes in a plan and Self management use a shorter list, without password
rules, automatic sign-in, LSA protection, PowerShell 2.0, Windows Update settings and ASLR: those always wait for your click.

## Disk encryption and recovery keys

The **Disk encryption** card on a PC's Findings page shows whether the system drive is encrypted, turns encryption on, and holds
the recovery key. *Security → Disk encryption* shows every PC at a glance.

**Turning it on**

* **One PC:** press *Turn on BitLocker* or *Turn on FileVault* on its card.
* **By plan:** switch on *Encrypt the system drive* under *PC and agent* in the plan. It is off in every plan until you change
  it. A plan never encrypts a server; use the button if you want that.

| System | What happens |
|---|---|
| Windows Pro, Enterprise, Education, Server | Helm makes a recovery key and stores it on your server. Only then does it turn BitLocker on. Windows tests the TPM chip at the next restart and encrypts the drive while the PC is in use. If the key cannot be stored, nothing is encrypted. Windows Server needs the BitLocker feature installed first. |
| Windows Home | Has no BitLocker. If the PC supports *Device encryption*, turn it on at the PC. Helm then collects the key. |
| Mac | macOS asks the person at the Mac for their password at the next sign-out or sign-in, and FileVault starts. The key waits in a file that only the system can read until your server has it. If macOS refuses, give the agent Full Disk Access (see the macOS page). |
| Linux | Can only be encrypted while it is being installed, so Helm shows the state. |

Only the system drive is encrypted. Other drives are left alone.

**PCs that are already encrypted:** Windows PCs send their recovery key by themselves. macOS never shows the key again, so press
*Enter key* on the Mac's card and type it. The Mac checks it first.

**When a client is locked out:** open the PC in Helm, or *Security → Disk encryption*, and press *Show key*. Compare the key ID
with the one on the blue screen, then read out the digits. This works while the PC is offline. Only administrators can see a
key, and every viewing is in the activity log. Once the PC is back online, Helm replaces a BitLocker key that was looked at by
a new one. Replaced keys stay on the card under *older keys*, for old copies of the drive.

**Where the keys are:** encrypted (AES-256) in `diskkeys.json` in the data folder, with the key to that file in
`diskkeys.secret` next to it. Every backup contains both, so treat a downloaded backup like the keys themselves; backup copies
are encrypted with your passphrase. Restoring a backup adds its keys and never removes newer ones. Keys of a PC that you remove
from Helm are kept under *Removed PCs* until you delete them.

## Accepting risks

On the Security page, Accept risk keeps a finding listed but stops it lowering the score or raising alerts, for things
you cannot fix.

## Vulnerabilities without an update

Every scan also asks winget (Windows), Homebrew and Apple (Mac) or the package sources (Linux) for newer versions. When
there is none for a vulnerable program, its findings stay in the list, marked *no update available*:
they do not lower the score, because nothing can be installed against them. They count again as soon as an update appears.
They still count as findings and raise alerts; use *Accept risk* for those you do not want to hear about.

An outdated Python does count, because Helm can replace it with the current one. If a PC has no winget, or its answer is
incomplete, Helm does not know whether an update exists, and the findings count as usual.

## When a check does not complete

A scan consists of four checks: installed programs, settings, open ports and missing updates. If one fails, the Findings
page says which one and why, and shows the results of the others. **Technical details** holds the PC's own error report.

## The app in use

The bar along the bottom of a PC's pane names the app that is active there, for example *Microsoft Excel*, or says that the PC is
at its sign-in or lock screen. It follows within a few seconds. Helm Cloud names only the app, never the title of the window, because
a title can hold a document's name or the subject of an e-mail. The PC looks only while an administrator has its pane open, nothing
is stored, and the activity log keeps who looked. It works on Windows PCs and Macs whose plan includes remote management.
On a Windows Server it covers the screen of the machine itself, not Remote Desktop sessions.

## Remote screen

On a Windows computer *Remote screen* opens in Helm Viewer, an app with full screen, the Windows key and Alt+Tab. The page in the
browser shows what is happening there. Choose *This browser* under *Opens in* to work in the browser instead; Helm Cloud remembers it.

If someone is using the PC, they are asked first and have a minute to answer. Nobody is asked at the sign-in or lock screen, or when the
mouse and keyboard have not been touched for 5 minutes. **Connect now** starts without waiting for the answer. It needs an
administrator and a code entered within the last 5 minutes, the PC shows a banner that you are connected, and the activity log
records it. PCs set to always ask do not offer it.

**Ctrl+Alt+Del** opens the sign-in of a locked PC. Windows accepts it from a program only when a policy allows that. Where the
policy is not set, Helm Cloud allows it for the two seconds it takes. Where your organisation has forbidden it, Helm Cloud says so and changes nothing.

With several monitors a picker lets you choose which one to watch and control. Send my clipboard and Get PC clipboard
move plain text between your browser and the PC. The frame rate and quality you choose are ceilings: Helm Cloud lowers them by
itself while the connection is slow and raises them again when it recovers. Choosing a monitor works only on Windows; the rest works on Macs too.

The viewer acknowledges every picture it draws. From that Helm Cloud measures how long the connection takes and how much it
carries, and keeps it busy without letting old pictures queue up. When the connection is the limit, pictures first become
softer, then fewer; one large picture no longer slows down the ones after it. The status line shows what the connection carries.

Only what changed is sent. Scrolling is sent as "move this part of the picture", so only the new lines travel. Text and
flat areas are exact (palette PNG), photos and video are JPEG. Whatever was sent softly is sent again sharply once it has been
still for a moment, even while something else on the screen keeps moving. The screen is captured right after a click or key
press. Full-screen video is limited by the connection and the PC's processor.

On a Mac with macOS 12.3 or later the system delivers the picture already scaled, and only when something changed. This part
belongs to the Helm app in the menu bar, which updates itself along with the agent.

### When the connection breaks

A remote screen goes on by itself after a break, in Helm Viewer and in the browser. Helm Cloud notices a dead connection within
about 15 seconds, shows *Reconnecting…*, and brings the picture back as soon as it can.

- **Your side breaks** (Wi-Fi, a sleeping laptop, another network): you have 3 minutes to come back to the same session.
- **The PC's side breaks** (its connection, a restart, someone signs out or switches user): your window stays open and Helm Cloud
  waits up to 5 minutes for the PC.

The person at the PC is not asked again when the session goes on within 3 minutes. They are asked as usual when someone else has
signed in there meanwhile, or when the agent was restarted. Closing the window, *Disconnect*, signing out of the console and a click on the banner
at the PC end the session for good. On Windows the banner is for the person at the PC: when you click it from afar it moves
aside, so you can reach what is under it.

An agent that wants to update itself, and a server with scheduled updates, wait until no remote screen is open. An update you start
by hand runs at once. The PC needs agent 2.1.8, and Helm Viewer has to be 2.1.8 as well.

### Helm Viewer keeps itself up to date

From version 2.1.16 Helm Viewer on Windows updates itself. An older one has to be installed once more: open a PC's *Remote screen*,
choose *This browser* under *Opens in*, and use *Download the installer*.

- The installer adds a task named *Helm Viewer update* to Windows. It runs a few minutes after someone signs in, every 4 hours, and
  when you close a remote screen and a newer version is known.
- New versions come from the Helm Cloud server you last opened a PC on, and never before that server runs the version itself.
  Helm Viewer installs a file only if it carries the signature of the Helm release key.
- It waits while a Helm Viewer window is open. If an update fails, the version you have stays in place. After three failed
  tries it waits a day.
- Open *Helm Viewer* from the Start menu to see its version and to update at once with *Update now*. The *View* menu of a remote
  screen shows the version too.
- The portable app has no task. It replaces its own file when you close it.
- The task writes what it did to `C:\Program Files\Helm Viewer\update\update.log`. Uninstalling Helm Viewer removes the task.

### Direct route

When the PC and the viewing computer can reach each other, for example in the same office or through a VPN, the picture and the
mouse and keyboard travel straight between them instead of through the server. Nothing needs to be set up or installed: Helm
Cloud tries it at the start of a session, shows *direct* in the status line when it works, and stays on the way through the server
when it does not. If the direct way breaks or carries nothing for a few seconds during a session, the session carries on through the server. The connection is
encrypted, and the server introduces the two sides, so nobody else can join.

The browser may ask to allow access to devices on your local network; the direct route needs that permission. The PC uses UDP ports
47810 to 47829 and opens its Windows firewall for the agent only while a session runs. No outside service is contacted.
Clear *Direct when possible* on the Remote screen tab to always use the server's web address.

### Shorter route

Without a direct route the picture goes through the web address of your server. With Tailscale Funnel that means a detour through
Tailscale's servers, and every click waits for it. *Settings, Remote screen, Shorter route* gives remote screens one open UDP port of
your own server instead. The status line then shows *short route*. The two sides also learn their own addresses there, so a *direct*
connection often works between two networks as well. If neither works, the session stays on the usual way.

1. Switch on *Use the shorter route*. Leave *Let Helm open the port on the router* on: it works with routers that have UPnP or
   NAT-PMP switched on. Press *Save*.
2. If Helm Cloud cannot open the port, add a rule in the router yourself ("Port forwarding"): protocol UDP, outside and inside port
   47800, to the address of the server shown on the page. Give the server a fixed address in the router.
3. Press *Check the route*. Your PCs and your browser try the port. A PC on another network than the server proves that it works
   from outside.

Helm Cloud finds your address on the internet through the router or Tailscale and notices when it changes. If you have a name for
it (dynamic DNS), enter that. If the page says that your router is not directly on the internet, your provider or a second router
is in front of it; ask the provider for a public IPv4 address. A firewall on the server has to let the port in, for example with
`sudo ufw allow 47800/udp`.

The port serves remote screens only. It lets in the two sides of a session that you have opened, with a password made for that
session, and leads nowhere else in your network. The picture stays encrypted between the PC and you. Switching it off closes the
port on the router again. PCs need the agent, and computers the Helm Viewer, from the version that brought this (2.1.11).

## RDP tunnel

*Tools → Open RDP tunnel* opens a single-use listener on the Pi (ports 33890-33899, default bind `127.0.0.1`).
To use it from your own machine either start the server with `-rdp-bind <Pi tailscale IP>` and point `mstsc` at
`<that IP>:<port>`, or `ssh -L 3389:127.0.0.1:<port> pi@pi` and connect to `localhost`. The agent only ever forwards to the
PC's own RDP port. Windows Home cannot host RDP – use the in-browser screen there.

## Wake-on-LAN

When a PC is set up, the agent turns Wake-on-LAN on in the network card (Windows power settings with Fast Startup off,
`ethtool` plus a saved setting on Linux, `pmset` on macOS; Wi-Fi cards are left alone). *Power > Wake it* on an offline PC then
sends the magic packet from another online PC on the same network; if there is none, the server sends it itself (only
works when the server is on that network). Some PCs also need Wake-on-LAN switched on in the BIOS, and Helm Cloud must have
seen the PC's MAC address while it was online.

## Network scan and remote install

*Network* scans a /24 (up to /22) from any online PC or from the server and lists the devices that answer, with name, MAC, open ports and whether they already run Helm. For a Windows PC you can choose **Install Helm…**: a helper Windows PC on the same network connects over PowerShell remoting with an administrator account you type (used once, never stored), downloads the MSI and installs it. The new PC then waits for your approval under Devices. This needs remote PowerShell on the target (`Enable-PSRemoting -Force` in an administrator PowerShell); for a PC in a workgroup that uses a local account, Windows may also need `LocalAccountTokenFilterPolicy=1`. Linux and macOS PCs are installed from *Add a PC*.

## Inventory

Hardware/OS inventory is collected from each online PC daily, stored on the server and shown on the device Overview (*Collect full inventory* refreshes). *Reports -> Hardware inventory* exports CSV.

## Activity

The Activity page shows a **Running now** panel (progress bar, percentage and current stage for each task, refreshed every 2 seconds), the last 7 days of finished tasks with their key stages, and the audit log with the console user behind each action (from 2.0.7 on). Percentages are reported for package/installer downloads, Windows updates and security scans; other tasks show stages only.

## Customize the installer, and the taskbar icon

On *Add a PC*, **Customize the installer** lets the person deploying choose, before downloading: the group and tags the PC joins, a name prefix, whether it must be approved in the portal (default) or is approved automatically, an organisation name, a support contact, and whether the taskbar icon and the *Request support* button appear. These settings belong to the enrollment token, so the same MSI template is used for everyone and nothing about the installer file changes; the PC applies them when it enrolls. A PC enrolled with manual approval shows as *Pending approval* in Devices and raises a "New PC waiting for approval" alert.

On Windows the agent shows a Helm icon in the notification area (it starts for each signed-in user, runs with that user's rights and stops when the service stops). Click it for a small menu: connection status, this PC's name, the support contact, *Request support* and *About* (there is deliberately no link to the portal). *Request support* creates a "Support requested" alert in the portal (at most one per minute). The icon reads a status file the service keeps in `C:\ProgramData\HelmPublic` that holds no secrets.

## Install as an app (PWA)

Open the console in Safari, Chrome or Edge and choose *Add to Home Screen* / *Install*. The app shell opens offline; data always comes from the server.

## The console

**Home** starts with what needs you (urgent alerts, PCs awaiting approval, unread chats) with the fix beside each item, then the
key numbers. *Customize* changes what it shows and in which order. **PCs** is a dense list that expands in place. A PC's page puts
Overview, Remote screen, Chat and Files first; the rest is grouped under *Manage*, *Protect* and *This PC*. On a phone there is a
bottom bar (Home, PCs, Inbox, Alerts, More).

**Edit**, at the top of a PC's page, changes its name, group, tags and notes. On a phone it is under **⋯**, with *Scan now* and
*Maintenance*.

**Power**, beside it, holds everything that switches it off, on or to sleep: restart or shut down now or after up
to 15 minutes, with a message to the person using it, cancel a planned one, lock, sleep, sign out, and hibernate on Windows and
Linux. For an offline PC it offers *Wake it*. Mac and Linux count the wait in whole minutes.

## Security notes

* Only you use the website; PCs only authenticate with a per-device secret (stored hashed on the server).
* Login: PBKDF2 password (≥12 chars), TOTP with replay protection, lockouts, 30-minute idle / 12-hour absolute sessions,
  `HttpOnly`/`SameSite=Strict` cookie, CSRF token, strict CSP, same-origin checks on WebSockets.
* Everything an agent reports is treated as untrusted text by the UI.
* Funnel makes the login page reachable from the whole internet – use a long password and keep the authenticator safe.
  Everything else (state file, signing key) stays on your machines. Back up `/var/lib/helm/state.json` and `keys/`.
* The MSI is **unsigned**, so Windows SmartScreen may warn on download; `msiexec` from an elevated prompt is unaffected.
  Sign it with your own code-signing certificate if you distribute it widely.

## Security hardening

A penetration test of a private test instance covered login, sessions, 2FA, roles, injection, file paths, the agent channel and request limits. Hardening from it:

- Lockout buckets are per account name, so one person's failed attempts cannot lock out another.
- Each TOTP code can be used once, even when two requests arrive at the same moment.
- Data sent by agents (host name, MACs, IPs, errors, progress) is cleaned and size-limited.
- Agents that are not yet approved cannot raise support requests.
- Slow request bodies are cut off after 30 seconds.
- Extra headers: Permissions-Policy, COOP, CORP.

Run Helm Cloud behind Tailscale ACLs or an allow-list where you can, and keep admin accounts on 2FA. Admins can run commands on enrolled PCs by design.

## Antivirus false positives

See [ANTIVIRUS.md](ANTIVIRUS.md).

## Christmas look

From 1 December to 6 January the console shows lights and snow, and the agent's taskbar icon, status card, panel and chat page dress
up too (a Mac shows a snowflake in the menu bar). Status colours keep their meaning. It goes away by itself on 7 January. Each
console user can switch it off under *Settings → Look*.

## Appearance and brand colour

Settings, Appearance: mode (system, light, dark; the top-bar button toggles it), accent colour (six palettes checked for contrast) and density are saved in the browser, so each person sees their own. The brand colour (Settings, Look, Brand colour) is shared by everyone and is also the colour of the agent on each PC; viewers cannot change it. The console is always Helm Cloud: it has no custom name or logo.
