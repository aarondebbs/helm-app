#!/usr/bin/env python3
"""Builds the Helm website (site/*.html) from the pieces below and from internal/server/web/changelog.js.
Run from the repository root:  python3 scripts/build-site.py"""
import hashlib, html, json, os, re, subprocess

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SITE = os.path.join(ROOT, 'site')
BASE = 'https://aarondebbs.github.io/'
REL = 'https://github.com/aarondebbs/helm-app/releases/latest/download/'
REPO = 'https://github.com/aarondebbs/helm-app'
LOGO = '<svg viewBox="-35 -35 70 70" aria-hidden="true"><circle r="6.5" fill="currentColor"/><g transform="rotate(0)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(45)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(90)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(135)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(180)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(225)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="none" stroke="currentColor" stroke-width="1.8"/></g><g transform="rotate(270)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g><g transform="rotate(315)"><line x1="10" y1="0" x2="22" y2="0" stroke="currentColor" stroke-width="2" stroke-linecap="round" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="currentColor"/></g></svg>'
NAV = [('features.html', 'Features'), ('download.html', 'Download'), ('docs.html', 'Docs'), ('whats-new.html', "What's new")]

# A fingerprint of the style and scripts in their address makes a browser fetch them together with the new pages.
V = '?v=' + hashlib.sha256(b''.join(open(os.path.join(SITE, f), 'rb').read() for f in sorted(os.listdir(SITE)) if f.endswith(('.css', '.js')))).hexdigest()[:10]

# The welcome on the home page (site/welcome.js). It plays once for each session and only where motion is welcome.
MOTION_IF = ';if("IntersectionObserver" in window&&!matchMedia("(prefers-reduced-motion: reduce)").matches)document.documentElement.classList.add("motion")'
WELCOME_IF = ';try{if(!sessionStorage.getItem("helm-welcome")&&!location.hash&&!matchMedia("(prefers-reduced-motion: reduce)").matches)document.documentElement.classList.add("welcome")}catch(e){}'
def wsay(text): return '<p class="wsay">' + ' '.join(f'<span><i>{w}</i></span>' for w in text.split()) + '</p>'
WELCOME = f'''
<div id="welcome"><div class="wveil"></div><div aria-hidden="true"><svg></svg>{wsay('One PC is easy.')}{wsay('Eight are not.')}</div><button type="button">Skip</button></div>
<script src="welcome.js{V}" onerror="document.documentElement.classList.remove('welcome')"></script>'''

def page(fname, title, desc, body, og='img/og.png', extra=''):
    nav = ''.join(f'<a href="{h}"' + (' aria-current="page"' if h == fname or (fname == 'archive.html' and h == 'whats-new.html') else '') + f'>{t}</a>' for h, t in NAV)
    url = BASE if fname == 'index.html' else BASE + fname
    return f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title>
<meta name="description" content="{html.escape(desc)}">
<meta name="theme-color" content="#07121e">
<link rel="canonical" href="{url}">
<link rel="icon" href="icon-192.png">
<link rel="apple-touch-icon" href="apple-touch-icon.png">
<meta property="og:type" content="website">
<meta property="og:title" content="{html.escape(title)}">
<meta property="og:description" content="{html.escape(desc)}">
<meta property="og:image" content="{BASE}{og}">
<meta name="twitter:card" content="summary_large_image">
<link rel="preload" href="Inter.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="style.css{V}">
<script>document.documentElement.classList.add("js"){MOTION_IF + WELCOME_IF if fname == 'index.html' else ''}</script>
<script src="festive.js{V}"></script>
</head>
<body class="p-{fname[:-5]}">{WELCOME if fname == 'index.html' else ''}
<a class="skip" href="#main">Skip to content</a>
<header class="top">
  <div class="wrap bar">
    <a class="brand" href="index.html" aria-label="Helm Cloud home">{LOGO}<span>Helm Cloud</span></a>
    <nav id="nav" aria-label="Main">{nav}<a href="{REPO}">GitHub</a></nav>
    <a class="btn primary small" href="download.html">Download</a>
    <button class="burger" type="button" aria-label="Menu" aria-expanded="false" aria-controls="nav"><i></i><i></i></button>
  </div>
</header>
<main id="main">
{body}
</main>
<footer class="foot">
  <div class="wrap">
    <p>The screens on this site show an invented example fleet. Mac and macOS are trademarks of Apple Inc. Windows is a trademark of the Microsoft group of companies. Helm Cloud is an independent project and is not connected with either.</p>
    <div class="footbar"><span class="brand small">{LOGO}Helm Cloud</span><span>Free software under the GNU GPL v3.</span>
    <span class="links"><a href="{REPO}">Source</a><a href="{REPO}/releases">Releases</a><a href="docs.html">Docs</a><a href="whats-new.html">What's new</a></span></div>
  </div>
