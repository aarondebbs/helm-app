# First-run checklist (do this on a Windows 10/11 VM with a snapshot)

The agent's Windows-specific parts (service, session helper, screen capture/input, registry, PowerShell scripts, MSI)
were compiled and statically checked, but never run on Windows during development. Work through this list once.

## Install / uninstall
- [ ] `msiexec /i Helm-Agent.msi /qn SERVER=… TOKEN=…` (elevated) finishes without error; add `/l*v install.log` to get a log.
- [ ] Service **HelmAgent** exists, Automatic, running as LocalSystem, recovery = restart (`sc qfailure HelmAgent`).
- [ ] PC shows as *Pending approval*; after approval it shows Online with CPU/RAM/disk.
- [ ] `HKLM\SOFTWARE\Helm\Agent` has Server, ConsentMode (if given), ProductCode — and **no EnrollToken** after enrolment.
- [ ] `C:\ProgramData\Helm` exists and is only accessible to SYSTEM/Administrators. Logs are in there (`agent.log`).
- [ ] Reboot → agent comes back by itself. Kill `helm-agent.exe` in Task Manager → service restarts within seconds.
- [ ] Re-run the MSI with a higher version and **no** SERVER/TOKEN → upgrades, Server value is kept, still Online.
- [ ] Apps & features → uninstall: service, folder, registry key and `C:\ProgramData\Helm` are removed. Also try *Tools → Uninstall agent*.

