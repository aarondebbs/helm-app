#!/usr/bin/env python3
"""Builds the Helm website (site/*.html) from the pieces below and from internal/server/web/changelog.js.
Run from the repository root:  python3 scripts/build-site.py"""
import html, json, os, re, subprocess

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SITE = os.path.join(ROOT, 'site')
BASE = 'https://aarondebbs.github.io/'
REL = 'https://github.com/aarondebbs/helm-app/releases/latest/download/'
REPO = 'https://github.com/aarondebbs/helm-app'
LOGO = '<svg viewBox="-35 -35 70 70" aria-hidden="true"><circle r="6.5" fill="currentColor"/><g transform="rotate(0)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(45)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(90)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(135)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(180)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(225)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="none" stroke="currentColor" stroke-width="1.8"/></g><g transform="rotate(270)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(315)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g></svg>'
NAV = [('features.html', 'Features'), ('download.html', 'Download'), ('docs.html', 'Docs'), ('whats-new.html', "What's new")]

def page(fname, title, desc, body, og='img/home.png', extra=''):
    nav = ''.join(f'<a href="{h}"' + (' aria-current="page"' if h == fname or (fname == 'archive.html' and h == 'whats-new.html') else '') + f'>{t}</a>' for h, t in NAV)
    url = BASE if fname == 'index.html' else BASE + fname
    return f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title>
<meta name="description" content="{html.escape(desc)}">
<meta name="theme-color" content="#0b1b2b">
<link rel="canonical" href="{url}">
<link rel="icon" href="icon-192.png">
<link rel="apple-touch-icon" href="apple-touch-icon.png">
<meta property="og:type" content="website">
<meta property="og:title" content="{html.escape(title)}">
<meta property="og:description" content="{html.escape(desc)}">
<meta property="og:image" content="{BASE}{og}">
<meta name="twitter:card" content="summary_large_image">
<link rel="preload" href="Inter.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="style.css">
</head>
<body>
<a class="skip" href="#main">Skip to content</a>
<header class="top">
  <div class="wrap bar">
    <a class="brand" href="index.html" aria-label="Helm Cloud home">{LOGO}<span>Helm</span></a>
    <nav aria-label="Main">{nav}<a href="{REPO}">GitHub</a></nav>
    <a class="btn small" href="download.html">Download</a>
  </div>
</header>
<main id="main">
{body}
</main>
<footer class="foot">
  <div class="wrap footbar">
    <span class="brand small">{LOGO}Helm Cloud</span>
    <span>Free software under the GNU GPL v3.</span>
    <span class="links"><a href="{REPO}">Source</a><a href="{REPO}/releases">Releases</a><a href="docs.html">Docs</a></span>
  </div>
</footer>
<script src="site.js"></script>
<script src="scroll.js" defer></script>{extra}
</body>
</html>
'''

def dshot(name, alt, cap, w=1280, h=800):
    return '<div class="docshot">' + shot('img/docs-' + name, alt, w, h) + '<p class="cap">' + html.escape(cap) + '</p></div>'

def shot(src, alt, w=1440, h=900, lazy=True):
    l = ' loading="lazy"' if lazy else ''
    return f'<figure class="shot"><div class="chrome" aria-hidden="true"><i></i><i></i><i></i></div><img{l} src="{src}" width="{w}" height="{h}" alt="{html.escape(alt)}"></figure>'

def feature(title, paras, aside, media, flip=False):
    ps = ''.join(f'<p>{p}</p>' for p in paras)
    a = f'<p class="aside">{aside}</p>' if aside else ''
    return f'''<section class="feature{' flip' if flip else ''}">
  <div class="wrap featgrid">
    <div class="feattext"><h2>{title}</h2>{ps}{a}</div>
    {media}
  </div>