</footer>
<script src="site.js{V}"></script>
<script src="scroll.js{V}" defer></script>{extra}
</body>
</html>
'''

def dshot(name, alt, cap, w=1280, h=800):
    return f'<div class="docshot{" narrow" if w < 600 else ""}">' + shot('img/docs-' + name.replace('.png', '.webp'), alt, w, h) + '<p class="cap">' + html.escape(cap) + '</p></div>'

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
    return f'<section class="pagehead"><div class="wrap"><h1><span class="ln"><span>{title}</span></span></h1><p class="lead">{lead}</p></div></section>\n'

# ---------------------------------------------------------------- home
def pic(name, alt, w=2880, h=1800, lazy=True, cls=''):
    l = ' loading="lazy" decoding="async"' if lazy else ' fetchpriority="high"'
    return f'<img{l}{f" class={chr(34)}{cls}{chr(34)}" if cls else ""} src="img/{name}.webp" width="{w}" height="{h}" alt="{html.escape(alt)}">'

PHONES = [('phone-pcs', 'Helm Cloud on a phone: the list of PCs with their load and security score.'), ('phone-home', 'Helm Cloud on a phone: one thing needs you, seven of eight PCs online.'), ('phone-pc', 'Helm Cloud on a phone: one PC with its processor, memory and drive.')]
def phones(): return '<div class="phones">' + ''.join(f'<div class="phone rv">{pic(n, a, 1170, 2532)}</div>' for n, a in PHONES) + '</div>'

# The scenes of the home page: the film, told by scrolling (site/scenes.js explains data-scene, data-on and data-off).
def rise(text):
    """Words that rise from behind an edge, one after the other. *word is in brass, | starts a new line, _ joins words."""
    n, bits = 0, []
    for w in text.split():
        if w == '|': bits.append('<br>'); continue
        bits.append(f'<span class="rw" style="--n:{n}"><i{" class=" + chr(34) + "glow" + chr(34) if w[0] == "*" else ""}>{w.lstrip("*").replace("_", " ")}</i></span>'); n += 1
    return ' '.join(bits)
def part(name, w, h, alt='', cls='', attrs=''):
    return f'<img loading="lazy" decoding="async" class="{cls}" src="img/scene/{name}.webp" width="{w}" height="{h}" alt="{html.escape(alt)}"{attrs}>'
DEV = {'desktop': '<rect x="-18" y="-16" width="36" height="24" rx="2.5"/><path d="M-5 14H5M0 8v6"/><circle cy="-4" r="2.2" class="f"/>', 'laptop': '<rect x="-15" y="-14" width="30" height="20" rx="2.5"/><path d="M-19 11h38l-3 3.5h-32z"/><circle cy="-4" r="2.2" class="f"/>', 'server': '<rect x="-16" y="-16" width="32" height="13" rx="2.5"/><rect x="-16" y="3" width="32" height="13" rx="2.5"/><circle cx="-10" cy="-9.5" r="1.4" class="f"/><circle cx="-10" cy="9.5" r="1.4" class="f"/><path d="M-2-9.5h13M-2 9.5h13" opacity=".6"/>'}
ROWS = 'w w m w w l m w'.split()  # the system of each PC in the pictures row0 to row7
def scene_fleet():
    rows = ''.join(part(f'row{i}', 1740, 102, '', f'row {o}', f' style="--i:{i}"') for i, o in enumerate(ROWS))
    says = ''.join(f'<p class="huge" data-on="{n}" data-off="{n + 1}">{rise(w)}</p>' for n, w in [(2, 'Windows.'), (3, 'Mac.'), (4, 'Linux.'), (5, '*Together.')])
    return f"""<section class="scene navy fleet" id="fleet" data-go="0,.7" data-scene="-.4,.45" data-steps="1,2,5" data-play="700" style="--len:2.5"><div class="pin split">
  <div class="lines"><h2 class="huge" data-on="1" data-off="2">{rise('See | them | all.')}</h2>{says}</div>
  <div class="vis"><div class="win">{part('fleet', 2160, 1350, 'The PCs page: eight Windows, Mac and Linux machines with their load, group and security score.', 'base')}{rows}</div></div>
</div></section>
"""
def scene_risk():
    finds = ''.join(f'<div style="--i:{i}">{part(f"find{i}", 1840, 170, "A finding: 7-Zip has a known vulnerability that is used in real attacks." if i == 0 else "")}</div>' for i in (3, 2, 1, 0))
    dlg = ''.join(part(f'dlg{i}', 1500, 1176, 'The recommended fixes for a PC, ticked one after the other.' if i == 3 else '', '', f' data-on="{3 + i}"' + (f' data-off="{4 + i}"' if i < 3 else '')) for i in range(4))
    return f"""<section class="scene black risk" id="risk" data-go="0,.75,1.45" data-scene="-.02,.2,.6,1.3" data-steps="1,2,3,7,7" data-play="420" style="--len:3.2"><div class="pin">
  <div class="shot1 take" data-on="1" data-off="3"><h2 class="huge">{rise('See the risk | before it *bites.')}</h2><div class="stack">{finds}</div></div>
  <div class="shot2 take split" data-on="3" data-off="7"><p class="huge">{rise('Then | *fix_it.')}</p><div class="vis"><div class="win dlg">{dlg}</div></div></div>
  <div class="shot3 take split" data-on="7"><div class="score"><svg viewBox="0 0 200 200" aria-hidden="true"><circle cx="100" cy="100" r="86"/><circle cx="100" cy="100" r="86" class="arc"/></svg><p><b data-count="96" data-from="58" data-at="7">96</b><span>Security score</span></p></div><div class="vis"><div class="win run">{part('run', 1500, 362, 'All three fixes are done and checked.')}</div><p class="sub">Helm Cloud applies the fixes you tick, then scans again to make sure they worked.</p></div></div>
</div></section>
"""
def scene_screen():
    book = [('09:00', 'Room 1', 'Check-up'), ('09:30', 'Room 2', 'Cleaning'), ('10:00', 'Room 1', 'Filling'), ('11:15', 'Room 2', 'Check-up'), ('12:00', 'Room 1', 'Cleaning'), ('14:00', 'Room 2', 'Filling')]
    rows = ''.join('<li>' + ''.join(f'<span>{c}</span>' for c in r) + '</li>' for r in book)
    return f"""<section class="scene navy screen" id="screen" data-go="0,.55" data-scene="-.02,.4" style="--len:2.3"><div class="pin">
  <div class="lines"><h2 class="huge" data-on="1" data-off="2">{rise('Any screen.')}</h2><p class="huge" data-on="2">{rise('As if you | were *there.')}</p></div>
  <div class="vis"><div class="win rs">{part('bar', 1920, 66, '', 'rbar')}{part('connect', 1120, 680, 'The page that connects to a remote PC.', 'ask')}<div class="desk" aria-hidden="true"><svg viewBox="0 0 1280 736" preserveAspectRatio="none"><path d="M0 520C220 420 380 560 600 480S1000 380 1280 500V736H0Z" fill="#17364a"/><path d="M0 610C260 520 480 660 760 570S1120 540 1280 600V736H0Z" fill="#0d2435"/></svg><div class="app"><b>Bookings: Today</b><ul>{rows}<li class="new"><span>16:00</span><span>Room 2</span><span>New booking</span></li></ul></div></div></div></div>
  <p class="sub">Windows and Mac. Straight from computer to computer when they can reach each other.</p>
</div></section>
"""
CARDS = [
    ('brass', 'Talk | to them.', 'A chat with the person at the PC, with pictures and files. End-to-end encrypted.', '<img class="c-chat" loading="lazy" src="img/docs-chat.webp" width="840" height="1300" alt="The chat window on a managed PC.">'),
    ('navy', 'Stop | the stick.', 'Block USB drives or make them read only. Approve a single one when you need to.', '<div class="c-usb" aria-hidden="true"><svg viewBox="0 0 160 90"><rect x="4" y="22" width="104" height="46" rx="11" fill="#e3b04b"/><circle cx="22" cy="45" r="5" fill="#1a1204"/><rect x="108" y="29" width="36" height="32" rx="3" fill="#d9e2ea"/><rect x="118" y="36" width="7" height="6" fill="#0b1b2b"/><rect x="118" y="48" width="7" height="6" fill="#0b1b2b"/></svg><span>Blocked</span></div>'),
    ('paper', 'Lock | every disk.', 'BitLocker and FileVault, turned on from the console. The recovery keys stay on your server.', '<svg class="c-lock" viewBox="0 0 120 140" aria-hidden="true"><path class="sh" d="M36 66V44a24 24 0 0 1 48 0v22"/><rect x="20" y="62" width="80" height="62" rx="15"/><circle cx="60" cy="88" r="7"/><path class="key" d="M60 88v14"/></svg>'),
    ('ink', 'Sleep | well.', 'Quiet hours let through only what is critical. The rest waits until morning.', '<svg class="c-moon" viewBox="0 0 120 120" aria-hidden="true"><path d="M70 12a48 48 0 1 0 40 72A42 42 0 0 1 70 12Z"/><circle cx="96" cy="22" r="1.4"/><circle cx="108" cy="50" r="1"/><circle cx="86" cy="48" r="1.1"/><circle cx="14" cy="18" r="1.2"/></svg>'),
]
def scene_cards():
    cards = ''.join(f'<article class="card {c}" data-on="{i + 1}" data-off="{i + 2}"><div class="split"><div class="ctext"><h2 class="huge">{rise(t)}</h2><p class="sub">{d}</p></div><div class="vis">{v}</div></div></article>' for i, (c, t, d, v) in enumerate(CARDS))
    return f'<section class="scene cards" id="more" data-go="0,.6,1.15,1.7" data-scene="-.02,.55,1.1,1.65" style="--len:3.5"><div class="deck">{cards}</div></section>\n'
def scene_server():
    xs, kinds = [190, 490, 790, 1130, 1430, 1730], ['desktop', 'laptop', 'server', 'desktop', 'laptop', 'desktop']
    line = lambda x: f'd="M{x} 200C{x} 350 960 290 960 460" pathLength="1"'
    ways = ''.join(f'<path class="way" {line(x)} style="--i:{abs(i - 2.5)}"/><path class="pulse" {line(x)} style="--i:{i}"/>' for i, x in enumerate(xs))
    devs = ''.join(f'<g transform="translate({x} 120)"><g class="dev" style="--i:{abs(i - 2.5)}"><g transform="scale(4.4)">{DEV[k]}</g></g></g>' for i, (x, k) in enumerate(zip(xs, kinds)))
    pins = ''.join(f'<path d="M{20 + i * 5} 9h2.6v2.6h-2.6zm0 4.6h2.6v2.6h-2.6z"/>' for i in range(20))
    ports = ''.join(f'<rect x="136" y="{y}" width="33" height="22" rx="2"/>' for y in (16, 43, 70)) + '<rect x="22" y="92" width="16" height="13" rx="2"/><rect x="50" y="94" width="12" height="11" rx="2"/><rect x="70" y="94" width="12" height="11" rx="2"/>'
    mark = ''.join(f'<g transform="rotate({a})"><path d="M10 0H22" stroke="#e3b04b" stroke-width="2" opacity=".55"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="#e3b04b"/></g>' for a in range(0, 360, 45))
    pi = f'<g transform="translate(708 398) scale(3)"><g class="pi"><rect x="3" y="3" width="162" height="102" rx="9" fill="#0e2a3f" stroke="#e3b04b" stroke-width="2.4"/><g fill="#e3b04b">{pins}</g><rect x="50" y="36" width="34" height="34" rx="3" fill="#07121e" stroke="#7f98b1" stroke-width="1.4"/><rect x="98" y="42" width="20" height="24" rx="2" fill="#07121e" stroke="#7f98b1" stroke-width="1.2"/><g fill="#c9d5e0">{ports}</g><g transform="translate(67 53) scale(.4)"><g class="turn"><circle r="6.5" fill="#e3b04b"/>{mark}</g></g></g></g>'
    return f"""<section class="scene black server" id="server" data-go=".1" data-scene="-.02,.05" data-steps="1,2,3" data-play="1300" style="--len:2.3"><div class="pin">
  <div class="lines"><h2 class="huge" data-on="1" data-off="3">{rise('Your server.')}</h2><p class="huge" data-on="3">{rise('Your *data.')}</p></div>
  <svg class="net" viewBox="96 36 1728 690" role="img" aria-label="Six PCs, each connected to one small server.">{ways}{devs}{pi}</svg>
  <div class="lines subs"><p class="sub" data-on="1" data-off="3">Even a Raspberry Pi is enough.</p><p class="sub" data-on="3">No ports to open on a client&rsquo;s network.</p></div>
</div></section>
"""
def scene_guard():
    lock = '<svg viewBox="14 8 92 122" aria-hidden="true"><path class="sh" d="M36 66V44a24 24 0 0 1 48 0v22"/><rect x="20" y="62" width="80" height="62" rx="15"/><circle cx="60" cy="88" r="7"/><path class="key" d="M60 88v14"/></svg>'
    doors = [
        ('Two steps to sign in.', 'A password and a code, or a passkey.'),
        ('Dangerous actions ask again.', 'Running a script on many PCs needs a fresh code.'),
        ('Updates must be signed.', 'The server and agents refuse one that isn&rsquo;t.'),
        ('Every action is written down.', 'The activity log keeps who did what.'),
    ]
    li = ''.join(f'<li data-on="{i + 2}">{lock}<div><h3>{t}</h3><p>{d}</p></div></li>' for i, (t, d) in enumerate(doors))
    return f"""<section class="scene navy guard" id="secure" data-go=".1" data-scene="-.02,.05" data-steps="1,2,5" data-play="450" style="--len:2.3"><div class="pin split">
  <div class="gtext"><h2 class="huge" data-on="1">{rise('A lock | on every | *door.')}</h2><a class="go" href="docs.html#security">How it is secured</a></div>
  <ul class="locks">{li}</ul>
</div></section>
"""
def scene_pocket():
    ph = ''.join(f'<div class="ph p{i}">{pic(n, a, 1170, 2532)}</div>' for i, (n, a) in enumerate(PHONES))
    note = lambda n, t, d: f'<div class="note" data-on="{n}"><i>{LOGO}</i><b>{t}</b><span>{d}</span><small>now</small></div>'
    return f"""<section class="scene navy pocket" id="phone" data-go=".15" data-scene="-.02,.1" data-steps="1,2,4" data-play="750" style="--len:2.3"><div class="pin">
  <h2 class="huge" data-on="1">{rise('In your *pocket.')}</h2>
  <div class="phs">{ph}{note(3, 'Drive C: is almost full', 'WAREHOUSE-PC')}{note(4, 'Clean-up script ran', '18 GB freed. Alert closed.')}</div>
</div></section>
"""
def scene_setup():
    ico = lambda k: f'<svg viewBox="-24 -20 48 40" aria-hidden="true">{DEV[k]}</svg>'
    steps = [
        ('Install the server.', 'On a PC that stays on, or on a Raspberry Pi. You do this once.', f'<div class="su-srv">{ico("server")}<span><i></i></span></div>'),
        ('Add a PC.', 'Make an installer in the console and run it on the PC. Each one works only once.', f'<div class="su-os">{"".join(f"<span>{ico(k)}{n}</span>" for k, n in [("desktop", "Windows"), ("laptop", "Mac"), ("server", "Linux")])}</div>'),
        ('Done.', 'Pick a plan for the PC. Helm Cloud sets up the rest.', f'<div class="su-ok">{ico("desktop")}<b>RECEPTION-01</b><em>Online</em></div>'),
    ]
    li = ''.join(f'<li data-on="{i + 2}"><div class="su-art" aria-hidden="true">{art}</div><div><h3>{t}</h3><p>{d}</p></div></li>' for i, (t, d, art) in enumerate(steps))
    return f"""<section class="scene navy setup" id="setup" data-go=".1" data-scene="-.02,.05" data-steps="1,2,4" data-play="700" style="--len:2.3"><div class="pin">
  <h2 class="huge" data-on="1">{rise('Up and running | in *minutes.')}</h2>
  <ol>{li}</ol>
  <a class="go" href="download.html#install">See every step</a>
</div></section>
"""
def scene_words():
    return f"""<section class="scene words" data-go="0" data-scene="-.02" data-steps="1,3" data-play="900" style="--len:1.9"><div class="pin"><h2><span data-on="1" data-off="2">Free.</span> <span data-on="2" data-off="3">Open source.</span> <span data-on="3"><em class="glow">Yours.</em></span></h2></div></section>
"""

# The film waits at the side of the home page and opens large (site/film.js). Without JavaScript the links play the file itself.
FILM = '''<a class="filmtab" href="film/helm-cloud.mp4" data-film aria-label="Watch the film, 48 seconds"><span class="ft-pic"><img src="img/film.webp" width="1920" height="1080" alt=""><i></i></span><span class="ft-text"><b>Watch the film</b><small>48 seconds</small></span></a>
<dialog class="film" id="film-player" aria-label="The Helm Cloud film"><button type="button" aria-label="Close the film"></button><video controls preload="none" playsinline width="1920" height="1080" poster="img/film.webp" aria-label="Eight PCs and their troubles come together on one calm screen. With music, without speech."><source src="film/helm-cloud-720.mp4" type="video/mp4" media="(max-width: 760px)"><source src="film/helm-cloud.mp4" type="video/mp4"></video></dialog>
'''

KNOBS = ''.join(f'<g transform="rotate({a})"><path d="M10 0H22"/><rect x="24.5" y="-4" width="8" height="8" rx="2.2"/></g>' for a in range(-90, 270, 45))
GUIDE = f'''<button class="guide ask" type="button" aria-label="Go on to the next part of the page"><svg viewBox="-35 -35 70 70" aria-hidden="true"><g><circle r="6.5"/>{KNOBS}</g></svg><span>Scroll</span><i></i></button><div class="edge" aria-hidden="true"></div>
'''

home = f'''<section class="hero">
  <div class="wrap herocenter">
    <p class="heromark">{LOGO}</p>
    <h1><span class="ln"><span>Every PC.</span></span> <span class="ln"><span class="glow">One calm screen.</span></span></h1>
    <p class="lead rise">Look after every Windows PC, Mac and Linux machine from your own server. In a browser, or on your phone.</p>
    <div class="cta rise"><a class="btn primary big" href="download.html">Download</a><a class="go" href="film/helm-cloud.mp4" data-film>Watch the film</a></div>
  </div>
  <div class="stage"><figure class="display" data-scale>{pic('home', 'The Helm Cloud home screen: one thing needs you, seven of eight PCs online, an average security score of 92, and a line showing how many PCs were reachable.', lazy=False)}</figure></div>