## Features (Overview → each tab)
- [ ] Inventory, Processes (end a test notepad), Services (stop/start a harmless one), Event logs.
- [ ] Updates: *Check for Windows updates*, install one; *Check for app updates (winget)* on a PC with winget; upgrade one app.
- [ ] Power (button at the top of the PC's page): *Lock*, *Restart* in 5 minutes, then *Cancel a planned one*; message pop-up shows on the signed-in user's desktop.
- [ ] Files: browse, upload a file, download it, rename, delete; try deleting `C:\Windows` (must be refused).
- [ ] Terminal: PowerShell (`whoami` → `nt authority\system`), cmd.
- [ ] USB: on a plan with USB drives *Blocked*, plug in a stick: it does not open and a message appears. Approve it under *USB and programs*: it opens without replugging. *Read only*: a file opens, saving fails. *Allowed*: everything works again.
- [ ] Programs: add `notepad.exe` to the plan, start Notepad: it closes with a message. A renamed copy closes too.

## Remote screen (most important to verify)
- [ ] User signed in, consent *prompt_if_present*: Allow prompt appears on the user's screen; Deny → console shows refusal; Allow → picture, mouse, keyboard, scroll, typing of text and shortcuts (Ctrl+C etc.) work; the banner is visible and clicking it ends the session.
- [ ] Lock the PC / sign out: reconnect → you see the sign-in screen and can type the password of a local admin.
- [ ] *Ctrl+Alt+Del* button on a locked PC with `SoftwareSASGeneration` not set: the sign-in opens and the value is not set afterwards. With the value 0: a message says that a policy forbids it.
- [ ] Nobody touches the PC for 5 minutes: the session starts without a question. *Connect now* starts one while the question is on the screen, and the banner shows. *always_prompt*: no Connect now.
- [ ] Remote screen: switch your Wi-Fi off for 20 seconds. It shows Reconnecting and goes on, and nobody at the PC is asked again.
- [ ] Remote screen: sign out on the PC, sign in again, then restart it. The session goes on each time.
- [ ] Remote screen: click the red banner from afar (it moves aside), then at the PC (the session ends and says why).
- [ ] Remote screen opens Helm Viewer; without Helm Viewer the page offers the installer and the browser.
- [ ] Helm Viewer: its icon shows in the Start menu, on the taskbar and under Settings > Apps. Opened from the Start menu it shows its version. After the server got a newer version, *Update now* installs it without a question from Windows.
- [ ] Leave a locked PC connected for 3 minutes: the picture and the clock go on.
- [ ] Try a high-DPI display and a two-monitor PC (only the primary is streamed).
- [ ] Windows Home PC: confirm everything above works (this is the Home substitute for RDP).

## RDP tunnel (Pro PC)
- [ ] *Tools* shows RDP status; Enable → status Enabled; Open tunnel → connect with mstsc through it; tunnel closes after use/expiry.

## Self-update
- [ ] Publish version 0.1.1 (`./build.sh 0.1.1`, copy `out/server-data/releases`), *Tools → Update agent now* → agent restarts and reports 0.1.1.
- [ ] After a good update, `C:\Program Files\Helm` holds only `helm-agent.exe` once the agent has restarted another time, and `update.log` in `C:\ProgramData\Helm` says that the version works.
- [ ] With a test PC chosen under Settings → Updates, a new version reaches only that PC; *Release* gives it to the others.

## Security scan, automation & deployment
- [ ] *Security → Scan now* on one PC: software list, config checks, ports and patches all populate; compare a few config results with the PC's real settings.
- [ ] Run a script from *Automation* (e.g. `hostname`) on one PC; output and exit code appear in the run.
- [ ] Create a daily schedule, use *Run now*; confirm results per PC.
- [ ] *Software → Deploy* a winget package (e.g. 7zip.7zip) to a test PC; then uninstall it.
- [ ] Upload a small .msi, deploy it; a wrong hash must be rejected by the agent.
- [ ] Settings → Telegram *Send test* arrives; take a PC offline and confirm the alert + message.

## Linux agent (test on a Debian/Ubuntu/Raspberry Pi OS machine or VM)
- [ ] Run the install command from *Add a PC*; the machine appears (approve it); `systemctl status helm-agent` is active.
- [ ] Overview, Processes, Services (start/stop a harmless service), Logs, Terminal and Files work.
- [ ] *Updates → check* lists apt updates; installing one succeeds; *reboot-required* is reflected.
- [ ] *Security → Scan now*: ports, config checks (compare with `ufw status`, `sshd -T`) and software appear.
- [ ] Deploy an apt package (e.g. `htop`) and an uploaded `.deb`; remove the apt package again.
- [ ] *Tools → Update agent now* after publishing a newer version restarts the service on the new version.
- [ ] *Tools → Uninstall agent* removes the service, binary and `/etc/helm-agent`.

## Scan, automation and deployment extras
- [ ] Settings -> Updates: with a published release, *Check now* shows the new version; *Update PCs now* upgrades a test PC; *Update this server* restarts and returns.
- [ ] Device Overview shows stored hardware inventory with "Collected ... ago"; Reports -> Hardware inventory downloads.
- [ ] Account -> 2FA: enable, confirm, disable, enable again.
- [ ] Dark mode toggle persists after reload.
- [ ] Linux/macOS: personalised script from Add a PC enrols the machine; macOS .pkg + `helm-enroll.conf` enrols.
- [ ] Install the MSI/exe on a PC with Defender/Bitdefender: no detection; note any in `docs/ANTIVIRUS.md`.

## Remote screen: input and clipboard

- [ ] One monitor: the picker is hidden, the screen looks and behaves exactly as before.
- [ ] Two or more monitors: the picker appears; switching shows the other monitor and the mouse lands on the right spot on it (including a monitor placed left of or above the main one).
- [ ] Unplug or plug in a monitor during a session: the picker updates within a few seconds and the session survives.
- [ ] Send my clipboard: copy text in the browser, press the button, paste on the PC (try accented letters and emoji).
- [ ] Get PC clipboard: copy text on the PC, press the button, paste in the browser. If the browser blocks copying, a box with the text appears.
- [ ] View only: clipboard buttons do nothing, the monitor picker still works.
- [ ] Throttle the connection (or use a slow link): the picture gets coarser and the frame rate drops instead of lagging, then recovers when the link does.

## Fixes and patching

- [ ] Security page: Fix on the firewall finding turns the firewall on; the finding is gone after the rescan.
- [ ] Update vulnerable software: a program with a newer winget version updates and the rescan shows the CVEs gone; a program winget does not know gives the "no newer version" message and the "no update published" badge.
- [ ] Findings page of a PC: *Apply recommended fixes* shows the ticked and unticked steps; after it runs, the results match the PC and the list of findings is shorter.
- [ ] Replace an old Python: the current one is installed, the old one is gone, `py --version` answers.
- [ ] Block port 445: another PC can no longer open a shared folder on it; *Unblock* brings it back.
- [ ] Patch window: set a window a few minutes ahead, watch the PC install updates, then check the activity log.

## Remote screen: smoothness

- [ ] Choose "Up to 60 fps": moving a window, typing and scrolling look fluid and the picture stays sharp when still.
- [ ] Drag a window quickly or play a video: the quality drops a little but the frame rate holds; it sharpens again when things stop moving.
- [ ] Mouse pointer follows your hand without trailing (the browser now sends pointer moves about 70 times a second).
- [ ] Half size and Low quality are still available and clearly faster on a slow link.
- [ ] Leave a session open for 30 minutes at 60 fps: no memory growth in `helm-agent.exe` (Task Manager) and no stutter.
- [ ] Switching monitors, changing resolution and the sign-in screen (Ctrl+Alt+Del) still work.

## Wake-on-LAN and network scan

- [ ] Wake-on-LAN: shut down a PC, press *Power > Wake it* from a PC on the same network; then with no helper PC online (server on the same network).
- [ ] Network scan from a PC and from the server; the hosts match your router's list.
- [ ] *Install Helm…* on a second Windows PC with remote PowerShell enabled; the PC appears for approval. Try a wrong password (clear error, nothing stored).
- [ ] Add a viewer user; confirm they cannot change anything, open a remote screen, or see tokens.
- [ ] Save the authenticator key in a password manager and sign in with its code.
- [ ] Install the console as an app on iPhone and Android; open it offline.

## Custom installers and the tray icon

- [ ] Install an MSI created with *Customize the installer* (group, tags, prefix, org, support text): the PC appears with them; with manual approval it waits, with automatic approval it goes online.
- [ ] The Helm icon appears in the taskbar notification area within ~30 s of install and after sign-in; left and right click both open the menu.
- [ ] Menu shows org, status, this PC, support text; there is no *Open Helm portal* item; *Request support* raises an alert in the portal.
- [ ] Icon turns amber while pending/connecting and grey when offline; disappears when *Show the Helm icon* is off.
- [ ] Stop the server, restart the PC and sign in: the icon appears with your organisation and says that the server does not answer. Start the server: the PC is online within about two minutes.
- [ ] Switch users (Fast User Switching): each user gets their own icon. Restart Explorer: the icon comes back.
- [ ] Upgrade and uninstall the MSI: no "files in use" prompt and no reboot request (the service stops the icons first).

## Remote screen on a slow link

- [ ] Remote screen over a slow or remote link: no growing lag, the Stats line shows the link delay and what the connection carries; typing and clicking feel immediate.
- [ ] After opening a large photo or a new window, typing is fluid again at once (it used to stay at 3 fps for seconds).
- [ ] Text areas look crisp after ~0.3 s of stillness; scrolling a page stays smooth.
- [ ] An open old browser tab (before upgrading the server) still shows the screen.
- [ ] Taskbar menu has no *Open Helm portal*.
- [ ] Updates tab on Windows shows Windows Update and Apps (winget); on Linux only System updates.

## Remote screen files and restart prompts

- [ ] Drag a file onto the remote screen: it appears in the chosen folder on the PC; a second drop of the same name asks before overwriting.
- [ ] A PC with a pending restart shows the banner on Overview and a *Restart pending* alert.

## Tray chat and messages

- [ ] The taskbar icon's menu and status card show *Chat with support*; clicking it opens the chat window. Send reaches the Inbox.
- [ ] A message from the console opens the window by itself within about 5 seconds, without taking the keyboard away from another program.

## Chat window

- [ ] Text is readable in light and dark mode, Enter sends, Shift+Enter starts a new line, the window can be resized.
- [ ] While the window is behind others, a new message flashes its taskbar button and the console shows *delivered*; it shows *seen* once the window is in front.
- [ ] The camera button takes a picture of the screen without the chat window in it; it can be looked at and removed before sending.
- [ ] A file can be attached with the paper clip, dropped on the window and pasted. It opens from the Inbox.
- [ ] A file or picture sent from the console asks for a code. A file arrives as a card, and is saved in Downloads. Opening a saved program shows the usual Windows warning.
- [ ] While you write in the console, the window on the PC says who is typing, under the last message and at the top.
- [ ] After a restart of the PC the conversation is still there.
- [ ] The first visit to the Inbox makes the chat key. A second browser or a phone asks for it and then shows the same chat, pictures included.
- [ ] The safety code at the top of the window matches the one behind *End-to-end encrypted* in the console.
- [ ] The Telegram, e-mail and phone alert for a new message names the PC and leaves out the text.
- [ ] Mac: the same from the menu bar icon, after installing the new package. Command-C and Command-V work in the chat.
- [ ] Linux desktop: *Chat with support* is among the programs; a message opens the window.

## Device pictures and branding

- [ ] The PC list shows the right picture for a laptop and for a desktop (a battery means laptop).
- [ ] A token with a logo and colour: the chat window on the PC shows the logo and colour.


## Disk encryption

- [ ] On a Windows Pro PC with a TPM: press *Turn on BitLocker*. The card says "Starts after a restart" and shows a key ID.
- [ ] Restart. The card changes to "Encrypting" and then "Encrypted". `manage-bde -protectors -get C:` at the PC lists the same key ID.
- [ ] Run `manage-bde -forcerecovery C:` and restart. The blue screen shows the key ID from the card, and the key from *Show key* opens the PC.
- [ ] Within ten minutes of coming back online the PC has a new key, and the old one is listed under *older keys*.
- [ ] A PC that was already encrypted shows a stored key without anyone doing anything.
- [ ] On a Mac: press *Turn on FileVault*, sign out, type the password. After signing in the card shows a stored key.

## Modules and plans

- Connect a PC: create the installer, run it, the console opens the onboarding by itself within a few seconds. A second PC with the same installer is refused.
- Choose Remote management + Antivirus: Antivirus page shows Microsoft Defender with a version and "Up to date". Press Quick scan.
- Choose Threat detection: open its page, check the flagged list is sensible, isolate for 30 minutes, confirm the PC still shows online in the console but cannot browse the web, then Release.
- Remove Remote management from the plan: Remote screen, Files and Terminal vanish from the pane and the console refuses those commands.