</section>
'''

def pagehead(title, lead):
    return f'<section class="pagehead"><div class="wrap"><h1>{title}</h1><p class="lead">{lead}</p></div></section>\n'

# ---------------------------------------------------------------- home
cells = []
scores = [100,100,94,100,92,100,100,89,100,96,100,100,90,100,100,94,100,100,100,85,100,98,100,100,100,92,100,100,78,100,100,100]
for i, sc in enumerate(scores):
    if i in (11, 23): cells.append(f'<i class="cell off" style="--i:{i}" title="Offline"></i>')
    else:
        t = 'ok' if sc >= 90 else 'warn' if sc >= 80 else 'bad'
        cells.append(f'<i class="cell {t}" style="--i:{i}">{sc}</i>')
cells = '\n          '.join(cells)

home = f'''<section class="hero" id="top">
  <div class="wrap herocenter">
    <h1><span class="ln"><span>Every PC,</span></span> <span class="ln"><span>one calm screen.</span></span></h1>
    <p class="lead rise">Helm is a small agent and a web console you host yourself. See every Windows PC, Mac and Linux machine you look after, fix problems from a browser or your phone, and keep them patched and safe.</p>
    <div class="cta rise">
      <a class="btn primary big" href="download.html">Download Helm Cloud</a>
      <a class="btn big" href="features.html">See what it does</a>
    </div>
    <p class="fine rise">Free and open source under the GPL. Runs on a Raspberry Pi.</p>
  </div>
  <div class="wrap">
    <div class="fleet mini" role="img" aria-label="A map of 32 PCs, each shown as a square with its security score. Two are offline and hatched.">
      <div class="cells" aria-hidden="true">
          {cells}
      </div>
      <p class="fleetnote">Each square is one PC and its security score. Hatched means offline.</p>
    </div>
  </div>
  <div class="wrap">
    <figure class="shot hero-shot" data-scale>
      <div class="chrome" aria-hidden="true"><i></i><i></i><i></i></div>
      <img src="img/home.png" width="1440" height="900" alt="The Helm Cloud home screen: three things need attention, seven of eight PCs online, an average security score of 94, and a list of alerts.">
    </figure>
  </div>
</section>

<section class="three">
  <div class="wrap threegrid">
    <div><h2>Manage every machine</h2><p>Live CPU, memory and disk for each PC. Windows Update and winget, power actions, scripts, schedules and patch windows. Remote screen, terminal and files open right in your browser.</p></div>
    <div><h2>Keep protection running</h2><p>Helm drives the antivirus a PC already has: Microsoft Defender, ClamAV or XProtect. It installs one where it is missing and keeps definitions fresh. Helm Cloud ships no signature database of its own.</p></div>
    <div><h2>Contain a problem fast</h2><p>Process, network and start-up telemetry flags suspicious programs. Cut a PC off from the network in one click. The isolation lifts itself after the time you choose.</p></div>
  </div>
</section>

<section class="custom" id="custom">
  <div class="wrap">
    <h2>Make it yours</h2>
    <p class="sublead">The console follows your taste. Pick a look and an accent; the preview changes as you go.</p>
    <div class="customgrid">
      <div class="controls" role="group" aria-label="Customize the console">
        <div class="ctl"><span class="ctl-l">Look</span><div class="chips" data-ctl="look"></div></div>
        <div class="ctl"><span class="ctl-l">Accent</span><div class="swatches" data-ctl="accent"></div></div>
        <div class="ctl"><span class="ctl-l">Mode</span><div class="seg" data-ctl="mode"></div></div>
        <div class="ctl"><span class="ctl-l">Density</span><div class="seg" data-ctl="density"></div></div>
        <div class="ctl"><span class="ctl-l">Corners</span><div class="seg" data-ctl="shape"></div></div>
        <p class="codenote">The same choices live under Settings, Appearance.</p>
      </div>
      <div class="pv" id="pv" aria-label="Live preview of the customized console">
        <aside class="pv-side"><div class="pv-brand"><span class="pv-logo">H</span><b>Helm Cloud</b></div><span class="pv-nav on">Home</span><span class="pv-nav">PCs</span><span class="pv-nav">Security</span><span class="pv-nav">Software</span><span class="pv-nav">Settings</span></aside>
        <div class="pv-main">
          <h3>3 things need you.</h3>
          <div class="pv-cards"><div><b>7 of 8</b><small>PCs online</small></div><div><b>94</b><small>Security score</small></div><div><b>3</b><small>Open alerts</small></div></div>
          <div class="pv-list"><div><i class="bad"></i><span>Disk almost full</span><em>WAREHOUSE-PC</em></div><div><i class="warn"></i><span>Processor busy for 20 minutes</span><em>WAREHOUSE-PC</em></div><div><i></i><span>Offline for 5 hours</span><em>DANA-LAPTOP</em></div></div>
          <span class="pv-btn">Scan all PCs</span>
        </div>
      </div>
    </div>
  </div>
</section>