</section>

{scene_fleet()}{scene_risk()}{scene_screen()}{scene_cards()}{scene_server()}{scene_guard()}{scene_pocket()}
{scene_setup()}{scene_words()}
<section class="endcta last"><div class="wrap rv"><p class="heromark">{LOGO}</p><h2>Ready when you are.</h2><p>Free and open source. Your first PC takes a few minutes.</p><div class="cta"><a class="btn primary big" href="download.html">Download</a><a class="go" href="docs.html">Read the docs</a></div></div></section>
{FILM}{GUIDE}'''

# ---------------------------------------------------------------- features
features = '<section class="pagehead black"><div class="wrap"><h1><span class="ln"><span>Everything it does.</span></span> <span class="ln"><span class="glow">Nothing you don\'t need.</span></span></h1><p class="lead">All the tools to look after other people\'s computers, on one page you can open anywhere.</p></div></section>\n'
STORY = [
    ('Your whole fleet at a glance.', 'Every machine with its live load, group and a security score from 0 to 100. Search, filter, and act on many PCs at once. A PC that is offline is hatched, so quiet never looks like broken.', 'pcs', 'The PCs list: each machine with live CPU and memory, its group and a security score.'),
    ('Open any PC and fix it.', 'Vitals, suggested fixes in plain words, and every tool: remote screen on Windows and Mac, a real terminal, files, processes, services, event logs, and an end-to-end encrypted chat with the person at the PC that takes pictures and files.', 'pc-detail', 'One PC open in a side pane: processor, memory and drive, 30 days of reachability, and a menu of tools.'),
    ('See what is risky first.', 'Known vulnerabilities, missing updates and risky settings, worst first. Tick the fixes you want, and Helm Cloud applies them and checks the PC again. Matches are marked as potentially affected; Helm Cloud never tries to exploit anything to prove it.', 'security', 'The Security page listing findings across the fleet, worst first.'),
]
steps = ''.join('<article class="step%s" data-step="%d"><h2>%s</h2><p>%s</p><div class="inlineshot">%s</div></article>' % (' on' if i == 0 else '', i, html.escape(t), html.escape(d), pic(src, alt)) for i, (t, d, src, alt) in enumerate(STORY))
layers = ''.join('<img class="layer%s" data-step="%d" src="img/%s.webp" width="2880" height="1800" alt=""%s>' % (' on' if i == 0 else '', i, src, '' if i == 0 else ' loading="lazy"') for i, (t, d, src, alt) in enumerate(STORY))
features += '<section class="story" id="story"><div class="wrap storygrid"><div class="steps-col">' + steps + '</div><div class="media-col" aria-hidden="true"><figure class="display"><div class="layers">' + layers + '</div></figure></div></div></section>\n'
features += f'''<section class="grey"><div class="wrap">
  <header class="sechead rv"><h2>Install apps.<br>On any PC, at any time.</h2><p>Pick from a catalogue, or search all of winget and Homebrew. Now, or at a set time, with a result for every machine.</p></header>
  <figure class="display rv"><img loading="lazy" src="img/app-store.gif" width="900" height="570" alt="Searching the app store, selecting three apps, and scheduling their installation for a set time."></figure>
