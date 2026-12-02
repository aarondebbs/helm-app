'use strict';
/* Helm console: What's new. Newest first. Each entry lists what is New, Improved or Fixed in plain words. */
const CHANGELOG = [
  { v: '1.5.4', date: '2026-12-02', title: 'Choosing a plan for a PC', fixed: [
    'After you choose a plan for a PC, its header and menu now update straight away. Before, they kept showing the old plan\'s modules until you reloaded the page.',
    'A plan with its own update window and no days ticked no longer breaks the Plans page or the plan editor.',
  ] },
  { v: '1.5.3', date: '2026-12-02', title: 'Sign-in on iPhone', fixed: [
    'The sign-in page no longer opens scrolled down with its top hidden under the iPhone status bar. It stays put, and the keyboard only opens when you tap a field.',
  ] },
  { v: '1.5.2', date: '2026-12-02', title: 'Sign-in on small phones', fixed: [
    'The sign-in page no longer pushes the form off the bottom of a small phone screen: the header is slimmer and the whole form fits.',
  ] },
  { v: '1.5.1', date: '2026-12-02', title: 'Default plans and custom plans', new: [
    'The Plans page now has two parts: your own plans, and the five default plans. Default plans never change; Customise makes a copy you can edit.',
    'The plan editor has a tab for General, Remote management, Antivirus, EDR and Self management. A tab is greyed out until its module is ticked.',
  ], improved: [
    'The Download agent page now tells you to choose a plan instead of listing modules.',
  ] },
  { v: '1.5.0', date: '2026-12-02', title: 'Plans and Self management', new: [
    'Plans: named, reusable sets of modules and settings (update window, antivirus schedule, automatic fixes, PC options). Edit a plan and every PC on it follows. Override any section for a single PC from its Plan tab.',
    'Self management: a built-in plan where the agent looks after the PC on its own. It installs updates and restarts, applies safe fixes, removes threats, isolates a PC on a strong EDR signal and keeps apps and services healthy. Choose whether it keeps working when the server cannot be reached.',
    'Linux PCs now get a real terminal: colours, full-screen programs such as top and nano, and resizing.',
    'A new loading screen and a sign-in page that matches the website.',
  ], improved: [
    'Agents older than 1.5.0 still get patched and fixed by the server according to their plan.',
    'Onboarding starts with a plan instead of a list of modules.',
  ] },
  { v: '1.4.0', date: '2026-12-02', title: 'Windows server installer', new: [
    'The Windows server now has a normal installer, Helm-Server.msi. It sets up the service, then Start menu > Helm > Helm server setup creates the administrator. No PowerShell needed.',
  ], improved: [
    'Release notes on GitHub now include the Improved list.',
  ] },
  { v: '1.3.0', date: '2026-12-02', title: 'App store', new: [
    'Software now opens on an App store: about 65 common apps with their real logos, grouped by category. Tick as many as you like and install or remove them on any PCs, a group or a tag.',
    'Search everything finds any app in winget (Windows) or Homebrew (Mac) and installs it the same way.',
    'Start an install now or at a set time. Scheduled installs are listed on the page and can be cancelled.',
    'Installs and removals now work on Macs through Homebrew, and show up under Automation > Run history with a result for every PC.',
  ], improved: [
    'Your own packages and uploaded installers moved to the Your packages tab.',
  ] },
  { v: '1.2.2', date: '2026-12-02', title: 'Phone screen fixes', improved: [
    'On a phone the PC page, side menu and drawers now start below the status bar instead of being cut off at the top.',
  ] },
  { v: '1.2.1', date: '2026-12-01', title: 'Live vitals on every PC', new: [
    'The top of each PC page now shows processor, memory, each drive and uptime as meters that turn amber and red as they fill up.',
    'Macs now show the Remote screen tab, and Open in Helm Viewer works on them. The Mac needs Screen Recording and Accessibility permission for Helm.',
    'Helm Viewer for Mac keeps the clipboard in sync both ways while a session is open (text only; off in view-only sessions).',
  ], improved: [
    'Settings on a phone shows every section again, with the search box on its own row.',
    'Installer tabs show the Windows, Mac and Linux logos.',
    'The top bar no longer slides under the status bar when Helm is installed on a phone.',
    'The Status list no longer repeats the numbers the meters already show.',
  ] },
  { v: '1.2.0', date: '2026-12-01', title: 'Alerts on your phone', new: [
    'Settings > Alerts > Phone notifications turns on lock-screen alerts for this phone or browser. They are the same alerts Telegram and e-mail get, delivered with the screen off. It works from the installed app (Add to Home Screen); on an iPhone it only works from the Home Screen app.',
    'A Send a test button shows how an alert will look on the device, and Turn off removes it.',
  ] },
  { v: '1.1.0', date: '2026-12-01', title: 'A livelier Updates page, agent settings per PC, more colours', new: [
    'Settings > Updates is rebuilt: a status card that says whether you are up to date, how long ago Helm checked, how many PCs already run the latest agent (with the ones still waiting), the agent builds ready to roll out, and a version timeline with the log of each release.',
    'Each PC has an Agent settings panel (PC > Plan & modules). It holds the tray icon, Request support button and support contact. Changes reach the PC right away when it is online.',
    'Helm can now update itself on a schedule: choose days, a start time and a window in Settings > Updates. It waits while a remote screen or terminal is open.',
    'Eight more accent colours: Green, Lime, Sky, Indigo, Fuchsia, Red, Orange and Copper.',
  ], improved: [
    'Agents on PCs now always use the name, logo and brand colour of this console, and follow it when you change them. The installer no longer asks for a logo, colour or organisation name.',
    'Settings > Look > Branding has a Brand colour. It becomes the default accent of the console and the colour of the agent on every PC.',
    'Maker logos now lists the three systems (Windows, macOS, Linux) instead of every maker.',
  ], fixed: [
    'Helm Viewer no longer drops the session when the screen changes a lot, for example when you move many windows. The server also says why a session ended instead of a bare closed (1000).',
    'Open in Helm Viewer shows a clickable link, a Copy link button and a two-step check when the browser does nothing.',
  ] },
  { v: '1.0.36', date: '2026-12-01', title: 'Helm Viewer no longer drops when the screen changes a lot', fixed: [
    'Moving many windows at once could produce a picture too big for the relay, which ended the session with Disconnected: ws: closed (1000). Large pictures now go through.',
    'When the PC ends a session, the viewer now says so instead of a bare closed (1000).',
  ] },
  { v: '1.0.35', date: '2026-12-01', title: 'Open in Helm Viewer is easier to get working', improved: [
    'If Open in Helm Viewer seems to do nothing, the console now shows an Open Helm Viewer link you can click yourself, a Copy link button, and a two-step check (Win+R, helm://test) that tells you whether the problem is the browser or the install.',
  ] },
  { v: '1.0.34', date: '2026-12-01', title: 'Built for the phone, and three more look options', new: [
    'On a phone, PC names now have room to read, the key-number tiles sit apart with a gap, filters scroll sideways instead of wrapping, and the Settings sections scroll in one row.',
    'Tapping the search box on a phone opens the command bar full screen, so you can jump to a PC or page, or run an action, with the keyboard up.',
    'Buttons and filters are larger to tap on touch screens, and the drag handle in Customize is hidden there. The arrow buttons move widgets on a phone.',
    'Settings > Look has a Text size choice (Small, Default, Large, Larger), Soft corners, and a Tinted menu that picks up your accent colour.',
  ] },
  { v: '1.0.33', date: '2026-12-01', title: 'Helm Viewer shows where the time goes', new: [
    'The Helm Viewer title bar now also shows how long this computer takes to decode each picture, next to capture, encode and link times. That tells us whether a slow picture is the PC, the connection or the computer you are viewing from.',
    'The viewer keeps these numbers in a log file, helm-viewer-stats.log, in your temporary folder (type %TEMP% in File Explorer). Send me its last lines after a slow session.',
  ] },
  { v: '1.0.32', date: '2026-12-01', title: 'Uptime on every PC, a command bar and a clearer Alerts page', new: [
    'Each PC\'s Overview now opens with its last 30 days of uptime and a Suggested fixes list built from what Helm knows: offline, low disk space, high memory or processor use, serious findings, no scan yet, or dropping out often. Each fix has a button to the right place.',
    'Press Ctrl K (Cmd K on a Mac, or / outside a field) to open the command bar: jump to any PC or page, or run an action such as Scan all PCs or switching to dark mode.',
    'The Alerts page has summary figures, a filter by level, Acknowledge all, the PC\'s 30-day strip on each alert, and the same layout as Home.',
  ] },
  { v: '1.0.31', date: '2026-12-01', title: 'A fully customizable Home', new: [
    'Keep several dashboards on Home, each with its own name and widgets, and switch between them with tabs. Customize can add, rename, duplicate and delete them.',
    'Drag a widget row to move it. The arrow buttons still work, and each widget can now be one third, half, two thirds or the full width, and fit its content, be short and scroll, or be tall.',
    'Every widget has Options: how many rows it shows, the time range, a single group of PCs, which key numbers appear, and more. You can add the same widget more than once.',
    'Four new widgets: Uptime strips (30 days for every PC or one group), Pinned PCs, Quick actions, and Notes. There is also a Status board starting layout.',
    'Layouts you saved before carry over as your first dashboard.',
  ], fixed: [
    'On Home, the number in tiles such as "2 of 4" was drawn smaller than the rest of the figure. It is now the same size.',
  ] },
  { v: '1.0.30', date: '2026-12-01', title: 'More movement between pages', new: [
    'Pages now ease in when you open them: the heading first, then the panels, with lists and tables arriving row by row.',
    'Figures on Home count up to their value, the menu marker grows in on the page you are on, and notices slide in from the side and leave the same way.',
    'Cards lift slightly under the pointer and buttons press in when clicked.',
    'All of it follows Settings > Look > Animations. Reduced and Off keep everything still, and so does your device reduced-motion setting.',
  ] },
  { v: '1.0.29', date: '2026-12-01', title: 'Status strips, a reachability chart and motion', new: [
    'Every PC now shows a strip of its last 30 days in the PC list: one cell per day, green when it was reachable all day, amber with some downtime, red when mostly offline. Helm counts reachability once a minute, so the strips fill in from today.',
    'A Reachability chart on Home shows how many PCs were reachable hour by hour over the last day or week. It is part of the new Uptime Home layout (Customize > Uptime) and can be added to any layout.',
    'A new look called Uptime: light, blue accent and a paper-white menu. Pick it in Settings > Look.',
    'Animations: strips fill in, the chart line draws itself, Home panels rise into place and dialogs ease in. Settings > Look > Animations can set them to Reduced or Off, and your device reduced-motion setting is respected.',
    'Colour-blind safe status colours (blue and orange instead of green and red) in Settings > Look.',
  ], improved: [
    'Choosing a look no longer resets your animation and colour-blind choices.',
  ] },
  { v: '1.0.28', date: '2026-12-01', title: 'Settings redesigned, and looks to choose from', new: [
    'Four ready-made looks in Settings > Look: Helm, Daylight, Ledger (paper-white, square corners, tight rows) and Night watch (low glare, amber, small type). Pick one with a click, then adjust mode, accent colour, row spacing, corner shape and menu style yourself.',
    'Your look is saved to your account and follows you to your other devices and browsers.',
    'Settings has a new layout: a section list on the left, each topic with its title beside its controls, and a search box that looks through every setting at once.',
  ], fixed: [
    'E-mail notifications had dropped out of the Settings tabs; they are back under Alerts.',
  ] },
  { v: '1.0.27', date: '2026-12-01', title: 'A Home page you arrange yourself', new: [
    'Customize your Home: choose which widgets show, put them in your order and make each full or half width. Widgets: Needs you, Key numbers, Fleet, Offline PCs, Low disk space, Remote sessions, Recent activity and Makeup. Start from a ready layout (Overview, Helpdesk, Security or Just the essentials) and adjust it. Your layout is saved with your account, so it is the same on every browser.',
  ] },
  { v: '1.0.26', date: '2026-12-01', title: 'Custom alert rules and a Helm Viewer installer', new: [
    'Custom alert rules: on the Alerts page build your own rules. Alert when CPU or memory stays above a limit, free disk space drops below one, a PC has not restarted in weeks, a PC is offline for your own length of time, a program is installed or missing, or a service is not running. Each rule covers all PCs, a group or a tag, has its own severity, and can also send to Telegram and e-mail and to a webhook (Slack, Teams, Discord or any address that accepts JSON). There are ready-made examples to start from, and a Send test button.',
    'Helm Viewer now has a proper installer (Helm-Viewer-Setup.msi): it installs for all users, adds a Start menu entry and shows in Settings > Apps, so it can be removed and installed again without hunting for the download. The portable app is still offered next to it.',
  ] },
  { v: '1.0.25', date: '2026-12-01', title: 'Helm Viewer shows what limits the speed', better: [
    'The Helm Viewer title bar now also shows how long the PC takes to capture and encode a picture, the connection delay, how many pictures are in flight and the target frame rate, so a slow session can be traced to the PC, the picture or the link.',
  ] },
  { v: '1.0.24', date: '2026-12-01', title: 'Autofilled authenticator codes', fixed: [
    'Code boxes now keep only the digits you type or autofill, so a code filled in by a password manager as "123 456" can no longer be cut short or rejected.',
  ] },
  { v: '1.0.23', date: '2026-12-01', title: 'Authenticator codes from 1Password now work', fixed: [
    'Changing or turning off two-step verification, and signing in, rejected codes copied from 1Password and some other apps. They show the code as "123 456" and the box cut it off or the space made it invalid. Codes are now accepted with spaces or a dash, however they were copied.',
  ] },
  { v: '1.0.22', date: '2026-12-01', title: 'Helm Viewer: a native remote screen app', new: [
    'Helm Viewer is a Windows app for administrators. On a PC\'s Remote screen tab choose Open in Helm Viewer: it opens its own window, signs in with a one-time link (nothing to type), and controls the PC with the Windows key, Alt+Tab, full screen (Ctrl+Alt+Break), several displays, clipboard, and quality and frame rate settings. Download it once from the Remote screen tab.',
  ], better: [
    'The PC end now takes exact hardware key presses from the viewer, works the same on Windows and Mac PCs, and lets go of any held key (Alt, Windows) if the viewer disconnects.',
  ] },
  { v: '1.0.21', date: '2026-11-30', title: 'Taskbar flyout fix', fixed: [
    'The taskbar flyout from 1.0.20 did not appear: it was placed above the top of the screen because the screen position was passed to Windows the wrong way. It now opens right above the taskbar.',
  ] },
  { v: '1.0.20', date: '2026-11-30', title: 'Taskbar icon opens a proper flyout', fixed: [
    'Clicking the Helm icon in the Windows taskbar now opens a card right above the taskbar, like the built-in Windows flyouts, instead of a separate browser window that cut things off. It follows light or dark mode, shows the status, this computer, who manages it, the version, Chat with support and Request support all at once, and closes when you click elsewhere or press Esc.',
  ] },
  { v: '1.0.19', date: '2026-11-27', title: 'Remote screen: see what limits the speed', better: [
    'The remote screen stats line now also shows what the PC is doing: how long a capture and an encode take, the connection\'s own delay, how many pictures are in flight and the target frame rate. Use it to see whether the PC, the picture size or the connection is the limit.',
  ] },
  { v: '1.0.18', date: '2026-11-25', title: 'Helm icon opens a window', fixed: [
    'Clicking the Helm icon in the Windows taskbar (left or right click) or the Mac menu bar now always opens the status window. Before, a right-click still showed a plain popup menu.',
  ] },
  { v: '1.0.16', date: '2026-11-25', title: 'Refresh button, one-click Remote Desktop file', new: [
    'A Refresh button on the PCs page updates the list straight away (it also updates itself every few seconds).',
    'Tools → Remote Desktop: after opening the tunnel, Download .rdp file gives you a ready file that opens Windows Remote Desktop (or Microsoft Remote Desktop on a Mac) at the tunnel. It is a real Remote Desktop connection, so it runs at full speed and is the best choice for long sessions.',
  ] },
  { v: '1.0.15', date: '2026-11-25', title: 'Much faster remote screen, a proper status window', new: [
    'Clicking the Helm icon (Windows tray or Mac menu bar) now opens a small status window in the same style as this console: connection state, who manages the PC, version, Chat with support and Request support. Right-click still gives the short menu.',
  ], better: [
    'Remote screen is no longer limited to about 5 frames per second over a distant connection. Helm used to keep only two pictures in flight, so a 400 ms round trip capped it near 5 fps. It now keeps as many in flight as the connection needs, starts at up to 30 fps, and slows down only when a queue actually builds up.',
  ] },
  { v: '1.0.14', date: '2026-11-25', title: 'Remote screen on macOS', new: [
    'Remote screen now works on Macs, in the browser like on Windows: view and control the Mac, with the same quality and speed settings. The person at the Mac is asked to allow it unless the PC is set to unattended.',
    'Each Mac has to allow Helm once under System Settings, Privacy & Security: Screen Recording to see the screen and Accessibility to use the mouse and keyboard. If one is missing, the session says which. The remote screen comes with the .pkg installer, not the script installer.',
  ], better: [
    'The Remote screen button now shows on Macs too.',
  ] },
  { v: '1.0.13', date: '2026-11-25', title: 'Mac installer, menu-bar icon, scans without ClamAV', new: [
    'A Helm icon in the Mac menu bar (at the top of the screen) shows whether the Mac is connected, and offers Chat with support, Request support and About. It comes with the .pkg installer.',
    'Antivirus scans now work on Macs without ClamAV. Helm checks every app and installer with Gatekeeper and XProtect and lists anything Apple rejects. A rejection is something to look at, not proof of malware.',
  ], fixed: [
    'The Mac .pkg no longer installs silently and does nothing. It now finds the enrollment file in Downloads, Desktop or beside the package, and if there is none it tells you on the Mac what to do. The console lists the two steps in order.',
    'Scan failed with an error on every PC that does not use ClamAV.',
  ] },
  { v: '1.0.12', date: '2026-11-25', title: 'PC options, retried setup, offline fixes', new: [
    'PC options (Plan & modules): turn Windows Fast Startup off for Wake-on-LAN from shutdown, and turn on Linux real-time antivirus, per PC. Both are off until you choose. Real-time on a Linux PC that already had it is switched off when you untick it.',
    'Setup that fails or leaves something not ready is retried once a day, up to five times. After that the PC shows a warning on its Antivirus tab.',
  ], fixed: [
    'Saving a plan for an offline PC now really queues its setup for when it connects. Before, the queue was only filled for PCs that were online.',
    'Releases build by themselves again: a check on every push to main and every 15 minutes.',
  ] },
  { v: '1.0.11', date: '2026-11-25', title: 'System marker on every PC', new: [
    'Each PC picture now has a small system marker: a window for Windows, an apple for macOS and a penguin for Linux. They are the standard emoji of your device, not company logos.',
  ] },
  { v: '1.0.10', date: '2026-11-25', title: 'Maker logos, and setup waits for offline PCs', new: [
    'Maker logos: under Settings → Appearance → Maker logos, upload the official PNG for Dell, Lenovo, Raspberry Pi, Windows and so on. It replaces the drawing on every PC from that maker, and a maker logo wins over the system logo. Helm does not include any company logos itself.',
  ], fixed: [
    'If you save a plan while a PC is offline, its setup (antivirus engine, Wake-on-LAN, firewall tool) now runs when the PC next connects instead of being dropped.',
  ] },
  { v: '1.0.9', date: '2026-11-25', title: 'Missed scans run when the PC starts', better: [
    'A PC without real-time protection that was off during the quiet hours now gets its overdue quick scan about two minutes after it connects. A weekly full scan that is overdue still waits for the quiet hours.',
  ] },
  { v: '1.0.8', date: '2026-11-25', title: 'Reusable installer, Linux real-time protection, scheduled scans', new: [
    'Reusable installer: one installer you can run on many PCs, valid until you revoke it (or for 7, 30 or 90 days, or a number of PCs). Find it under Download agent. PCs it enrols still wait for you to set their plan.',
    'Real-time protection on Linux: on PCs with 2 GB of memory or more, setting up Antivirus also starts ClamAV\'s on-access scanner for /home and /tmp. Smaller PCs such as older Raspberry Pis skip it and say why.',
    'PCs without real-time protection get a quick scan every day and a full scan every week, started between 01:00 and 06:00.',
  ] },
  { v: '1.0.7', date: '2026-11-25', title: 'Scan progress, antivirus update fix, real-time protection', new: [
    'Antivirus scans, intelligence updates and component setup now appear under Running now in Activity. ClamAV scans show files scanned, a percentage and the current folder. Microsoft Defender does not report a percentage, so Helm shows how long the scan has run.',
    'On Windows Helm switches Defender real-time protection back on at every intelligence update and when a plan is set up, and says so plainly when Windows will not allow it.',
  ], fixed: [
    'Update intelligence on Linux no longer fails with Problem with internal logger or a locked freshclam.log.',
  ] },
  { v: '1.0.6', date: '2026-11-25', title: 'The agent turns on Wake-on-LAN', new: [
    'The agent now turns on Wake-on-LAN on the PC\'s network card when a PC is set up, and from Plan & modules → Set up this PC. Windows: card power settings, and Fast Startup is turned off so a shut-down PC can still wake. Linux: ethtool plus a saved setting. Mac: pmset. Wi-Fi cards are left alone.',
  ] },
  { v: '1.0.5', date: '2026-11-25', title: 'Set up components now works on up-to-date agents', fixed: [
    'Set up components and the automatic install when a plan is assigned failed with unknown command on agents that were fully up to date. The agent did not know the command. It does now.',
  ] },
  { v: '1.0.4', date: '2026-11-25', title: 'Change logs in the console, hourly update checks', new: [
    'Settings → Updates → Versions and release logs now shows the real change log of every version, not a link.',
  ], better: [
    'Helm checks for new versions every hour instead of every six.',
    'The sign-in page no longer fills in admin as the username.',
  ] },
  { v: '1.0.3', date: '2026-11-25', title: 'Older agents no longer show an error', fixed: [
    'PCs still running an agent from before 1.0.1 no longer fail with unknown command module.install. Helm carries on with the antivirus update, and Set up components tells you to update that PC first.',
  ] },
  { v: '1.0.2', date: '2026-11-25', title: 'A proper About and Updates section', new: [
    'Settings → Updates now opens with the Helm logo and the exact version this server runs, like winver.',
  ], better: [
    'The GitHub repository field is gone. Every Helm updates from the same place, so it is no longer asked for.',
  ] },
  { v: '1.0.1', date: '2026-11-25', title: 'Plans install what they need, clearer activity, separate tabs', new: [
    'Choosing a plan now installs the parts it needs on the PC: ClamAV on Linux, a firewall tool for isolation, a Defender check on Windows. Then it fetches the first definitions. Use Set up components to retry.',
    'Activity is now a readable feed: plain sentences, grouped by day, with filters and a search. Click an entry for the exact time, address and technical detail.',
    'Terminal and Remote screen open in their own browser tab.',
    'Each PC shows its maker and model (Dell, Lenovo, Raspberry Pi, Apple and so on) next to its picture.',
  ], fixed: [
    'Clicking inside a PC\'s side pane no longer reloads the page.',
  ] },
  { v: '1.0.0', date: '2026-11-25', title: 'Helm 1.0 (prerelease): one agent, three modules', new: [
    'Plans: every PC can run RMM, Antivirus, EDR, or any mix. The agent only connects the PC; you choose what it gets, and can change it any time under Plan & modules.',
    'Onboarding: a PC that connects waits for you to pick its plan, name, group and tags. Installers are made for one PC and stop working after 30 minutes or the first use.',
    'Antivirus: scans, threat history and an Antivirus page showing the engine version of every PC. Helm tells every PC to fetch fresh definitions at least every 24 hours and flags any that fall behind.',
    'EDR: process, network and start-up telemetry with flags for suspicious programs, and one-click network isolation that releases itself.',
    'PC details open in a side pane with a section menu instead of tabs across the top.',
    'Sign-in shows progress and a short welcome. Google sign-in has a guided setup that reads Google\'s downloaded client file.',
    'Profiles: full name, email and job title for every console user.'],
    better: ['The side menu follows your accent colour.', 'Adding a PC is now Download agent: pick Windows, Linux or macOS and the installer downloads at once. PCs join only by installing it.'],
    fixed: ['Linux and macOS PCs: the file browser now uses / paths and opens the root folder correctly.'] },
  { v: '0.15.0', title: 'Make the console yours', new: [
    'Settings, Appearance: choose light, dark or follow the system, pick an accent colour from six tested palettes, and switch between comfortable and compact density.',
    'Settings, Branding: your own name and logo on the sign-in page and at the top of the menu.'],
    better: ['The console starts after all its scripts have loaded, which avoids a rare blank first screen.'], fixed: [] },
  { v: '0.14.0', date: '2026-11-25', title: 'A new sign-in, a rebuilt PC list, branded installers', new: [
    'Sign in with Google from a clean, centred sign-in page.',
    'The PC list is rebuilt: rows or cards, live CPU and memory that move smoothly, filter chips, grouping and bulk actions.',
    'Each PC gets a picture of what it is: Raspberry Pi, laptop, desktop, server or virtual machine, detected by the agent.',
    'Installers can carry your logo and brand colour, with a live preview of the chat window on the PC, next to company name, support text, group, tags and naming pattern.',
    'This What\'s new page, and a short summary after each update.'],
    better: ['Smoother page changes across the console.'], fixed: [] },
  { v: '0.13.3', date: '2026-11-25', title: 'Home fix', new: [], better: [], fixed: ['Home no longer keeps loading when there are no chats yet.'] },
  { v: '0.13.2', date: '2026-11-25', title: 'Chat receipts', new: ['Your chat messages show "seen" once the person at the PC has opened them.'], better: ['The Windows tray tooltip shows how many messages are unread.'], fixed: [] },
  { v: '0.13.1', date: '2026-11-25', title: 'Native chat window', new: [
    'Windows: the chat with support is now a native window that flashes in the taskbar when you write.',
    'Linux and macOS: a desktop notification and a small chat window open in the signed-in user\'s session.',
    'The command helm-agent chat opens the chat by hand on any system.'], better: [], fixed: [] },
  { v: '0.13.0', title: 'Chat and a new console', new: [
    'Chat with the person at a PC, from an Inbox for every PC or from each PC\'s Chat tab. Messages are kept for 30 days.',
    'Telegram and e-mail alert when someone writes to you.'], better: [
    'The console was redesigned from scratch, with a phone layout and a bottom tab bar.',
    'Home now answers one question: what needs you right now.'], fixed: [] },
  { v: '0.12.0', title: 'E-mail alerts and file drop', new: [
    'E-mail (SMTP) alerts next to Telegram.',
    'A banner and an alert when a PC needs a restart.',
    'Drop a file onto the remote screen to send it to the PC.'], better: [], fixed: [] },
  { v: '0.11.0', title: 'Remote screen and per-system updates', new: [
    'Remote screen: smoother video with flow control and sharper PNG tiles.',
    'Updates and software now follow the PC\'s system: Windows Update and winget on Windows, the package manager on Linux, Homebrew on macOS.',
    'Linux and macOS vulnerability checks and patching.'], better: [
    'The tray menu no longer says "Open Helm portal".',
    'The console matches the sign-in look.'], fixed: ['Operating system names show correctly in the PC list.'] },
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