<section class="explore">
  <div class="wrap">
    <h2>Find your way around</h2>
    <div class="cards">
      <a class="card" href="features.html"><h3>Features</h3><p>Fleet view, fixes, security checks, the app store and the phone app, with screenshots.</p></a>
      <a class="card" href="download.html"><h3>Download</h3><p>The server installer for Windows or Linux, and how to add your first PC.</p></a>
      <a class="card" href="docs.html"><h3>Docs</h3><p>Install, update, sign-in and security notes, and what to know before you rely on it.</p></a>
      <a class="card" href="whats-new.html"><h3>What's new</h3><p>Every release and what changed in it, in plain words.</p></a>
    </div>
  </div>
</section>

<section class="hosting" id="hosting">
  <div class="wrap">
    <h2>Yours to run</h2>
    <p class="sublead">Helm is one small server that you own. Nothing about your fleet lives on someone else's cloud.</p>
    <dl>
      <div><dt>No open ports</dt><dd>Agents dial out to your server. There is nothing to open or forward on a client's network.</dd></div>
      <div><dt>Runs on small hardware</dt><dd>One Go program and a JSON state file. A Raspberry Pi is enough.</dd></div>
      <div><dt>Two-step sign-in</dt><dd>Password plus an authenticator code, or Google. Dangerous actions ask for a fresh code from the last 30 minutes.</dd></div>
      <div><dt>Signed updates</dt><dd>Every release is signed. The server and the agents check the signature before swapping themselves, and a backup is taken first.</dd></div>
      <div><dt>HTTPS without the chore</dt><dd>Publish the console over HTTPS with Tailscale Funnel, one command on the server.</dd></div>
      <div><dt>Roll back any time</dt><dd>Settings lists every release with its change log. Install a newer one or go back to an older one.</dd></div>
    </dl>
  </div>
</section>
'''

# ---------------------------------------------------------------- features
features = pagehead('What Helm Cloud does', 'Everything you need to look after other people\'s computers, from one screen you can open on any device.')
STORY = [
    ('Your whole fleet at a glance', 'Every machine with its live load, group, tags and a security score from 0 to 100. Search, filter by group or tag, and act on many PCs at once. Offline PCs are hatched, so a quiet fleet and a broken one never look the same.', 'img/pcs.png', 'The PCs list: each machine with live CPU and memory bars, its group and tags, and a security score.', 1440, 900),
    ('Open any PC and fix it', 'A side pane shows vitals, suggested fixes in plain words, and every tool: remote screen on Windows and Mac, a real terminal, files, processes, services, event logs and a two-way chat with the person at the PC.', 'img/pc-detail.png', 'One PC open in a side pane: processor, memory and drive meters, suggested fixes, and a menu of tools.', 1440, 900),
    ('See what is risky before it bites', 'Installed software is matched against known vulnerabilities, and the ones being actively exploited are flagged. Pending patches and settings such as the firewall, disk encryption and Remote Desktop are checked too, then scored. Matches are marked as potentially affected; Helm Cloud does not try to exploit anything to prove it.', 'img/security.png', 'The Security page listing findings across the fleet, worst first.', 1440, 900),
    ('Install apps on any PC, whenever', 'Pick from a catalogue of common apps, or search all of winget and Homebrew. Choose the PCs, install now or at a set time, and get a result for every machine. Windows installs run silently with winget. Macs use Homebrew.', 'img/app-store.gif', 'Searching the app store, selecting three apps, and scheduling their installation for a set time.', 900, 570),
]
steps = ''.join('<article class="step%s" data-step="%d"><h2>%s</h2><p>%s</p></article>' % (' on' if i == 0 else '', i, html.escape(t), html.escape(d)) for i, (t, d, *_r) in enumerate(STORY))
layers = ''.join('<img class="layer%s" data-step="%d" src="%s" width="%d" height="%d" alt="%s"%s>' % (' on' if i == 0 else '', i, src, w, hh, html.escape(alt), '' if i == 0 else ' loading="lazy"') for i, (t, d, src, alt, w, hh) in enumerate(STORY))
dots = ''.join('<i data-step="%d" class="%s"></i>' % (i, 'on' if i == 0 else '') for i in range(len(STORY)))
features += '''<section class="story" id="story">
  <div class="wrap storygrid">
    <div class="steps-col">''' + steps + '''</div>
    <div class="media-col"><figure class="shot stickyshot"><div class="chrome" aria-hidden="true"><i></i><i></i><i></i></div><div class="layers">''' + layers + '''</div></figure>
      <div class="dots" aria-hidden="true">''' + dots + '''</div></div>
  </div>