</div></section>
<section class="white"><div class="wrap">
  <header class="sechead rv"><h2>And all of this.</h2></header>
  <div class="allgrid">
'''
for t, d in [
    ('Plans', 'Name a set of modules and settings once and put PCs on it. Change the plan, and they all follow. Any PC can differ where it must.'),
    ('Self management', 'The agent installs updates and restarts, applies safe fixes, removes threats and keeps apps and services healthy on its own.'),
    ('The antivirus you have', 'Helm Cloud drives Microsoft Defender, ClamAV or XProtect, installs one where it is missing and keeps its definitions fresh.'),
    ('Disk encryption', 'Turn on BitLocker or FileVault from the console. The recovery key is stored on your server, ready when someone is locked out.'),
    ('Hardware health', 'An alert when a disk shows signs of failure or a laptop battery is worn, so you can act while there is still time.'),
    ('USB and program control', 'Block USB drives or make them read only, and name programs that may not run. Approve a single drive, or unlock a PC for an hour.'),
    ('Safe updates', 'A new agent goes to a test PC of yours first, and to the others when you release it. A PC on which it does not work goes back by itself.'),
    ('App in use', 'See which app is in use on a PC while its page is open. Only the app is named, never the document.'),
    ('Isolate a PC', 'One click cuts a suspicious PC off from the network. It is released by itself after the time you choose.'),
    ('Automation', 'A script library in PowerShell and Bash, schedules, patch windows, and a result for every PC.'),
    ('Alerts where you are', 'Phone notifications, e-mail or Telegram. Quiet hours hold back what can wait.'),
    ('Repair on alert', 'A rule of your own can run a script when it raises an alert, and tells you whether it helped.'),
    ('Watched devices', 'Routers, printers, cameras and NAS boxes, checked by a PC on the same network.'),
    ('Passkeys', 'Sign in with a fingerprint, a face or a device PIN. Your password and code keep working.'),
    ('Backup copies', 'Every daily backup a second time: encrypted, on another PC, in a synced folder or on a shared drive.'),
    ('Outside alarm', 'A monitoring service of your choice tells you when the Helm server itself is down.'),
    ('People and roles', 'Everyone signs in as themselves, and the activity log shows who did what. Sessions are never recorded as video.'),
]:
    features += f'    <div class="rv"><h3>{t}</h3><p>{d}</p></div>\n'
features += f'''  </div>
</div></section>
<section class="black"><div class="wrap">
  <header class="sechead rv"><h2>In your pocket, too.</h2><p>Open the console in your phone&rsquo;s browser and add it to the Home Screen. On an iPhone, notifications work from there only.</p></header>
  {phones()}
