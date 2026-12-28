# The chat window on Linux desktops. The agent starts it inside the session of the person at the screen; the text of this
# file arrives on standard input. It needs Python and GTK 3, which every common desktop has. Exit code 3 means that they
# are missing, and the agent opens the chat in a browser instead.
import sys
try:
    import gi
    gi.require_version("Gtk", "3.0")
    gi.require_version("Gdk", "3.0")
    from gi.repository import Gtk, Gdk, GdkPixbuf, Gio, GLib, Pango
    if not Gtk.init_check(None)[0]:
        sys.exit(3)
except (ImportError, ValueError):
    sys.exit(3)
try:  # not on every desktop; without it pictures are less sharp on high-resolution screens, and there are no lights
    gi.require_foreign("cairo")
    CAIRO = True
except (ImportError, AttributeError):
    CAIRO = False
import datetime, json, os, re, tempfile, threading, urllib.error, urllib.parse, urllib.request

STATUS = os.path.join(os.environ.get("HELM_PUBLIC_DIR", "/run/helm-agent"), "status.json")
MAX_PENDING = 5
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}))  # the agent is on this computer: never through a proxy

DARK = dict(bg="#0b1b2b", bar="#0d2033", panel="#12263a", line="#1f3650", text="#eaf0f6", muted="#8da2b8", accent="#e3b04b", ink="#1a1204", mine="#3a2f12", hover="#1a3350", ok="#4cc38a", bad="#ff7b7b")
LIGHT = dict(bg="#f3f6fa", bar="#ffffff", panel="#ffffff", line="#dbe3ec", text="#0b1b2b", muted="#5b6d80", accent="#8a6200", ink="#ffffff", mine="#f5e8c8", hover="#e9eef4", ok="#1b8348", bad="#b93228")

CSS = """
window.helm, .helm .log, .helm .log viewport { background: %(bg)s; }
.helm label { color: %(text)s; }
.helm .bar { background: %(bar)s; border-bottom: 1px solid %(line)s; padding: 10px 16px; }
.helm .title { font-weight: 600; font-size: 1.15em; }
.helm .state, .helm .meta, .helm .day, .helm .size, .helm .hint { color: %(muted)s; font-size: .88em; }
.helm .dot { min-width: 8px; min-height: 8px; border-radius: 4px; background: %(muted)s; }
.helm .dot.ok { background: %(ok)s; } .helm .dot.bad { background: %(bad)s; }
.helm .bubble { padding: 8px 12px; border-radius: 14px; background: %(panel)s; border: 1px solid %(line)s; }
.helm .bubble.admin { border-bottom-left-radius: 4px; }
.helm .bubble.user { background: %(mine)s; border-color: %(mine)s; border-bottom-right-radius: 4px; }
.helm .bubble label selection { background: %(accent)s; color: %(ink)s; }
.helm .typing { color: %(accent)s; font-size: .88em; }
.helm .tag { background: alpha(%(accent)s, .24); border-radius: 9px; padding: 8px; font-size: .85em; min-width: 26px; }
.helm .fname { font-weight: 600; }
.helm button.flat { background: none; border: none; box-shadow: none; padding: 2px; color: %(muted)s; border-radius: 9px; }
.helm button.flat:hover { background: %(hover)s; color: %(text)s; }
.helm button.flat:focus { box-shadow: inset 0 0 0 2px %(accent)s; }
.helm .chip { background: %(panel)s; border: 1px solid %(line)s; border-radius: 10px; padding: 6px; }
.helm .note { color: %(bad)s; font-size: .88em; } .helm .note.calm { color: %(muted)s; }
.helm .compose { background: %(panel)s; border: 1px solid %(line)s; border-radius: 14px; padding: 5px 6px; }
.helm .compose.on { border-color: %(accent)s; }
.helm textview, .helm textview text { background: %(panel)s; color: %(text)s; caret-color: %(text)s; }
.helm button.send { background: %(accent)s; color: %(ink)s; border: none; box-shadow: none; border-radius: 18px; min-width: 36px; min-height: 36px; padding: 0; }
.helm button.send:disabled { background: %(hover)s; color: %(muted)s; }
.helm button.send:focus { box-shadow: inset 0 0 0 2px %(text)s; }
"""