</section>
'''
features += f'''<section class="three more3">
  <div class="wrap threegrid">
    <div><h2>Plans</h2><p>Name a set of modules and settings once: update window, antivirus schedule, automatic fixes. Put PCs on it, change it later and they all follow. Override a single PC when it needs to be different.</p></div>
    <div><h2>Self management</h2><p>A built-in plan where the agent looks after the PC on its own: it installs updates and restarts, applies safe fixes, removes threats and keeps apps and services healthy, even when the server is out of reach if you allow it.</p></div>
    <div><h2>Antivirus that is already there</h2><p>Helm drives Microsoft Defender, ClamAV or XProtect, installs one where it is missing, refreshes definitions at least every 24 hours and shows the version on every PC.</p></div>
    <div><h2>Isolate a PC</h2><p>Process, network and start-up telemetry flags suspicious programs. One click cuts a PC off from the network, and the isolation releases itself after the time you choose.</p></div>
    <div><h2>Automation</h2><p>A script library, schedules (interval, daily or weekly) for all PCs, a group, a tag or chosen PCs, patch windows, and run history with a result per PC.</p></div>
    <div><h2>Alerts where you are</h2><p>Offline PCs, low disk and new critical findings reach you as phone notifications, by e-mail or by Telegram. Quiet hours hold back what can wait, and PCs that drop together arrive as one message.</p></div>
    <div><h2>Reports and activity</h2><p>A readable activity feed grouped by day, CSV exports and a printable summary. Sessions are logged as metadata only, never as video.</p></div>
    <div><h2>People and roles</h2><p>Give each person their own sign-in with a role. Sign in with a password and code, or with a passkey: a fingerprint, a face or a device PIN.</p></div>
    <div><h2>Backups you can count on</h2><p>A backup every day, and an encrypted copy on another PC, in a synced folder or on a shared drive. Only your passphrase opens it.</p></div>
    <div><h2>Repairs on an alert</h2><p>Let a rule of your own run a script when it raises an alert. The alert tells you whether it helped and closes when the problem is gone.</p></div>
    <div><h2>Routers and printers too</h2><p>One of your PCs checks the devices around it that cannot run an agent, and you hear about it when one stops answering.</p></div>
    <div><h2>An alarm from outside</h2><p>A monitoring service of your choice tells you when the Helm server itself has no power or no internet.</p></div>
  </div>
</section>
'''
features += feature('In your pocket too',
    ['Install the console from your phone\'s browser and it behaves like an app. Alerts arrive as push notifications, and every screen is laid out for a small display.'],
    'On an iPhone, add it to the Home Screen first. Notifications only work from there.',
    '<div class="phones"><img loading="lazy" src="img/phone-home.png" width="786" height="1704" alt="Helm Cloud on a phone: the home screen."><img loading="lazy" src="img/phone-pc.png" width="786" height="1704" alt="Helm Cloud on a phone: one PC with its vitals and suggested fixes."></div>')
features += '<section class="endcta"><div class="wrap"><h2>Ready to try it?</h2><p>Install the server on a spare PC or a Raspberry Pi and add your first machine in a few minutes.</p><a class="btn primary" href="download.html">Download Helm Cloud</a></div></section>\n'

# ---------------------------------------------------------------- download
def dl(name, label, note):
    return f'<li><a href="{REL}{name}"><span>{label}</span><small>{note}</small></a></li>'
download = pagehead('Download Helm Cloud', 'Download the server and install it once. The PC agents come from your own server, so there is nothing else to download.')
download += f'''<section class="download">
  <div class="wrap">
    <div class="dlgrid">
      <div class="dlcard" data-os="server">
        <h2>The server</h2>
        <p>Runs the console. Put it on a PC or server that stays on, or on a Raspberry Pi.</p>
        <ul>
          {dl('Helm-Server.msi','Windows 10, 11 and Windows Server','Installer (.msi), double-click to run')}
          {dl('helm-server-linux-arm64','Raspberry Pi and Linux ARM','64-bit program, steps below')}
          {dl('helm-server-linux-amd64','Linux on Intel or AMD','64-bit program, steps below')}
        </ul>
      </div>
    </div>
    <p class="more">Also: <a href="{REL}Helm-Viewer-Setup.msi">Helm Viewer for Windows</a> (open remote screens in a desktop window). Every file, with checksums, is on the <a href="{REPO}/releases/latest">latest release page</a>.</p>
  </div>