</div></section>
<section class="grey hosting" id="hosting">
  <div class="wrap">
    <header class="sechead rv"><h2>Nothing in someone else&rsquo;s cloud.</h2></header>
    <dl class="rv">
      <div><dt>No open ports</dt><dd>Agents dial out to your server. There is nothing to open or forward on a client&rsquo;s network.</dd></div>
      <div><dt>Runs on small hardware</dt><dd>One program and a few data files. A Raspberry Pi is enough.</dd></div>
      <div><dt>Two-step sign-in</dt><dd>A passkey, a password with an authenticator code, or Google. Dangerous actions ask again.</dd></div>
      <div><dt>Signed updates</dt><dd>The server and the agents check the signature first, and a backup is taken.</dd></div>
      <div><dt>HTTPS without the chore</dt><dd>Publish the console with Tailscale Funnel. One command on the server.</dd></div>
      <div><dt>Goes back by itself</dt><dd>A server or agent update that does not work is undone. You can also go back to any release.</dd></div>
    </dl>
  </div>
</section>

<section class="grey custom" id="custom">
  <div class="wrap">
    <header class="sechead rv"><h2>Make it yours.</h2><p>Pick a look and an accent. The preview changes as you go.</p></header>
    <div class="customgrid">
      <div class="controls" role="group" aria-label="Customize the console">
        <div class="ctl"><span class="ctl-l">Look</span><div class="chips" data-ctl="look"></div></div>
        <div class="ctl"><span class="ctl-l">Accent</span><div class="swatches" data-ctl="accent"></div></div>
        <div class="ctl"><span class="ctl-l">Mode</span><div class="seg" data-ctl="mode"></div></div>
        <div class="ctl"><span class="ctl-l">Density</span><div class="seg" data-ctl="density"></div></div>
        <div class="ctl"><span class="ctl-l">Corners</span><div class="seg" data-ctl="shape"></div></div>
      </div>
      <div class="pv" id="pv" aria-label="Live preview of the customized console">
        <aside class="pv-side"><div class="pv-brand"><span class="pv-logo">{LOGO}</span><b>Helm Cloud</b></div><span class="pv-nav on">Home</span><span class="pv-nav">PCs</span><span class="pv-nav">Security</span><span class="pv-nav">Software</span><span class="pv-nav">Settings</span></aside>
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