def mix(a, b, t):
    f = lambda s: [int(s[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join("%02x" % round(x + (y - x) * t) for x, y in zip(f(a), f(b)))


def colours(accent):
    dark = False
    try:  # the desktop's own light or dark setting
        src = Gio.SettingsSchemaSource.get_default()
        sch = src and src.lookup("org.gnome.desktop.interface", True)
        if sch and sch.has_key("color-scheme"):
            dark = "dark" in Gio.Settings.new("org.gnome.desktop.interface").get_string("color-scheme")
    except GLib.Error:
        pass
    st = Gtk.Settings.get_default()
    dark = dark or "dark" in (st.get_property("gtk-theme-name") or "").lower() or st.get_property("gtk-application-prefer-dark-theme")
    c = dict(DARK if dark else LIGHT)
    if re.fullmatch(r"#[0-9a-fA-F]{6}", accent or ""):
        r, g, b = (int(accent[i:i + 2], 16) for i in (1, 3, 5))
        c["accent"], c["ink"] = accent, "#10181a" if .299 * r + .587 * g + .114 * b > 150 else "#ffffff"
        c["mine"] = mix(c["panel"], accent, .22)
    return c


def size_text(n):
    return "%.1f MB" % (n / 1048576) if n >= 1048576 else "%d KB" % round(n / 1024) if n >= 1024 else "%d bytes" % n


def picture_name(name, kind):  # the ending always says picture, so that opening it can never start a program
    return (os.path.splitext(name)[0] or "picture") + "." + {"jpeg": "jpg"}.get(kind, kind)


def kind_of(b):
    if b[:8] == b"\x89PNG\r\n\x1a\n": return "png"
    if b[:3] == b"\xff\xd8\xff": return "jpeg"
    if b[:6] in (b"GIF87a", b"GIF89a"): return "gif"
    if b[:4] == b"RIFF" and b[8:12] == b"WEBP": return "webp"
    return ""


def pixbuf(b, w, h):
    """A picture made small enough for w by h, or None."""
    try:
        ld = GdkPixbuf.PixbufLoader()
        def sized(l, iw, ih):
            if iw * ih > 80000000:
                l.set_size(1, 1)
            else:
                f = min(1, w / max(1, iw), h / max(1, ih))
                l.set_size(max(1, int(iw * f)), max(1, int(ih * f)))
        ld.connect("size-prepared", sized)
        ld.write(b)
        ld.close()
        return ld.get_pixbuf()
    except GLib.Error:
        return None


def put(img, p, k):
    """Shows a picture that pixbuf made k times as large, so that it is sharp on a high-resolution screen."""
    if k > 1:
        img.set_from_surface(Gdk.cairo_surface_create_from_pixbuf(p, k, None))
    else:
        img.set_from_pixbuf(p)


class Agent:
    """The agent's own address on this computer. It changes when the agent restarts, so it is read every time."""
    def base(self):
        with open(STATUS, encoding="utf-8") as f:
            s = json.load(f)
        if not s.get("control") or not s.get("chatToken"):
            raise OSError("The Helm agent is not ready yet")
        return "http://%s/chat/%s/" % (s["control"], s["chatToken"])

    def call(self, path, body=None, kind="application/octet-stream", wait=10):
        req = urllib.request.Request(self.base() + path, data=body, headers={"X-Helm-Chat": "1", "Content-Type": kind} if body is not None else {})
        try:
            with HTTP.open(req, timeout=wait) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            t = e.read(300).decode("utf-8", "replace").strip()
            raise OSError(t[:1].upper() + t[1:] if t else "That did not work")
        except (urllib.error.URLError, TimeoutError, ConnectionError):
            raise OSError("The Helm agent on this computer does not answer")


class Window(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Chat with support")
        self.agent, self.state, self.sig, self.admin, self.pics, self.files = Agent(), None, None, None, {}, []
        self.busy = self.polling = False
        self.bottom = True
        self.css = Gtk.CssProvider()
        Gtk.StyleContext.add_provider_for_screen(Gdk.Screen.get_default(), self.css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
        self.accent = None
        self.paint("")
        self.get_style_context().add_class("helm")
        self.set_default_size(440, 640)
        self.set_icon_name("helm-chat")
        box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        self.add(box)

        bar = Gtk.Box(spacing=12)
        bar.get_style_context().add_class("bar")
        self.logo, self.asked_logo = Gtk.Image(), False
        self.logo.set_no_show_all(True)
        bar.pack_start(self.logo, False, False, 0)
        head = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=2)
        self.title = self.label("Chat with support", "title")
        self.title.set_ellipsize(Pango.EllipsizeMode.END)
        head.pack_start(self.title, False, False, 0)
        line = Gtk.Box(spacing=7)
        self.dot = Gtk.Box()
        self.dot.get_style_context().add_class("dot")
        self.dot.set_valign(Gtk.Align.CENTER)
        line.pack_start(self.dot, False, False, 0)
        self.status = self.label("Connecting…", "state")
        self.status.set_ellipsize(Pango.EllipsizeMode.END)
        line.pack_start(self.status, True, True, 0)
        head.pack_start(line, False, False, 0)
        bar.pack_start(head, True, True, 0)
        box.pack_start(bar, False, False, 0)
        lights = Gtk.DrawingArea()  # the string of lights from 1 December to 6 January, as everywhere in Helm
        d = datetime.date.today()
        if CAIRO and (d.month == 12 or (d.month == 1 and d.day <= 6)):
            lights.set_size_request(-1, 8)
            lights.connect("draw", self.lights)
            box.pack_start(lights, False, False, 0)

        self.scroll = Gtk.ScrolledWindow(hscrollbar_policy=Gtk.PolicyType.NEVER)
        self.scroll.get_style_context().add_class("log")
        self.log = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=3, margin=14)
        self.scroll.add(self.log)
        adj = self.scroll.get_vadjustment()
        adj.connect("value-changed", lambda a: setattr(self, "bottom", a.get_value() >= a.get_upper() - a.get_page_size() - 40))
        self.log.connect("size-allocate", lambda *_: GLib.idle_add(self.to_bottom))
        self.scroll.connect("size-allocate", lambda *_: GLib.idle_add(self.to_bottom))  # files waiting above the text field make it smaller
        box.pack_start(self.scroll, True, True, 0)

        foot = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6, margin_start=12, margin_end=12, margin_bottom=12)
        self.note = self.label("", "note")
        self.note.set_line_wrap(True)
        foot.pack_start(self.note, False, False, 0)
        self.chips = Gtk.FlowBox(selection_mode=Gtk.SelectionMode.NONE, max_children_per_line=2, column_spacing=6, row_spacing=6)
        self.chips.set_no_show_all(True)
        foot.pack_start(self.chips, False, False, 0)
        self.compose = Gtk.Box(spacing=2)
        self.compose.get_style_context().add_class("compose")
        self.clip = self.icon("mail-attachment-symbolic", "Attach a file", self.pick)
        self.camera = self.icon("camera-photo-symbolic", "Take a picture of the screen", self.shoot)
        self.compose.pack_start(self.clip, False, False, 0)
        self.compose.pack_start(self.camera, False, False, 0)
        self.text = Gtk.TextView(wrap_mode=Gtk.WrapMode.WORD_CHAR, accepts_tab=False, left_margin=6, right_margin=6, valign=Gtk.Align.CENTER)
        self.text.get_accessible().set_name("Write a message")
        self.buf = self.text.get_buffer()
        over = Gtk.Overlay(valign=Gtk.Align.CENTER)
        area = Gtk.ScrolledWindow(hscrollbar_policy=Gtk.PolicyType.NEVER, propagate_natural_height=True, max_content_height=110)
        area.add(self.text)
        over.add(area)
        hint = self.label("Write a message", "hint")
        hint.set_margin_start(7)
        hint.set_valign(Gtk.Align.CENTER)
        over.add_overlay(hint)
        over.set_overlay_pass_through(hint, True)
        self.buf.connect("changed", lambda b: hint.set_visible(b.get_char_count() == 0))
        self.told = 0
        self.buf.connect("changed", self.typing)
        self.compose.pack_start(over, True, True, 0)
        self.send = Gtk.Button.new_from_icon_name("go-up-symbolic", Gtk.IconSize.BUTTON)
        self.send.set_tooltip_text("Send (Enter)")
        self.send.get_accessible().set_name("Send")
        self.send.get_style_context().add_class("send")
        self.send.set_valign(Gtk.Align.END)
        self.send.set_sensitive(False)
        self.send.connect("clicked", lambda _: self.post())
        self.compose.pack_end(self.send, False, False, 0)
        foot.pack_start(self.compose, False, False, 0)
        box.pack_start(foot, False, False, 0)

        self.text.connect("key-press-event", self.key)
        self.text.connect("paste-clipboard", self.paste)
        for sig, on in (("focus-in-event", True), ("focus-out-event", False)):
            self.text.connect(sig, lambda w, e, on: (self.compose.get_style_context().add_class if on else self.compose.get_style_context().remove_class)("on"), on)
        for w in (self.scroll, self.text):
            w.drag_dest_set(Gtk.DestDefaults.ALL, [], Gdk.DragAction.COPY)
            w.drag_dest_add_uri_targets()
            w.connect("drag-data-received", self.dropped)
        self.connect("notify::is-active", lambda *_: self.is_active() and (self.set_urgency_hint(False), self.poll()))
        self.show_all()
        for w in (self.clip, self.camera):
            w.set_no_show_all(True)
            w.hide()
        self.text.grab_focus()
        self.poll()
        GLib.timeout_add(2000, lambda: self.poll() or True)

    # ---- small helpers ----

    def label(self, text, *classes):
        l = Gtk.Label(label=text, xalign=0)
        for c in classes:
            l.get_style_context().add_class(c)
        return l

    def icon(self, name, tip, do):
        b = Gtk.Button.new_from_icon_name(name, Gtk.IconSize.BUTTON)
        b.set_tooltip_text(tip)
        b.get_accessible().set_name(tip)
        b.get_style_context().add_class("flat")
        b.set_size_request(34, 34)
        b.set_valign(Gtk.Align.END)
        b.connect("clicked", lambda _: do())
        return b

    def sharp(self):
        return self.get_scale_factor() if CAIRO else 1

    def paint(self, accent):
        if accent != self.accent:
            self.accent = accent
            self.css.load_from_data((CSS % colours(accent)).encode())

    def lights(self, w, cr):
        for i in range(w.get_allocated_width() // 24 + 1):
            cr.set_source_rgb(*[((0xe5, 0x48, 0x4d), (0xf2, 0xb8, 0x4b), (0x3f, 0xb2, 0x7f), (0x5a, 0xa9, 0xf0))[i % 4][k] / 255 for k in range(3)])
            cr.arc(10 + i * 24, 3, 3, 0, 6.2832)
            cr.fill()

    def to_bottom(self):
        if self.bottom:
            a = self.scroll.get_vadjustment()
            a.set_value(a.get_upper())

    def say(self, text, calm=False):
        self.note.set_text(text)
        c = self.note.get_style_context()
        (c.add_class if calm else c.remove_class)("calm")

    def work(self, job, done, failed=None):
        """Runs job away from the window, then done(result) or failed(message) in it."""
        def run():
            try:
                r = job()
            except (OSError, ValueError) as e:
                GLib.idle_add(failed or self.say, str(e) or "That did not work")
            else:
                GLib.idle_add(done, r)
        threading.Thread(target=run, daemon=True).start()

    # ---- the conversation ----

    def poll(self):
        if self.polling:
            return
        self.polling = True
        path = "m" if self.is_active() else "m?peek=1"  # nobody has read anything while the window is in the background
        def failed(msg):
            self.polling = False
            self.online(False, msg)
        self.work(lambda: json.loads(self.agent.call(path)), self.show_chat, failed)

    def online(self, ok, text):
        self.can = ok
        self.status.set_text(text)
        c = self.dot.get_style_context()
        c.remove_class("ok"), c.remove_class("bad")
        c.add_class("ok" if ok else "bad")
        self.send.set_sensitive(ok and not self.busy)

    def show_chat(self, d):
        self.polling = False
        first, self.state = self.state is None, d
        name = d["org"] + " support" if d.get("org") else "Chat with support"
        self.set_title(name)
        self.title.set_text(name)
        self.paint(d.get("accent") or "")
        ok = d["online"] and d["enabled"]
        typing = (d.get("typer") or "Support") + " is typing…" if ok and d.get("typing") else ""
        self.online(ok, "Chat is turned off for this computer" if not d["enabled"] else typing if typing else "Connected" if ok else "Not connected right now")
        for w in (self.clip, self.camera):
            w.set_visible(d.get("maxFile", 0) > 0)
        if not self.asked_logo:
            self.asked_logo = True
            def logo(b):
                k = self.sharp()
                p = pixbuf(b, 110 * k, 30 * k)
                if p:
                    put(self.logo, p, k)
                    self.logo.show()
                    if p.get_width() == p.get_height():
                        self.set_icon(p)
            self.work(lambda: self.agent.call("logo"), logo, lambda _: None)
        msgs = d["messages"]
        admin = sum(m["from"] == "admin" for m in msgs)
        if self.admin is not None and admin > self.admin and not self.is_active():
            self.set_urgency_hint(True)
        self.admin = admin
        sig = json.dumps(msgs) + d.get("note", "") + typing + str(datetime.date.today())
        if sig == self.sig:
            return
        self.sig = sig
        for w in self.log.get_children():
            w.destroy()
        if not msgs:
            e = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=8, valign=Gtk.Align.CENTER, vexpand=True)
            t = self.label("How can we help?", "title")
            t.set_xalign(.5)
            s = self.label("Write to the person who looks after this computer. You can also send a file or a picture of your screen.", "hint")
            s.set_line_wrap(True), s.set_justify(Gtk.Justification.CENTER), s.set_max_width_chars(36), s.set_xalign(.5)
            e.pack_start(t, False, False, 0), e.pack_start(s, False, False, 0)
            self.log.pack_start(e, True, True, 0)
        if d.get("note"):
            l = self.label(d["note"], "day")
            l.set_line_wrap(True), l.set_justify(Gtk.Justification.CENTER), l.set_max_width_chars(44), l.set_xalign(.5), l.set_selectable(True), l.set_can_focus(False)
            l.set_margin_top(8), l.set_margin_bottom(8)
            self.log.pack_start(l, False, False, 0)
        day = None
        for i, m in enumerate(msgs):
            at = self.at(m)
            if at.date() != day:
                day = at.date()
                n = (datetime.date.today() - day).days
                l = self.label("Today" if n == 0 else "Yesterday" if n == 1 else at.strftime("%A, %-d %B"), "day")
                l.set_xalign(.5), l.set_margin_top(6), l.set_margin_bottom(6)
                self.log.pack_start(l, False, False, 0)
            nxt = msgs[i + 1] if i + 1 < len(msgs) else None
            last = not nxt or nxt["from"] != m["from"] or (self.at(nxt) - at).total_seconds() > 300 or self.at(nxt).date() != day
            self.log.pack_start(self.bubble(m, at, last), False, False, 0)
        if typing:
            l = self.label(typing, "typing")
            l.set_margin_start(4), l.set_margin_bottom(8)
            self.log.pack_start(l, False, False, 0)
        self.log.show_all()
        if first:
            self.bottom = True

    def at(self, m):
        t = re.sub(r"\.\d+", "", m["at"]).replace("Z", "+00:00")
        return datetime.datetime.fromisoformat(t).astimezone()

    def bubble(self, m, at, last):
        mine = m["from"] == "user"
        row = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=3, halign=Gtk.Align.END if mine else Gtk.Align.START)
        b = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6, halign=Gtk.Align.END if mine else Gtk.Align.START)
        b.get_style_context().add_class("bubble")
        b.get_style_context().add_class(m["from"])
        f = m.get("file")
        if f and f.get("image"):
            b.pack_start(self.picture(f), False, False, 0)
        elif f:
            b.pack_start(self.card(f), False, False, 0)
        if m["text"]:
            l = self.label(m["text"])
            l.set_line_wrap(True), l.set_line_wrap_mode(Pango.WrapMode.WORD_CHAR), l.set_max_width_chars(38), l.set_selectable(True), l.set_can_focus(False)
            b.pack_start(l, False, False, 0)
        row.pack_start(b, False, False, 0)
        if last:
            t = at.strftime("%H:%M")
            l = self.label(t + (" · Seen" if m.get("read") else " · Waiting" if m.get("wait") else " · Sent") if mine else "Support · " + t, "meta")
            l.set_xalign(1 if mine else 0), l.set_margin_bottom(10)
            row.pack_start(l, False, False, 0)
        return row

    def picture(self, f):
        img, z = Gtk.Image(), self.sharp()
        w, h = f.get("w") or 260, f.get("h") or 160
        k = min(1, 260 / w, 240 / h)
        img.set_size_request(max(40, int(w * k)), max(30, int(h * k)))
        if f["id"] in self.pics:
            put(img, *self.pics[f["id"]])
        else:
            def got(b):
                p = pixbuf(b, 260 * z, 240 * z)
                if p:
                    self.pics[f["id"]] = (p, z)
                    put(img, p, z)
            self.work(lambda: self.agent.call("file/" + f["id"], wait=600), got, lambda e: img.set_tooltip_text(e))
        b = Gtk.Button(relief=Gtk.ReliefStyle.NONE)
        b.get_style_context().add_class("flat")
        b.set_tooltip_text("Open " + f["name"])
        b.add(img)
        b.connect("clicked", lambda _: self.open(f))
        return b

    def card(self, f):
        b = Gtk.Button(relief=Gtk.ReliefStyle.NONE)
        b.get_style_context().add_class("flat")
        b.set_tooltip_text("Save in Downloads")
        row = Gtk.Box(spacing=10)
        ext = os.path.splitext(f["name"])[1][1:].upper()
        tag = self.label(ext if 0 < len(ext) < 5 else "FILE", "tag")
        tag.set_xalign(.5)
        row.pack_start(tag, False, False, 0)
        col = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, valign=Gtk.Align.CENTER)
        n = self.label(f["name"], "fname")
        n.set_ellipsize(Pango.EllipsizeMode.MIDDLE), n.set_max_width_chars(24)
        col.pack_start(n, False, False, 0), col.pack_start(self.label(size_text(f["size"]) + " · Save", "size"), False, False, 0)
        row.pack_start(col, True, True, 0)
        b.add(row)
        b.connect("clicked", lambda _: self.save(f))
        return b

    # ---- files that came in ----

    def open(self, f):
        def got(b):
            kind = kind_of(b)
            if not kind:
                return self.save(f)
            d = os.path.join(self.temp(), f["id"])
            os.makedirs(d, exist_ok=True)
            p = os.path.join(d, picture_name(os.path.basename(f["name"]), kind))
            with open(p, "wb") as o:
                o.write(b)
            self.show_file(p)
        self.work(lambda: self.agent.call("file/" + f["id"], wait=600), got)

    def show_file(self, p):
        try:
            Gtk.show_uri_on_window(self, GLib.filename_to_uri(p), Gdk.CURRENT_TIME)
        except GLib.Error as e:
            self.say(e.message)

    def temp(self):
        if not hasattr(self, "tmp"):
            self.tmp = tempfile.TemporaryDirectory(prefix="helm-chat-")
        return self.tmp.name

    def save(self, f):
        self.say("Fetching " + f["name"] + "…", True)
        def job():
            b = self.agent.call("file/" + f["id"], wait=600)
            d = GLib.get_user_special_dir(GLib.UserDirectory.DIRECTORY_DOWNLOAD) or os.path.expanduser("~")
            stem, ext = os.path.splitext(os.path.basename(f["name"]))
            for i in range(1, 200):
                p = os.path.join(d, stem + (" (%d)" % i if i > 1 else "") + ext)
                try:
                    with open(os.open(p, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as o:
                        o.write(b)
                    return p
                except FileExistsError:
                    continue
            raise OSError("The file could not be saved")
        def done(p):
            self.say("Saved: " + p, True)
            try:  # show it in the file manager; Helm never opens it by itself
                Gio.bus_get_sync(Gio.BusType.SESSION).call_sync("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1", "org.freedesktop.FileManager1",
                    "ShowItems", GLib.Variant("(ass)", ([GLib.filename_to_uri(p)], "")), None, Gio.DBusCallFlags.NONE, 3000, None)
            except GLib.Error:
                pass
        self.work(job, done)

    # ---- files that go out ----

    def attach(self, name, data):
        limit = (self.state or {}).get("maxFile", 0)
        if not limit:
            return
        if not data:
            return self.say(name + " is empty.")
        if len(data) > limit:
            return self.say("%s is too large (at most %d MB)." % (name, limit >> 20))
        if len(self.files) >= MAX_PENDING:
            return self.say("Up to %d files at a time." % MAX_PENDING)
        self.say("")
        self.files.append((name, data))
        self.draw_chips()

    def attach_path(self, p):
        name = os.path.basename(p)
        if os.path.isdir(p):
            return self.say(name + " is a folder. Put it in a .zip file to send it.")
        limit = (self.state or {}).get("maxFile", 0)
        def job():
            if os.path.getsize(p) > limit:
                raise OSError("%s is too large (at most %d MB)." % (name, limit >> 20))
            with open(p, "rb") as f:
                return f.read()
        self.work(job, lambda b: self.attach(name, b))

    def draw_chips(self):
        for w in self.chips.get_children():
            w.destroy()
        for f in self.files:
            c = Gtk.Box(spacing=8)
            c.get_style_context().add_class("chip")
            k = self.sharp()
            p = pixbuf(f[1], 44 * k, 44 * k) if kind_of(f[1]) else None
            im = Gtk.Image.new_from_icon_name("text-x-generic", Gtk.IconSize.DND)
            if p:  # look at the picture before sending it
                b = Gtk.Button(relief=Gtk.ReliefStyle.NONE)
                b.get_style_context().add_class("flat")
                b.set_tooltip_text("Look at it")
                put(im, p, k)
                b.add(im)
                b.connect("clicked", lambda _, f=f: self.preview(f))
                im = b
            c.pack_start(im, False, False, 0)
            col = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, valign=Gtk.Align.CENTER)
            n = self.label(f[0], "size")
            n.set_ellipsize(Pango.EllipsizeMode.MIDDLE), n.set_max_width_chars(14)
            col.pack_start(n, False, False, 0), col.pack_start(self.label(size_text(len(f[1])), "size"), False, False, 0)
            c.pack_start(col, True, True, 0)
            x = self.icon("window-close-symbolic", "Do not send this", lambda f=f: (self.files.remove(f), self.draw_chips()) if not self.busy else None)
            x.set_size_request(24, 24), x.set_valign(Gtk.Align.START)
            c.pack_end(x, False, False, 0)
            c.show_all()
            self.chips.add(c)
        for ch in self.chips.get_children():
            ch.show()
            ch.set_can_focus(False)
        self.chips.set_visible(bool(self.files))

    def preview(self, f):
        p = os.path.join(self.temp(), "Preview " + picture_name(os.path.basename(f[0]), kind_of(f[1])))
        with open(p, "wb") as o:
            o.write(f[1])
        self.show_file(p)

    def pick(self):
        d = Gtk.FileChooserNative.new("Send a file to support", self, Gtk.FileChooserAction.OPEN, None, None)
        d.set_select_multiple(True)
        if d.run() == Gtk.ResponseType.ACCEPT:
            for p in d.get_filenames():
                self.attach_path(p)
        d.destroy()
        self.text.grab_focus()

    def dropped(self, w, ctx, x, y, data, info, time):
        for u in data.get_uris() or []:
            try:
                self.attach_path(GLib.filename_from_uri(u)[0])
            except GLib.Error:
                pass
        w.stop_emission_by_name("drag-data-received")

    def paste(self, w):
        cb = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
        if cb.wait_is_text_available() and not cb.wait_is_uris_available():
            return
        uris = cb.wait_for_uris() if cb.wait_is_uris_available() else None
        if uris:
            for u in uris:
                if u.startswith("file:"):
                    self.attach_path(GLib.filename_from_uri(u)[0])
        elif cb.wait_is_image_available():
            p = cb.wait_for_image()
            if p:
                self.attach("Pasted picture.png", p.save_to_bufferv("png", [], [])[1])
        else:
            return
        w.stop_emission_by_name("paste-clipboard")

    def shoot(self):
        """A picture of the screen: through the desktop's own dialog where there is one (always so on Wayland)."""
        name = "Screen " + datetime.datetime.now().strftime("%Y-%m-%d %H.%M.%S") + ".png"
        def back():
            self.show()
            self.present()
            self.text.grab_focus()
        def plain():
            try:
                r = Gdk.get_default_root_window()
                p = Gdk.pixbuf_get_from_window(r, 0, 0, r.get_width(), r.get_height()) if "X11" in type(Gdk.Display.get_default()).__name__ else None
            finally:
                back()
            if p:
                self.attach(name, p.save_to_bufferv("png", [], [])[1])
            else:
                self.say("This desktop did not allow a picture of the screen.")
            return False
        def portal():
            try:
                bus = Gio.bus_get_sync(Gio.BusType.SESSION)
                token = "helm%d" % (GLib.get_monotonic_time() % 10**9)
                path = "/org/freedesktop/portal/desktop/request/%s/%s" % (bus.get_unique_name()[1:].replace(".", "_"), token)
                sub = []
                def answer(_b, _s, _p, _i, _n, args):
                    bus.signal_unsubscribe(sub[0])
                    back()
                    code, res = args.unpack()
                    if code == 0 and res.get("uri"):
                        p = GLib.filename_from_uri(res["uri"])[0]
                        with open(p, "rb") as f:
                            self.attach(name, f.read())
                    elif code != 1:  # 1: the person cancelled
                        self.say("This desktop did not allow a picture of the screen.")
                sub.append(bus.signal_subscribe("org.freedesktop.portal.Desktop", "org.freedesktop.portal.Request", "Response", path, None, Gio.DBusSignalFlags.NONE, answer))
                try:
                    bus.call_sync("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop", "org.freedesktop.portal.Screenshot", "Screenshot",
                        GLib.Variant("(sa{sv})", ("", {"handle_token": GLib.Variant("s", token), "interactive": GLib.Variant("b", True)})), None, Gio.DBusCallFlags.NONE, 5000, None)
                except GLib.Error:
                    bus.signal_unsubscribe(sub[0])
                    raise
            except GLib.Error:
                return plain()
            return False
        self.hide()  # step aside, and give the desktop a moment to redraw
        GLib.timeout_add(400, portal)

    # ---- sending ----

    def key(self, w, e):
        if e.keyval in (Gdk.KEY_Return, Gdk.KEY_KP_Enter) and not e.state & Gdk.ModifierType.SHIFT_MASK:
            if w.im_context_filter_keypress(e):
                return True
            self.post()
            return True
        if e.keyval in (Gdk.KEY_Page_Up, Gdk.KEY_Page_Down):
            a = self.scroll.get_vadjustment()
            a.set_value(a.get_value() + a.get_page_size() * (.8 if e.keyval == Gdk.KEY_Page_Down else -.8))
            return True
        return False

    def typing(self, b):
        """Lets support see that somebody is writing, every 3 seconds at most."""
        now = GLib.get_monotonic_time()
        if b.get_char_count() and now - self.told > 3000000:
            self.told = now
            self.work(lambda: self.agent.call("typing", b""), lambda _: None, lambda _: None)

    def post(self):
        text = self.buf.get_text(self.buf.get_start_iter(), self.buf.get_end_iter(), False).strip()[:2000]
        files = list(self.files)
        if self.busy or not (text or files):
            return
        if not getattr(self, "can", False):
            return self.say("This computer is not connected right now, so nothing can be sent.")
        self.busy = True
        self.text.set_editable(False)
        self.send.set_sensitive(False)
        self.say("Sending…", True)
        def job():
            for i, f in enumerate(files):
                q = urllib.parse.urlencode({"name": f[0], "text": text if i == len(files) - 1 else ""})
                self.agent.call("file?" + q, f[1], wait=660)
                GLib.idle_add(lambda f=f: (f in self.files and self.files.remove(f), self.draw_chips()) and False)
            if not files:
                self.agent.call("send", json.dumps({"text": text}).encode(), "application/json")
        def end(msg):
            self.busy = False
            self.text.set_editable(True)
            self.say(msg)
            self.send.set_sensitive(True)
            self.text.grab_focus()
        def done(_):
            self.buf.set_text("")
            self.bottom = True
            end("")
            self.poll()
        self.work(job, done, end)


class App(Gtk.Application):
    def __init__(self):
        super().__init__(application_id="com.helm.chat")  # a second start only brings the first window to the front
        GLib.set_prgname("helm-chat")

    def do_activate(self):
        w = self.get_active_window()
        if not w:
            w = Window(self)
            if os.environ.get("HELM_CHAT_QUIET"):  # a message opened it: leave the keyboard with what the person is doing
                w.set_focus_on_map(False)
                return w.show()
        w.show()
        w.present()


if __name__ == "__main__":
    app = App()
    if "--test" not in sys.argv:
        sys.exit(app.run([]))