</section>

<section class="install" id="install">
  <div class="wrap">
    <h2>Set it up</h2>
    <ol class="steps">
      <li>
        <h3>Install the server</h3>
        <div class="tabs" role="tablist" aria-label="Server install">
          <button role="tab" aria-selected="true" aria-controls="p-win" id="t-win">Windows</button>
          <button role="tab" aria-selected="false" aria-controls="p-linux" id="t-linux" tabindex="-1">Raspberry Pi or Linux</button>
        </div>
        <div class="panelplain" role="tabpanel" id="p-win" aria-labelledby="t-win">
          <ol>
            <li>Run <b>Helm-Server.msi</b> as an administrator. It installs the program and a Windows service called HelmServer that starts at boot.</li>
            <li>Open <b>Start menu &gt; Helm &gt; Helm server setup</b>. Choose an administrator password and add the authenticator key it shows to your phone.</li>
            <li>Open <b>http://127.0.0.1:8787</b> on that PC and sign in.</li>
          </ol>
          <p class="codenote">For a silent install use <code>msiexec /i Helm-Server.msi /qn</code> in an administrator prompt. Your data is kept in C:\\ProgramData\\Helm, also when you uninstall.</p>
        </div>
        <div class="panelcode" role="tabpanel" id="p-linux" aria-labelledby="t-linux" hidden>
          <button class="copy" type="button" data-copy="p-linux">Copy</button>
<pre><code>sudo mkdir -p /opt/helm /var/lib/helm
sudo curl -fL -o /opt/helm/helm-server {REL}helm-server-linux-arm64
sudo chmod 0755 /opt/helm/helm-server &amp;&amp; sudo ln -sf /opt/helm/helm-server /usr/local/bin/helm-server
sudo curl -fL -o /etc/systemd/system/helm-server.service https://raw.githubusercontent.com/aarondebbs/helm-app/main/deploy/helm-server.service
sudo useradd --system --home /var/lib/helm --shell /usr/sbin/nologin helm
sudo chown -R helm:helm /opt/helm /var/lib/helm
sudo -u helm helm-server init-admin -data /var/lib/helm
sudo systemctl daemon-reload &amp;&amp; sudo systemctl enable --now helm-server
sudo tailscale funnel --bg 8787</code></pre>
          <p class="codenote">On a regular PC or server, use <code>helm-server-linux-amd64</code> instead of <code>arm64</code>. The last line publishes the console over HTTPS with Tailscale.</p>
        </div>
      </li>
      <li>
        <h3>Publish it over HTTPS (optional)</h3>
        <p>Install Tailscale on the server and run <code>tailscale funnel --bg 8787</code>. You get an address like https://your-server.your-tailnet.ts.net that works from anywhere, including your phone.</p>
      </li>
      <li>
        <h3>Add a PC</h3>
        <p>In the console choose <b>Download agent</b>, pick Windows, Mac or Linux, and run the one-PC installer it makes. Each installer works once and expires after 30 minutes.</p>
      </li>
      <li>
        <h3>Choose what it gets</h3>
        <p>When the PC connects, pick its plan. Helm Cloud sets up the rest by itself.</p>
      </li>
    </ol>
    <p class="more">Details, updates and troubleshooting are in the <a href="docs.html">docs</a>.</p>
  </div>