<section class="endcta"><div class="wrap rv"><h2>Ready to try it?</h2><p>A spare PC or a Raspberry Pi is all you need.</p><div class="cta"><a class="btn primary big" href="download.html">Download</a><a class="go" href="docs.html">Read the docs</a></div></div></section>
'''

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
    <p class="more">Also: <a href="{REL}Helm-Viewer-Setup.msi">Helm Viewer for Windows</a> (open remote screens in a desktop window; it keeps itself up to date). Every file, with checksums, is on the <a href="{REPO}/releases/latest">latest release page</a>.</p>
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
toc = [('overview','How it fits together'),('windows','Install the server on Windows'),('linux','Install the server on Linux or a Pi'),('signin','Signing in'),('addpc','Add a PC'),('plans','Plans and onboarding'),('pcpage','The page of a PC'),('updates','Updates and rolling back'),('backups','Backups'),('alerts','Alerts'),('chat','Chat with the person at a PC'),('fixes','Fixing security findings'),('encryption','Disk encryption'),('hardware','Hardware health'),('usb','USB drives and programs'),('security','Security')]
docs = pagehead('Documentation', 'The essentials for installing, running and updating Helm Cloud. The full text is in the <a href="' + REPO + '#readme">README</a>.')
docs += '<div class="wrap docgrid"><nav class="toc" aria-label="On this page"><ul>' + ''.join(f'<li><a href="#{i}">{t}</a></li>' for i, t in toc) + '</ul></nav><div class="prose">\n'
docs += sec('overview', 'How it fits together', '''<p>Helm has three parts. The <b>agent</b> is a small service on each PC that dials out to your server, so no ports need opening on the PC's network. The <b>server</b> is one program and a JSON state file; it serves the console and relays screen, terminal and file traffic between your browser and the PCs. The <b>console</b> is the web page you sign in to.</p>
<p>The agent only connects the PC. The console decides what each PC gets: remote management (RMM), antivirus, threat detection (EDR), or any mix.</p>''')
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
<p>For remote screen the person using the PC gets an Allow or Deny prompt and a banner while you are connected. At the sign-in or lock screen, or when nobody has touched the PC for 5 minutes, it connects straight away. If nobody answers, an administrator can press <b>Connect now</b>. PCs set to always ask are left out. Terminal and file access do not prompt, because they are administrator tools that run as SYSTEM.</p>
<p>When your computer and the PC can reach each other, for example in the same office, the remote screen connects them directly and the status line shows <i>direct</i>. Your browser may ask for access to your local network first. Otherwise the picture goes through your server.</p>
<p><b>Shorter route.</b> Under <b>Settings, Remote screen</b> you can give remote screens one open UDP port of your own server. They then skip the detour through the server\'s web address, and often connect straight from one network to another. Helm Cloud can open the port on your router, and <b>Check the route</b> has your PCs and your browser try it. The port lets in only the two sides of a session you have opened.</p>
<p>If the connection breaks, the remote screen reconnects by itself and the person at the PC is not asked again. It also goes on after the PC restarts or someone signs out there. You have 3 minutes to come back; for the PC, Helm Cloud waits up to 5.</p>
<p>On a Windows computer the remote screen opens in <b>Helm Viewer</b>, a window of its own with full screen, the Windows key and Alt+Tab. Prefer the browser? Choose it once and Helm Cloud remembers.</p>
<p>Helm Viewer keeps itself up to date. New versions come from your own server, are checked for the Helm signature and are installed while no remote screen is open, without a question from Windows. Open it from the Start menu to see its version or to update at once.</p>
''' + dshot('viewer.png', 'Helm Viewer waiting for an answer, with a Connect now button.', 'Helm Viewer: wait for the answer, or connect now.') + dshot('viewer-update.png', 'Helm Viewer opened from the Start menu: a new version is ready, with an Update now button.', 'Opened from the Start menu: the version, and Update now when there is a newer one.') + dshot('route.png', 'The Shorter route settings: switched on, the port open, and three PCs that reach it.', 'Settings, Remote screen: one port of your own server.') + dshot('addpc.png', 'The Download agent page with a choice of Windows, Linux and macOS.', 'Download agent: pick the system and run the one-PC installer.') + '''''')
docs += sec('plans', 'Plans and onboarding', '''<p>When a new PC connects, the console opens its onboarding: choose a plan, a name, a group and tags. Once a plan is saved, Helm Cloud sets the PC up by itself: it installs the antivirus engine where needed, makes sure the firewall tool for isolation is there, turns on Wake-on-LAN and fetches the first definitions.</p>
<p>The server enforces the plan. A PC with only Antivirus cannot be sent a remote management command.</p>
<p>Plans live under Fleet, Plans. They are named and reusable: change one and every PC on it follows. A plan sets the modules, the update window, the antivirus schedule, automatic fixes and PC options, and a PC can override any section for itself.</p>
<p>Five default plans are built in and never change. <b>Customise</b> makes a copy you can edit, with a tab for General, Remote management, Antivirus, Threat detection and Self management. A tab is greyed out until its module is ticked.</p>
<p><b>Self management</b> is a built-in plan. The agent installs updates in the window and restarts, applies safe one-click fixes, removes active malware, cuts a PC off the network on a strong sign of an attack, and keeps apps and services healthy overnight. You choose whether it keeps working when the server cannot be reached.</p>
''' + dshot('onboarding.png', 'A new PC has connected: choose a plan, then name it.', 'A new PC asks for a plan before it can be managed.') + dshot('plans.png', 'The Plans page with five built-in plans, including Self management.', 'Plans are reusable. Change one and every PC on it follows.') + '<div class="docshot">' + shot('img/docs-new-plan.gif', 'Creating a plan: name it, pick the modules, then scroll through its settings.', 900, 573) + '<p class="cap">Making a plan of your own.</p></div>' + dshot('plan-edit.png', 'The plan editor showing the Self management settings.', 'Self management: what the agent does on its own, and what it does when the server cannot be reached.') + dshot('pc-plan.png', 'One PC on the Self management plan, with a switch to override a section for this PC only.', 'On a PC, any section can be overridden for that PC alone.') + '''''')
docs += sec('pcpage', 'The page of a PC', '''<p>Select a PC to open its page. Overview, Remote screen, Chat and Files come first in its menu; everything else is under <b>Manage</b>, <b>Protect</b> and <b>This PC</b>.</p>
<p><b>Power</b>, at the top, restarts or shuts the PC down now or after up to 15 minutes, with a message to the person using it. It also locks the PC, puts it to sleep, signs the person out, and wakes a PC that is offline.</p>
<p><b>Edit</b> changes the name, group, tags and notes. On a phone, Edit, Scan now and Maintenance are under the button with three dots.</p>''')
docs += sec('updates', 'Updates and rolling back', '''<p>Open <b>Settings &gt; Updates</b>. It shows the version you run, checks for a new one every hour and lists every release with its change log. Each has <b>Install</b> (newer) or <b>Roll back to this</b> (older).</p>
<p>A backup is taken first, the file is checked against the release signature, and the server restarts by itself. PCs reconnect within seconds. <b>Update PCs now</b> rolls the new agent out, and each PC verifies the signature before swapping.</p>
<p><b>Try new versions on a test PC first:</b> choose a PC of your own in the same place. A new agent goes there first, and the other PCs stay on the version they run. When it has run well for an hour you get an alert, and <b>Release</b> gives it to everyone. The other PCs can also follow by themselves after 1 hour, 24 hours or 3 days without problems. If the test PC has trouble, the version is stopped.</p>
<p><b>Goes back by itself:</b> a PC on which the new agent does not start or cannot connect returns to the version before, on Windows, Mac and Linux. The server does the same with its own updates, and you get an alert.</p>
<p><b>On a Mac</b> the Helm app in the menu bar, with the chat window and the screen capture, updates itself along with the agent. It asks for Screen Recording and Accessibility, which the remote screen needs. Allow both for HelmMenu in System Settings; an update keeps them. A Mac that comes from a version before 2.1.14 asks once more.</p>
<p>Rolling back is safe for the program, but an older version may not understand data a newer one saved. If something looks wrong, restore the automatic backup under Settings.</p>
''' + dshot('updates.png', 'Settings, Updates: the running version, PCs on the latest agent and automatic update options.', 'Settings, Updates.') + '''''')
docs += sec('backups', 'Backups', '''<p>The server makes a backup every day and keeps them for 14 days. You can create, download and restore backups under <b>Settings &gt; Backups and health</b>. A restore asks for a fresh authenticator code. For uptime monitoring, <code>/healthz</code> answers without signing in and returns 503 when the data folder cannot be written.</p>
<p><b>Backup copies</b> on the same page store every daily backup a second time, encrypted with your passphrase: on up to three of your PCs, in a folder that OneDrive, Google Drive or Dropbox keeps in sync, or on a shared drive (NAS). Write the passphrase down away from the server, because nobody can recover it. To restore on a new server, choose <b>Upload a backup</b>, pick the <code>.helmbackup</code> file and type the passphrase.</p>
<p><b>Outside alarm</b> uses a check-in link from a monitoring service such as healthchecks.io. When your server stops checking in, that service messages you.</p>
''' + dshot('backups.png', 'Settings, Backups and health: back up now, upload a backup and the list of restore points.', 'Settings, Backups and health.') + '''''')
docs += sec('alerts', 'Alerts', '''<p>Alerts arrive as phone notifications, by e-mail or by Telegram. Choose the rules, the limits and your <b>quiet hours</b> under <b>Settings &gt; Alerts</b>. During quiet hours only critical alerts are sent, and the rest arrive in one message afterwards. The <b>Maintenance</b> button on a PC pauses its alerts while you work on it.</p>
<p>On the <b>Alerts</b> page you can add rules of your own, and let a rule run a script from your library when it raises an alert. A script runs at most three times a day for the same PC and rule.</p>
<p><b>Watched devices</b>, on the same page, are routers, printers, cameras and NAS boxes that one of your PCs checks: whether it answers, whether a port is open or whether a web page loads. Choose a PC that is always on.</p>
<p>The page of an offline PC says what is known about the reason, and the PC adds what went wrong when it is back.</p>
<p>PCs start normally while your server is off. The Helm icon says what is wrong, and the PC connects by itself when the server is back.</p>''')
docs += sec('chat', 'Chat with the person at a PC', '''<p>Write to a PC from the <b>Inbox</b> or from its <b>Chat</b> tab. A chat window opens at the PC. It is part of the agent on Windows, Mac and Linux, has your brand colour, and never takes the keyboard away from someone who is typing.</p>
<p>Pictures and files go both ways: use the paper clip, drop them on the conversation or paste them. With the camera button, the person at the PC sends you a picture of the screen, after having looked at it. Files can be up to 25 MB, are stored encrypted on your own server and are removed after 30 days.</p>
<p><b>Chats are end-to-end encrypted.</b> Messages, pictures and files are locked in your browser and opened only on the PC, and the other way round; your server cannot read them, and alerts only say who wrote. The first time you open the Inbox, Helm Cloud makes one chat key. Save it in your password manager: every other browser or phone asks for it once, and nobody can restore it. The console must be open on its https address.</p>
<p>To be sure that nobody sits in between, click <b>End-to-end encrypted</b> under a chat and compare the safety code with the one at the top of the chat window on the PC.</p>
<p>Both sides see when the other person is typing. The person at the PC sees your name from <b>My account</b>.</p>
<p>On Linux the window needs GTK 3 for Python, which most desktops have; without it the chat opens in a browser.</p>
''' + dshot('inbox.png', 'The Inbox: a conversation with the person at a PC, with a picture of their screen and a PDF.', 'The conversation in the console.') + dshot('chat.png', 'The chat window on the PC with the same conversation, a picture and a PDF to save.', 'The same conversation at the PC.', 420, 650) + '''''')
docs += sec('fixes', 'Fixing security findings', '''<p>Open a PC, choose <b>Findings</b> and press <b>Apply recommended fixes</b>. Helm Cloud lists what it can do: update programs with known vulnerabilities, install missing updates and correct risky settings. These are ticked for you.</p>
<p>Steps that change how the PC works, such as removing a program, blocking a port or restarting, are listed apart and wait for your tick. What needs a person at the PC, such as Secure Boot, is listed as well.</p>
<p>The work goes on when you close the page. At the end the PC is scanned again, so <b>Done</b> means the finding is gone. If something needs a restart or has no update, the line says so.</p>
<p>The same button on the <b>Security</b> page applies the recommended steps on several PCs at once.</p>
<p>A vulnerability that has no update yet stays in the list but does not lower the score of the PC. It counts again when an update appears.</p>
''' + dshot('fixes.png', 'Apply fixes on a PC: recommended steps are ticked, the others wait for a decision.', 'Choose the fixes for a PC. Nothing disruptive is ticked for you.') + '''''')
docs += sec('encryption', 'Disk encryption', '''<p>Open a PC, choose <b>Findings</b> and press <b>Turn on BitLocker</b>, or <b>Turn on FileVault</b> on a Mac. To do it for every PC on a plan, switch on <b>Encrypt the system drive</b> in that plan. Plans never encrypt a server.</p>
<p>On Windows, Helm Cloud stores the recovery key on your server first and only then turns encryption on. It starts after the next restart. On a Mac, the person confirms it with their own password at the next sign-out or sign-in. Windows PCs that are already encrypted send their key by themselves.</p>
<p>When someone is locked out, press <b>Show key</b>, compare the key ID with the one on their screen and read out the digits. It works while the PC is offline, asks for a fresh authenticator code or passkey, and is written to the activity log. A BitLocker key that was looked at is replaced once the PC is back online.</p>
<p>The keys are stored encrypted and are part of every backup, so keep downloaded backups safe.</p>
''' + dshot('encryption.png', 'The Disk encryption tab of the Security page: every PC, the state of its system drive and whether its recovery key is stored.', 'Every PC, the state of its drive and whether its key is stored.') + '''''')
docs += sec('hardware', 'Hardware health', '''<p>Twice a day every PC reports what its disks and battery say about their own condition. The <b>Hardware health</b> panel on the PC\'s <b>Overview</b> shows it, and <b>Check now</b> asks again.</p>
<ul><li>A disk with its first errors, or an SSD near the end of its life, gives a warning. A disk that is failing gives a critical alert, which also reaches you during quiet hours.</li>
<li>A battery that holds less than 70% of its original capacity gives a warning. Change the limit under <b>Settings &gt; Alerts</b>.</li>
<li>A plan can also show a message on the PC when its disk is failing. This is off until you turn it on.</li></ul>
<p>Windows PCs and Macs need nothing extra. On Linux, press <b>Install it</b> in the panel to add the free tool smartmontools. Virtual machines, SD cards and many USB drives do not report their condition and show as <b>Not reported</b>. Some disks fail without any sign, so keep your backups.</p>
''' + dshot('hardware.png', 'The Hardware health panel of a PC: one good SSD and one failing hard disk, with the reasons.', 'One disk is fine, the other should be replaced now.') + '''''')
docs += sec('usb', 'USB drives and programs', '''<p>Open <b>Plans</b>, edit a plan of your own and choose <b>USB and programs</b>. USB drives can be allowed, read only or blocked, and you can list programs that may not run. To set it for one PC only, open the PC\'s <b>Plan</b> tab.</p>
<ul><li>Only USB sticks and disks are affected. Keyboards, mice, printers and charging keep working, and a disk the PC runs from is never touched.</li>
<li>If a PC backs up to a USB disk, approve that disk on the PC\'s <b>USB and programs</b> page before you turn blocking on.</li>
<li><b>Allow for 1 hour</b> or <b>24 hours</b> lets every drive work on that PC, and ends by itself.</li>
<li>A listed program is closed as soon as it opens. One that is open when you add it stays until it is closed, so nobody loses work.</li></ul>
<p>The person at the PC is told why something does not open, with your support contact. The rules also hold while the PC cannot reach your server. Phones connected as a camera or media player are not blocked. On a Mac, a drive can appear for a few seconds before Helm closes it.</p>
''' + dshot('usb.png', 'The USB and programs page of a PC: USB drives are blocked, one approved drive works and another is blocked.', 'The approved drive works, the other one does not open.') + '''''')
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
    open(os.path.join(SITE, f), 'w', encoding='utf-8').write(page(f, t, d, b, extra=f'<script src="film.js{V}" defer></script><script src="guide.js{V}" defer></script><script src="scenes.js{V}" onerror="document.documentElement.classList.remove(\'motion\')" defer></script>' if f == 'index.html' else f'<script src="custom.js{V}" defer></script>' if f == 'features.html' else f'<script src="archive.js{V}" defer></script>' if f == 'archive.html' else ''))
print('wrote', ', '.join(out), '-', len(entries), 'releases')
