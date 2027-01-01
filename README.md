<p align="center"><img src="docs/img/logo.png" width="88" alt="Helm Cloud logo"></p>

# Helm Cloud

[![release](https://github.com/aarondebbs/helm-app/actions/workflows/release.yml/badge.svg)](https://github.com/aarondebbs/helm-app/actions/workflows/release.yml)

Manage PCs from anywhere, on a cloud you own. One small background agent (Windows, Mac, Linux) plus a web console you host yourself on a
Raspberry Pi or any server and publish with Tailscale Funnel. Website: <https://aarondebbs.github.io> ([watch the film](https://aarondebbs.github.io/#film))

* **Agent:** a service that dials *out* to your server, so no inbound ports or firewall changes on the PCs. It only connects the PC;
  the console decides what the PC gets: **remote management** (RMM), **antivirus**, **threat detection** (EDR), or any mix.
* **Server:** one Go program and a JSON state file. It serves the console and relays screen, terminal, file and RDP traffic.
* **Console:** sign in with a password **and** an authenticator code, a passkey, or Google. Dangerous actions ask for a fresh code.

## Screenshots

<p align="center"><img src="docs/img/home.webp" alt="Home: what needs you, key numbers and the fleet at a glance" width="900"></p>

<table>
  <tr>
    <td width="50%"><img src="docs/img/pcs.webp" alt="PCs: every machine with live CPU and memory, group, tags and security score"><br><sub><b>PCs.</b> Live CPU and memory, groups, tags and a security score for every machine.</sub></td>
    <td width="50%"><img src="docs/img/pc-detail.webp" alt="One PC: vitals meters, suggested fixes and the grouped menu"><br><sub><b>One PC.</b> Vitals, suggested fixes in plain words, and every tool in a side pane.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/img/security.webp" alt="Security: findings and scores across the fleet"><br><sub><b>Security.</b> Findings across the fleet, worst first, with one-click fixes.</sub></td>
    <td width="50%"><img src="docs/img/app-store.png" alt="App store: a catalogue of apps to install on selected PCs"><br><sub><b>App store.</b> Pick apps, pick PCs, install now or at a set time.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/img/plans.webp" alt="Plans: named sets of modules and settings, including Self management"><br><sub><b>Plans.</b> Reusable settings for groups of PCs, including a Self management plan.</sub></td>
    <td width="50%"><img src="docs/img/login.webp" alt="The sign-in page"><br><sub><b>Sign-in.</b> A short loading screen, then the console.</sub></td>
  </tr>
</table>

<p align="center"><img src="docs/img/app-store.gif" alt="Searching the app store, selecting three apps and scheduling their installation" width="760"><br><sub>Choose apps, choose PCs, install now or schedule it. Windows installs with winget, Macs with Homebrew.</sub></p>

<p align="center">
  <img src="docs/img/phone-home.webp" alt="The console installed on a phone: Home" width="240">&nbsp;&nbsp;&nbsp;
  <img src="docs/img/phone-pc.webp" alt="The console installed on a phone: one PC" width="240"><br>
  <sub>The console is a phone app too: install it from the browser and get alerts as push notifications.</sub>
</p>

> The screenshots show a made-up demo fleet. App logos in the App store are fetched live from the web, so a copy of the
> console without internet access shows lettered tiles instead.

## What you can do

* **Remote management (RMM):** live CPU, memory and disk, inventory (with one-click program removal), Windows Update and winget, power actions, a real terminal on Windows, Mac and Linux, files, processes,
  services, event logs, the app in use on a PC, chat with the person at the PC in its own window (end-to-end encrypted, with pictures and files), remote screen in Helm Viewer or the browser (Windows and Mac, with a direct route when both computers can reach each other, and a shorter one over a single UDP port of your server when they cannot; it reconnects by itself after a break, and Helm Viewer updates itself), RDP tunnel,
  Wake-on-LAN, scripts, schedules and patch windows, an app store (install or remove common apps now or on a schedule),
  network scan and remote install.
* **Plans:** five default plans plus your own, each with settings per module (remote management, antivirus, threat detection, self management) and
  per-PC overrides. **Self management** lets the agent update, fix, remove threats and keep the PC healthy on its own.
* **Antivirus:** Helm Cloud drives the engine the OS already has (Microsoft Defender, ClamAV, XProtect), installs it where it is
  missing and keeps definitions fresh. It ships no signature database of its own.
* **Threat detection (EDR):** process, network and start-up telemetry with flags for suspicious programs, and network isolation that
  releases itself after a time you choose.
* **Disk encryption:** turns on BitLocker and FileVault per PC or per plan, stores the recovery keys encrypted on your server,
  and shows one after a fresh code or passkey when someone is locked out.
* **Hardware health:** warns when a disk shows signs of failure or a laptop battery is worn, on Windows, Mac and Linux.
* **USB and program control:** blocks USB drives or makes them read only, and closes programs you name, per plan or PC. Approve
  a single drive, or unlock a PC for 1 or 24 hours.
* **Safe updates:** a new agent goes to your test PC first and to the others when you release it. A PC or server on which a
  new version does not work goes back to the one before by itself.
* **Console:** vulnerability scanner with CVE matching that also applies the recommended fixes and checks the result, alerts by push, e-mail and Telegram, reports,
  quiet hours, repair scripts that run on an alert, watched routers and printers, sign-in with a passkey, users with roles,
  daily backups with an encrypted copy elsewhere, an outside alarm, a brand colour, installable on a phone.

## Install

**Windows 10/11 or Windows Server:** run [`Helm-Server.msi`](https://github.com/aarondebbs/helm-app/releases/latest/download/Helm-Server.msi)
as an administrator, then open **Start menu > Helm > Helm server setup** once to choose the administrator password.
The console is then at `http://127.0.0.1:8787`.

**Raspberry Pi or Linux:**

```bash
sudo mkdir -p /opt/helm /var/lib/helm
sudo curl -fL -o /opt/helm/helm-server https://github.com/aarondebbs/helm-app/releases/latest/download/helm-server-linux-arm64   # amd64 on Intel/AMD
sudo chmod 0755 /opt/helm/helm-server && sudo ln -sf /opt/helm/helm-server /usr/local/bin/helm-server
sudo curl -fL -o /etc/systemd/system/helm-server.service https://raw.githubusercontent.com/aarondebbs/helm-app/main/deploy/helm-server.service
sudo useradd --system --home /var/lib/helm --shell /usr/sbin/nologin helm; sudo chown -R helm:helm /opt/helm /var/lib/helm
sudo -u helm helm-server init-admin -data /var/lib/helm      # creates the admin and shows the authenticator key
sudo systemctl daemon-reload && sudo systemctl enable --now helm-server
sudo tailscale funnel --bg 8787                                # optional: https://<pi>.<tailnet>.ts.net
```

The server listens on `127.0.0.1:8787` only; Funnel provides HTTPS. **Add a PC:** in the console choose **Download agent**
and pick the system. Windows gets a double-click setup file (`.msi`), Mac a package (`.pkg`) or a script, Linux a script you
run with `sudo`. Each is made for one PC, works once and expires after 30 minutes; a reusable installer is there for rollouts.
Details, versions, rolling back and building from source: [docs/INSTALL.md](docs/INSTALL.md).

## Documentation

* [docs/INSTALL.md](docs/INSTALL.md): installing, adding PCs (Windows, Mac, Linux), updating, publishing your own releases, building.
* [docs/GUIDE.md](docs/GUIDE.md): how each feature works, sign-in and security.
* [docs/MACOS.md](docs/MACOS.md), [docs/ANTIVIRUS.md](docs/ANTIVIRUS.md), [docs/WINDOWS-TEST-CHECKLIST.md](docs/WINDOWS-TEST-CHECKLIST.md).
* Every release and what changed: the console's **What's new**, <https://aarondebbs.github.io/whats-new.html> (latest) with the [archive](https://aarondebbs.github.io/archive.html) of every version, and [GitHub Releases](https://github.com/aarondebbs/helm-app/releases).

Keep the release signing key (`keys/release.key`) private and backed up: it is the only thing that can publish updates.
Licensed under the GNU GPL v3.