</section>
'''

# ---------------------------------------------------------------- docs
def sec(i, t, body): return f'<section id="{i}"><h2>{t}</h2>{body}</section>\n'
toc = [('overview','How it fits together'),('windows','Install the server on Windows'),('linux','Install the server on Linux or a Pi'),('signin','Signing in'),('addpc','Add a PC'),('plans','Plans and onboarding'),('updates','Updates and rolling back'),('backups','Backups'),('security','Security')]
docs = pagehead('Documentation', 'The essentials for installing, running and updating Helm Cloud. The full text is in the <a href="' + REPO + '#readme">README</a>.')
docs += '<div class="wrap docgrid"><nav class="toc" aria-label="On this page"><ul>' + ''.join(f'<li><a href="#{i}">{t}</a></li>' for i, t in toc) + '</ul></nav><div class="prose">\n'
docs += sec('overview', 'How it fits together', '''<p>Helm has three parts. The <b>agent</b> is a small service on each PC that dials out to your server, so no ports need opening on the PC's network. The <b>server</b> is one program and a JSON state file; it serves the console and relays screen, terminal and file traffic between your browser and the PCs. The <b>console</b> is the web page you sign in to.</p>
<p>The agent only connects the PC. The console decides what each PC gets: management (RMM), antivirus, EDR, or any mix.</p>''')
docs += sec('windows', 'Install the server on Windows', f'''<p>Works on Windows 10, 11 and Windows Server 2012 R2 or newer. Download <a href="{REL}Helm-Server.msi">Helm-Server.msi</a> and run it as an administrator.</p>
<ol><li>The installer puts the program in <code>C:\\Program Files\\Helm Server</code> and creates the <b>HelmServer</b> service. It starts at boot, restarts itself if it stops and listens on <code>127.0.0.1:8787</code> only.</li>
<li>Data goes in <code>C:\\ProgramData\\Helm</code>, readable only by Administrators and the service. Uninstalling keeps it.</li>
<li>Open <b>Start menu &gt; Helm &gt; Helm server setup</b> once. It asks for the administrator password (at least 12 characters, hidden while you type), prints the authenticator key and restarts the service.</li></ol>
<p>A silent install is <code>msiexec /i Helm-Server.msi /qn</code>. If you prefer a script, <code>Install-HelmServer.ps1</code> in the same release does the same and lets you pick a version. Do not use both on one PC.</p>''')
docs += sec('linux', 'Install the server on Linux or a Raspberry Pi', f'''<p>Use a 64-bit OS. The commands are on the <a href="download.html#install">download page</a>. They install the program to <code>/opt/helm</code>, keep data in <code>/var/lib/helm</code> and run it as a systemd service under its own user.</p>
<p>The server listens on <code>127.0.0.1:8787</code>. To reach it from anywhere over HTTPS, install Tailscale and run <code>tailscale funnel --bg 8787</code>.</p>''')
docs += sec('signin', 'Signing in', '''<p>You sign in with a password and an authenticator code (or Google, if you set it up). Dangerous actions, such as running a script on many PCs, ask for a fresh code from the last 30 minutes.</p>
<p>If you forget the password or lose the authenticator, run <code>helm-server reset-password</code> or <code>helm-server reset-2fa</code> on the server. This needs access to the machine itself.</p>
<p><b>Passkeys.</b> Under <b>My account</b> you can add a passkey and sign in with a fingerprint, a face or the PIN of your device. It also confirms sensitive actions. The password and authenticator keep working. Add the passkey at the <code>https</code> address you normally use, because it belongs to that address.</p>
''' + dshot('signin.png', 'The Helm Cloud sign-in page: a headline on the left and the sign-in form on the right.', 'The sign-in page. Your PCs connect to this server only.') + '''''')
docs += sec('addpc', 'Add a PC', '''<p>In the console open <b>Download agent</b>, pick Windows, Mac or Linux and create the installer. It is made for one PC, works once and expires after 30 minutes. The page shows the exact command for each system and waits for the PC to appear.</p>
<p>On Windows the command looks like <code>msiexec /i https://your-server/dl/Helm-Agent.msi /qn SERVER=https://your-server TOKEN=hlm_...</code>, run in an elevated prompt. The token is deleted from the PC after use.</p>
<p>For remote screen the person at the PC gets an Allow or Deny prompt and a banner while you are connected. At the sign-in screen, or when nobody is signed in, it connects directly. Terminal and file access do not prompt, because they are administrator tools that run as SYSTEM.</p>
<p>When your computer and the PC can reach each other, for example in the same office, the remote screen connects them directly and the status line shows <i>direct</i>. Your browser may ask for access to your local network first. Otherwise the picture goes through your server.</p>
''' + dshot('addpc.png', 'The Download agent page with a choice of Windows, Linux and macOS.', 'Download agent: pick the system and run the one-PC installer.') + '''''')
docs += sec('plans', 'Plans and onboarding', '''<p>When a new PC connects, the console opens its onboarding: choose a plan, a name, a group and tags. Once a plan is saved, Helm Cloud sets the PC up by itself: it installs the antivirus engine where needed, makes sure the firewall tool for isolation is there, turns on Wake-on-LAN and fetches the first definitions.</p>
<p>The server enforces the plan. A PC with only Antivirus cannot be sent an RMM command.</p>
<p>Plans live under Fleet, Plans. They are named and reusable: change one and every PC on it follows. A plan sets the modules, the update window, the antivirus schedule, automatic fixes and PC options, and a PC can override any section for itself.</p>
<p>Five default plans are built in and never change. <b>Customise</b> makes a copy you can edit, with a tab for General, Remote management, Antivirus, EDR and Self management. A tab is greyed out until its module is ticked.</p>
<p><b>Self management</b> is a built-in plan. The agent installs updates in the window and restarts, applies safe one-click fixes, removes active malware, cuts a PC off the network on a strong EDR signal, and keeps apps and services healthy overnight. You choose whether it keeps working when the server cannot be reached.</p>
''' + dshot('onboarding.png', 'A new PC has connected: choose a plan, then name it.', 'A new PC asks for a plan before it can be managed.') + dshot('plans.png', 'The Plans page with five built-in plans, including Self management.', 'Plans are reusable. Change one and every PC on it follows.') + '<div class="docshot">' + shot('img/docs-new-plan.gif', 'Creating a plan: name it, pick the modules, then scroll through its settings.', 900, 573) + '<p class="cap">Making a plan of your own.</p></div>' + dshot('plan-edit.png', 'The plan editor showing the Self management settings.', 'Self management: what the agent does on its own, and what it does when the server cannot be reached.') + dshot('pc-plan.png', 'One PC on the Self management plan, with a switch to override a section for this PC only.', 'On a PC, any section can be overridden for that PC alone.') + '''''')
docs += sec('updates', 'Updates and rolling back', '''<p>Open <b>Settings &gt; Updates</b>. It shows the version you run, checks for a new one every hour and lists every release with its change log. Each has <b>Install</b> (newer) or <b>Roll back to this</b> (older).</p>
<p>A backup is taken first, the file is checked against the release signature, and the server restarts by itself. PCs reconnect within seconds. <b>Update PCs now</b> rolls the new agent out, and each PC verifies the signature before swapping.</p>
<p>Rolling back is safe for the program, but an older version may not understand data a newer one saved. If something looks wrong, restore the automatic backup under Settings.</p>
''' + dshot('updates.png', 'Settings, Updates: the running version, PCs on the latest agent and automatic update options.', 'Settings, Updates.') + '''''')
docs += sec('backups', 'Backups', '''<p>The server makes a backup every day and keeps them for 14 days. You can create, download and restore backups under <b>Settings &gt; Backups and health</b>. A restore asks for a fresh authenticator code. For uptime monitoring, <code>/healthz</code> answers without signing in and returns 503 when the data folder cannot be written.</p>
<p><b>Backup copies</b> on the same page store every daily backup a second time, encrypted with your passphrase: on up to three of your PCs, in a folder that OneDrive, Google Drive or Dropbox keeps in sync, or on a shared drive (NAS). Write the passphrase down away from the server, because nobody can recover it. To restore on a new server, choose <b>Upload a backup</b>, pick the <code>.helmbackup</code> file and type the passphrase.</p>
<p><b>Outside alarm</b> uses a check-in link from a monitoring service such as healthchecks.io. When your server stops checking in, that service messages you.</p>
''' + dshot('backups.png', 'Settings, Backups and health: back up now, upload a backup and the list of restore points.', 'Settings, Backups and health.') + '''''')
docs += sec('alerts', 'Alerts', '''<p>Alerts arrive as phone notifications, by e-mail or by Telegram. Choose the rules, the limits and your <b>quiet hours</b> under <b>Settings &gt; Alerts</b>. During quiet hours only critical alerts are sent, and the rest arrive in one message afterwards. The <b>Maintenance</b> button on a PC pauses its alerts while you work on it.</p>
<p>On the <b>Alerts</b> page you can add rules of your own, and let a rule run a script from your library when it raises an alert. A script runs at most three times a day for the same PC and rule.</p>
<p><b>Watched devices</b>, on the same page, are routers, printers, cameras and NAS boxes that one of your PCs checks: whether it answers, whether a port is open or whether a web page loads. Choose a PC that is always on.</p>
<p>The page of an offline PC says what is known about the reason, and the PC adds what went wrong when it is back.</p>''')
docs += sec('security', 'Security', '''<ul><li>Only you use the website. PCs authenticate with a per-device secret that the server stores hashed.</li>
<li>Passwords are at least 12 characters. Sign-in uses an authenticator code with replay protection, lockouts, and sessions that end after 30 minutes idle or 12 hours.</li>
<li>Everything an agent reports is treated as untrusted text by the console.</li>
<li>Tailscale Funnel makes the sign-in page reachable from the whole internet, so use a long password and keep your authenticator safe.</li>
<li>Releases are signed. The server and agents refuse an update whose signature does not match.</li></ul>
''' + dshot('security.png', 'The Security page: findings across the fleet with severity and one-click fixes.', 'Security findings across the fleet, worst first.') + '''''')
docs += '</div></div>\n'

# ---------------------------------------------------------------- what's new
js = open(os.path.join(ROOT, 'internal/server/web/changelog.js'), encoding='utf-8').read().split('\nconst seenKey')[0]
node = "const vm=require('vm');const c={};vm.runInNewContext(process.argv[1]+'\\nthis.C=CHANGELOG;',c);console.log(JSON.stringify(c.C))"
entries = json.loads(subprocess.check_output(['node', '-e', node, js]))
def lst(label, items):
    if not items: return ''
    return f'<h4>{label}</h4><ul>' + ''.join(f'<li>{html.escape(x)}</li>' for x in items) + '</ul>'
def months(d):
    y, m, dd = d.split('-'); n = ['January','February','March','April','May','June','July','August','September','October','November','December'][int(m)-1]
    return f'{int(dd)} {n} {y}'
parts = []
for i, e in enumerate(entries):
    body = lst('New', e.get('new')) + lst('Improved', e.get('improved') or e.get('better')) + lst('Fixed', e.get('fixed'))
    head = f'<h2><span class="ver">{html.escape(e["v"])}</span> {html.escape(e["title"])}</h2><p class="reldate">{months(e["date"])}</p>' if e.get('date') else f'<h2><span class="ver">{html.escape(e["v"])}</span> {html.escape(e["title"])}</h2>'
    parts.append(f'<article class="release" id="v{e["v"]}">{head}{body}</article>')
def release(e, cls=''):
    body = lst('New', e.get('new')) + lst('Improved', e.get('improved') or e.get('better')) + lst('Fixed', e.get('fixed'))
    d = f'<p class="reldate">{months(e["date"])}</p>' if e.get('date') else ''
    return f'<article class="release{cls}" id="v{e["v"]}"><h2><span class="ver">{html.escape(e["v"])}</span> {html.escape(e["title"])}</h2>{d}{body}</article>'
new = pagehead("What's new", f'The latest release is {html.escape(entries[0]["v"])}. Each one is also on <a href="{REPO}/releases">GitHub</a>.')
new += '<div class="wrap releases">' + release(entries[0], ' latest') + f'<p class="olderlink">Looking for an earlier version? <a href="archive.html">Browse the archive of all {len(entries)} releases</a>.</p></div>\n'
side = ''.join(f'<li><a href="#v{html.escape(e["v"])}"><b>{html.escape(e["v"])}</b><span>{html.escape(e["title"])}</span></a></li>' for e in entries)
archive = '<div class="wrap archhead"><h1>Archive</h1><p>Every Helm Cloud release. Pick a version to read what changed in it.</p></div>'
archive += f'<div class="wrap docgrid archive"><nav class="toc vers" aria-label="Versions"><ul>{side}</ul></nav><div class="archmain">' + ''.join(release(e) for e in entries) + '</div></div>\n'

out = {
 'index.html': ('Helm Cloud: manage every PC from one calm screen', 'Helm Cloud is a small agent and a web console you host yourself. Manage Windows PCs, Macs and Linux machines, keep them patched and safe, from a browser or your phone. Free and open source.', home),
 'features.html': ('Features: Helm Cloud', 'Fleet view, one-click fixes, vulnerability checks, an app store, antivirus control and a phone app. See what Helm Cloud does.', features),
 'download.html': ('Download: Helm Cloud', 'Download the Helm server for Windows, Raspberry Pi or Linux and add your first PC.', download),
 'docs.html': ('Docs: Helm Cloud', 'Install, sign in, add PCs, update and secure Helm Cloud. The essentials in one page.', docs),
 'whats-new.html': ("What's new: Helm Cloud", 'The latest Helm Cloud release and what changed in it.', new),
 'archive.html': ('Archive: Helm Cloud', 'Every Helm Cloud release and what changed in it, one version at a time.', archive),
}
for f, (t, d, b) in out.items():
    open(os.path.join(SITE, f), 'w', encoding='utf-8').write(page(f, t, d, b, extra='<script src="custom.js" defer></script>' if f == 'index.html' else '<script src="archive.js" defer></script>' if f == 'archive.html' else ''))
print('wrote', ', '.join(out), '-', len(entries), 'releases')
