// The chat window of the Helm menu-bar app. It talks only to the Helm agent on this Mac (a loopback address with a secret
// path, both read from the agent's status file); the agent passes messages, pictures and files on to the portal.
// Compiled together with HelmMenu.swift.
import Cocoa

// What the agent writes to its status file.
struct Status: Decodable {
    var state: String?
    var control: String?
    var chatToken: String?
    var org: String?
    var computer: String?
    var version: String?
    var allowSupport: Bool?
    var chatUnread: Int?
    var chatSeq: Int?
    var supportText: String?
}

struct ChatFile: Decodable, Equatable {
    var id: String
    var name: String
    var size: Int64
    var image: String?
    var w: Int?
    var h: Int?
}

struct ChatMessage: Decodable, Equatable {
    var id: String
    var from: String
    var text: String
    var at: String
    var read: Bool?
    var wait: Bool?
    var file: ChatFile?
    var mine: Bool { from == "user" }
}

struct ChatState: Decodable {
    var messages: [ChatMessage]
    var typing: Bool?
    var typer: String?
    var online: Bool
    var enabled: Bool
    var org: String?
    var accent: String?
    var maxFile: Int64?
    var note: String?
}

struct ChatError: LocalizedError {
    let text: String
    var errorDescription: String? { text }
}

func helmStatusPath() -> String {
    (ProcessInfo.processInfo.environment["HELM_PUBLIC_DIR"] ?? "/Library/Application Support/Helm/public") + "/status.json"
}

// The Christmas look: 1 December to 6 January, the same dates as the agent (festive.go) and the console.
func helmFestive() -> Bool {
    let c = Calendar(identifier: .gregorian).dateComponents([.month, .day], from: Date())
    return c.month == 12 || (c.month == 1 && (c.day ?? 31) <= 6)
}

// MARK: - The agent on this Mac

final class ChatAgent {
    private let http: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.connectionProxyDictionary = [:] // the agent is on this Mac: never through a proxy
        c.urlCache = nil
        c.timeoutIntervalForResource = 700
        return URLSession(configuration: c)
    }()

    // The address changes when the agent restarts, so it is read every time.
    private func base() -> String? {
        guard let d = FileManager.default.contents(atPath: helmStatusPath()),
              let s = try? JSONDecoder().decode(Status.self, from: d),
              let c = s.control, let t = s.chatToken, !c.isEmpty, !t.isEmpty else { return nil }
        return "http://\(c)/chat/\(t)/"
    }

    // The answer arrives on the main thread.
    func call(_ path: String, body: Data? = nil, type: String = "application/octet-stream", wait: TimeInterval = 10, done: @escaping (Result<Data, ChatError>) -> Void) {
        guard let b = base(), let u = URL(string: b + path) else {
            DispatchQueue.main.async { done(.failure(ChatError(text: "The Helm agent is not ready yet"))) }
            return
        }
        var r = URLRequest(url: u, timeoutInterval: wait)
        if let body = body {
            r.httpMethod = "POST"
            r.httpBody = body
            r.setValue("1", forHTTPHeaderField: "X-Helm-Chat")
            r.setValue(type, forHTTPHeaderField: "Content-Type")
        }
        http.dataTask(with: r) { data, resp, err in
            let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
            let out: Result<Data, ChatError>
            if err != nil {
                out = .failure(ChatError(text: "The Helm agent on this Mac does not answer"))
            } else if (200..<300).contains(code) {
                out = .success(data ?? Data())
            } else {
                let t = String(decoding: (data ?? Data()).prefix(300), as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
                out = .failure(ChatError(text: t.isEmpty ? "That did not work" : t.prefix(1).uppercased() + t.dropFirst()))
            }
            DispatchQueue.main.async { done(out) }
        }.resume()
    }
}

// MARK: - Colours and small helpers

struct ChatTheme {
    var bg, bar, panel, line, text, muted, accent, ink, mine, hover, ok, bad: NSColor

    static func hex(_ s: String) -> NSColor? {
        guard s.count == 7, s.hasPrefix("#"), let v = UInt32(s.dropFirst(), radix: 16) else { return nil }
        return NSColor(srgbRed: CGFloat(v >> 16 & 255) / 255, green: CGFloat(v >> 8 & 255) / 255, blue: CGFloat(v & 255) / 255, alpha: 1)
    }

    // The console's colours, with the organisation's own accent when there is one.
    init(dark: Bool, accent own: String) {
        func c(_ d: String, _ l: String) -> NSColor { ChatTheme.hex(dark ? d : l) ?? .gray }
        bg = c("#0b1b2b", "#f3f6fa"); bar = c("#0d2033", "#ffffff"); panel = c("#12263a", "#ffffff"); line = c("#1f3650", "#dbe3ec")
        text = c("#eaf0f6", "#0b1b2b"); muted = c("#8da2b8", "#5b6d80"); accent = c("#e3b04b", "#8a6200"); ink = c("#1a1204", "#ffffff")
        mine = c("#3a2f12", "#f5e8c8"); hover = c("#1a3350", "#e9eef4"); ok = c("#4cc38a", "#1b8348"); bad = c("#ff7b7b", "#b93228")
        if let a = ChatTheme.hex(own) {
            accent = a
            let light = 0.299 * a.redComponent + 0.587 * a.greenComponent + 0.114 * a.blueComponent > 150.0 / 255
            ink = ChatTheme.hex(light ? "#10181a" : "#ffffff") ?? .white
            mine = panel.blended(withFraction: 0.22, of: a) ?? panel
        }
    }
}

func chatSize(_ n: Int64) -> String {
    if n >= 1 << 20 { return String(format: "%.1f MB", Double(n) / 1_048_576) }
    return n >= 1024 ? "\(Int((Double(n) / 1024).rounded())) KB" : "\(n) bytes"
}

// What the first bytes say, not the name.
func chatPictureKind(_ d: Data) -> String {
    let b = [UInt8](d.prefix(12))
    if b.starts(with: [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]) { return "png" }
    if b.starts(with: [0xff, 0xd8, 0xff]) { return "jpg" }
    if b.starts(with: Array("GIF87a".utf8)) || b.starts(with: Array("GIF89a".utf8)) { return "gif" }
    if b.count == 12, b.starts(with: Array("RIFF".utf8)), Array(b[8...]) == Array("WEBP".utf8) { return "webp" }
    return ""
}

// The ending always says picture, so that opening it can never start a program.
func chatPictureName(_ name: String, _ kind: String) -> String {
    let stem = ((name as NSString).lastPathComponent as NSString).deletingPathExtension
    return (stem.isEmpty || stem.hasPrefix(".") ? "picture" : stem) + "." + kind
}

// A picture made small enough for the box, decoded at that size so that a huge one costs no memory.
func chatThumbnail(_ d: Data, _ box: NSSize) -> NSImage? {
    guard !chatPictureKind(d).isEmpty, let src = CGImageSourceCreateWithData(d as CFData, nil),
          let p = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any],
          let w = p[kCGImagePropertyPixelWidth] as? Int, let h = p[kCGImagePropertyPixelHeight] as? Int, w > 0, h > 0, w * h <= 80_000_000 else { return nil }
    let o: [CFString: Any] = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true,
                              kCGImageSourceThumbnailMaxPixelSize: Int(max(box.width, box.height) * 2)]
    guard let im = CGImageSourceCreateThumbnailAtIndex(src, 0, o as CFDictionary) else { return nil }
    let k = min(1, box.width / CGFloat(im.width), box.height / CGFloat(im.height))
    return NSImage(cgImage: im, size: NSSize(width: max(1, CGFloat(im.width) * k), height: max(1, CGFloat(im.height) * k)))
}

let chatDates = ISO8601DateFormatter()

func chatDate(_ s: String) -> Date { // Go writes up to nine decimals; whole seconds are enough here
    chatDates.date(from: s.replacingOccurrences(of: "\\.[0-9]+", with: "", options: .regularExpression)) ?? Date()
}

func chatSymbol(_ name: String, _ size: CGFloat, _ what: String) -> NSImage? {
    let i = NSImage(systemSymbolName: name, accessibilityDescription: what)?.withSymbolConfiguration(.init(pointSize: size, weight: .medium))
    i?.isTemplate = true
    return i
}

// MARK: - Views

class FlippedView: NSView {
    override var isFlipped: Bool { true }
}

// A box with its own radius for each corner (top left, top right, bottom right, bottom left).
class BoxView: FlippedView {
    var fill = NSColor.clear { didSet { needsDisplay = true } }
    var edge: NSColor? { didSet { needsDisplay = true } }
    var radii: [CGFloat] = [14, 14, 14, 14]

    override func draw(_ dirty: NSRect) {
        let r = edge == nil ? bounds : bounds.insetBy(dx: 0.5, dy: 0.5)
        guard r.width > 1, r.height > 1 else { return }
        let q = radii.map { min($0, r.width / 2, r.height / 2) }
        let p = CGMutablePath()
        p.move(to: CGPoint(x: r.minX + q[0], y: r.minY))
        p.addArc(tangent1End: CGPoint(x: r.maxX, y: r.minY), tangent2End: CGPoint(x: r.maxX, y: r.maxY), radius: q[1])
        p.addArc(tangent1End: CGPoint(x: r.maxX, y: r.maxY), tangent2End: CGPoint(x: r.minX, y: r.maxY), radius: q[2])
        p.addArc(tangent1End: CGPoint(x: r.minX, y: r.maxY), tangent2End: CGPoint(x: r.minX, y: r.minY), radius: q[3])
        p.addArc(tangent1End: CGPoint(x: r.minX, y: r.minY), tangent2End: CGPoint(x: r.maxX, y: r.minY), radius: q[0])
        p.closeSubpath()
        guard let g = NSGraphicsContext.current?.cgContext else { return }
        g.addPath(p); g.setFillColor(fill.cgColor); g.fillPath()
        if let e = edge { g.addPath(p); g.setStrokeColor(e.cgColor); g.setLineWidth(1); g.strokePath() }
    }
}

// The string of lights below the title bar in the Christmas weeks.
final class LightsView: NSView {
    override func draw(_ dirty: NSRect) {
        let c = ["#e5484d", "#f2b84b", "#3fb27f", "#5aa9f0"].compactMap(ChatTheme.hex)
        for i in 0...Int(bounds.width / 24) {
            c[i % c.count].setFill()
            NSBezierPath(ovalIn: NSRect(x: 7 + CGFloat(i) * 24, y: 1, width: 6, height: 6)).fill()
        }
    }
}

// A button that is only its picture or its contents, with a hint and a hand pointer.
final class PlainButton: NSButton {
    var does: () -> Void = {}
    var disc: NSColor? { didSet { needsDisplay = true } }

    convenience init(_ image: NSImage?, _ hint: String, _ size: NSSize, does: @escaping () -> Void) {
        self.init(frame: NSRect(origin: .zero, size: size))
        self.image = image
        self.does = does
        title = ""
        isBordered = false
        imagePosition = .imageOnly
        imageScaling = .scaleProportionallyDown
        setButtonType(.momentaryChange)
        toolTip = hint
        setAccessibilityLabel(hint)
        target = self
        action = #selector(go)
        translatesAutoresizingMaskIntoConstraints = false
        widthAnchor.constraint(equalToConstant: size.width).isActive = true
        heightAnchor.constraint(equalToConstant: size.height).isActive = true
    }

    @objc private func go() { does() }

    override func draw(_ dirty: NSRect) {
        if let d = disc {
            d.setFill()
            let n = min(bounds.width, bounds.height)
            NSBezierPath(ovalIn: NSRect(x: bounds.midX - n / 2, y: bounds.midY - n / 2, width: n, height: n)).fill()
        }
        super.draw(dirty)
    }

    override func resetCursorRects() {
        if isEnabled { addCursorRect(bounds, cursor: .pointingHand) }
    }
}

// The field for the message: it grows with the text, sends on Return, and takes pasted pictures and files.
final class ComposeText: NSTextView {
    var hint = ""
    var hintColour = NSColor.gray
    var onSend: () -> Void = {}
    var onPaste: (NSPasteboard) -> Bool = { _ in false }
    var onFocus: (Bool) -> Void = { _ in }

    // Files dropped on the text go to the window as attachments, not into the text as a path.
    override var acceptableDragTypes: [NSPasteboard.PasteboardType] { [.string] }

    override func draw(_ dirty: NSRect) {
        super.draw(dirty)
        if string.isEmpty && !hasMarkedText() {
            (hint as NSString).draw(at: NSPoint(x: textContainerInset.width + (textContainer?.lineFragmentPadding ?? 0), y: textContainerInset.height),
                                    withAttributes: [.font: font ?? NSFont.systemFont(ofSize: 14), .foregroundColor: hintColour])
        }
    }

    // doCommandBy comes after the input method, so Return in the middle of a Japanese word does not send.
    override func doCommand(by s: Selector) {
        if s == #selector(insertNewline(_:)) {
            if NSApp.currentEvent?.modifierFlags.contains(.shift) == true { insertNewlineIgnoringFieldEditor(nil) } else { onSend() }
            return
        }
        super.doCommand(by: s)
    }

    override func validateUserInterfaceItem(_ i: NSValidatedUserInterfaceItem) -> Bool {
        if i.action == #selector(paste(_:)) { return isEditable } // also when the clipboard holds a picture
        return super.validateUserInterfaceItem(i)
    }

    override func paste(_ sender: Any?) {
        if !onPaste(.general) { pasteAsPlainText(sender) }
    }

    override func becomeFirstResponder() -> Bool { onFocus(true); return super.becomeFirstResponder() }
    override func resignFirstResponder() -> Bool { onFocus(false); return super.resignFirstResponder() }
}

// The whole content of the window: files can be dropped anywhere on it, and it repaints when the Mac changes to light or dark.
final class ChatRoot: BoxView {
    var onDrop: ([URL]) -> Void = { _ in }
    var onLook: () -> Void = {}

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        onLook()
    }

    private func urls(_ i: NSDraggingInfo) -> [URL] {
        i.draggingPasteboard.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL] ?? []
    }
    override func draggingEntered(_ i: NSDraggingInfo) -> NSDragOperation { urls(i).isEmpty ? [] : .copy }
    override func performDragOperation(_ i: NSDraggingInfo) -> Bool {
        let u = urls(i)
        if !u.isEmpty { onDrop(u) }
        return !u.isEmpty
    }
}

// MARK: - The window

final class ChatWindow: NSObject, NSWindowDelegate, NSTextViewDelegate {
    private struct Outgoing { let id = UUID(); let name: String; let data: Data }
    private static let maxPending = 5
    static let temp = FileManager.default.temporaryDirectory.appendingPathComponent("helm-chat", isDirectory: true)

    let window: NSWindow
    var onClose: () -> Void = {}
    private let agent = ChatAgent()
    private var theme = ChatTheme(dark: true, accent: "")
    private var accent = ""
    private var state: ChatState?
    private var shown: (messages: [ChatMessage], day: String, note: String, typing: String)?
    private var pictures: [String: NSImage] = [:]
    private var fetching: Set<String> = []
    private var files: [Outgoing] = []
    private var timer: Timer?
    private var polling = false
    private var busy = false
    private var logoAsked = false
    private var noteCalm = false
    private var told = Date.distantPast
    private var atEnd = true // the newest message is in view, and stays there when the room for the messages changes

    private let root = ChatRoot()
    private let bar = NSView()
    private let barLine = NSView()
    private let lights = LightsView()
    private let logo = NSImageView()
    private let name = NSTextField(labelWithString: "Chat with support")
    private let dot = BoxView()
    private let status = NSTextField(labelWithString: "Connecting…")
    private let scroll = NSScrollView()
    private let log = FlippedView()
    private let empty = NSStackView()
    private let chips = NSStackView()
    private let note = NSTextField(wrappingLabelWithString: "")
    private let compose = BoxView()
    private let field = NSScrollView()
    private let text = ComposeText(frame: NSRect(x: 0, y: 0, width: 200, height: 22))
    private var fieldHeight: NSLayoutConstraint!
    private var clip: PlainButton!
    private var camera: PlainButton!
    private var send: PlainButton!

    override init() {
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 440, height: 640), styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
        super.init()
        try? FileManager.default.removeItem(at: ChatWindow.temp) // pictures opened last time
        window.title = "Chat with support"
        window.titleVisibility = .hidden
        window.titlebarAppearsTransparent = true
        window.isReleasedWhenClosed = false
        window.minSize = NSSize(width: 360, height: 420)
        window.delegate = self
        window.tabbingMode = .disallowed
        build()
        scroll.contentView.postsFrameChangedNotifications = true
        NotificationCenter.default.addObserver(self, selector: #selector(roomChanged), name: NSView.frameDidChangeNotification, object: scroll.contentView)
        NotificationCenter.default.addObserver(self, selector: #selector(scrolled), name: NSScrollView.didLiveScrollNotification, object: scroll)
        window.center()
        window.setFrameAutosaveName("HelmChat")
        paint()
        root.onLook = { [weak self] in self?.paint() } // from here on: macOS already calls it while the window is being built
    }

    // MARK: Building

    private func build() {
        root.radii = [0, 0, 0, 0]
        root.registerForDraggedTypes([.fileURL])
        root.onDrop = { [weak self] in self?.add($0) }
        window.contentView = root

        name.font = .systemFont(ofSize: 15, weight: .semibold)
        name.lineBreakMode = .byTruncatingTail
        name.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        status.font = .systemFont(ofSize: 12)
        status.lineBreakMode = .byTruncatingTail
        status.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        dot.radii = [4, 4, 4, 4]
        logo.imageScaling = .scaleProportionallyUpOrDown
        logo.isHidden = true
        barLine.wantsLayer = true
        bar.wantsLayer = true

        let line = NSStackView(views: [dot, status])
        line.spacing = 6
        let titles = NSStackView(views: [name, line])
        titles.orientation = .vertical
        titles.alignment = .leading
        titles.spacing = 2
        let head = NSStackView(views: [logo, titles])
        head.spacing = 11
        clip = PlainButton(chatSymbol("paperclip", 16, "Attach a file"), "Attach a file", NSSize(width: 32, height: 32)) { [weak self] in self?.pick() }
        camera = PlainButton(chatSymbol("camera", 15, "Send a picture of my screen"), "Send a picture of my screen", NSSize(width: 32, height: 32)) { [weak self] in self?.shoot() }
        send = PlainButton(chatSymbol("arrow.up", 16, "Send"), "Send", NSSize(width: 34, height: 34)) { [weak self] in self?.post() }

        log.translatesAutoresizingMaskIntoConstraints = false
        scroll.documentView = log
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.scrollerStyle = .overlay
        scroll.automaticallyAdjustsContentInsets = false

        let ask = NSTextField(labelWithString: "How can we help?")
        ask.font = .systemFont(ofSize: 17, weight: .semibold)
        let more = NSTextField(wrappingLabelWithString: "Write to the person who looks after this Mac. You can also send a file or a picture of your screen.")
        more.font = .systemFont(ofSize: 13)
        more.alignment = .center
        more.isSelectable = false
        more.preferredMaxLayoutWidth = 270
        empty.orientation = .vertical
        empty.spacing = 8
        empty.addArrangedSubview(ask)
        empty.addArrangedSubview(more)
        empty.isHidden = true

        chips.spacing = 8
        chips.orientation = .vertical
        chips.alignment = .leading
        chips.isHidden = true
        note.font = .systemFont(ofSize: 12)
        note.isSelectable = false
        note.isHidden = true

        text.minSize = NSSize(width: 0, height: 22)
        text.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        text.isVerticallyResizable = true
        text.isHorizontallyResizable = false
        text.autoresizingMask = [.width]
        text.textContainer?.widthTracksTextView = true
        text.textContainerInset = NSSize(width: 0, height: 3)
        text.isRichText = false
        text.importsGraphics = false
        text.allowsUndo = true
        text.drawsBackground = false
        text.font = .systemFont(ofSize: 14)
        text.hint = "Write a message"
        text.setAccessibilityLabel("Write a message")
        text.isAutomaticQuoteSubstitutionEnabled = false // keeps file names and error codes as they were typed
        text.isAutomaticDashSubstitutionEnabled = false
        text.delegate = self
        text.onSend = { [weak self] in self?.post() }
        text.onPaste = { [weak self] in self?.paste($0) ?? false }
        text.onFocus = { [weak self] on in
            guard let s = self else { return }
            s.compose.edge = on ? s.theme.accent : s.theme.line
        }
        field.documentView = text
        field.drawsBackground = false
        field.hasVerticalScroller = false
        fieldHeight = field.heightAnchor.constraint(equalToConstant: 23)

        let below = NSStackView(views: [chips, note, compose])
        below.orientation = .vertical
        below.alignment = .leading
        below.spacing = 8

        for v in [logo, dot, bar, barLine, lights, head, scroll, empty, below, compose, field, note, chips] as [NSView] { v.translatesAutoresizingMaskIntoConstraints = false }
        for v in [scroll, empty, bar, barLine, lights, head, below] as [NSView] { root.addSubview(v) }
        for v in [clip, camera, field, send] as [NSView] { compose.addSubview(v) }
        lights.isHidden = !helmFestive()

        let g = root
        NSLayoutConstraint.activate([
            dot.widthAnchor.constraint(equalToConstant: 8), dot.heightAnchor.constraint(equalToConstant: 8),
            logo.heightAnchor.constraint(equalToConstant: 32), logo.widthAnchor.constraint(lessThanOrEqualToConstant: 110),
            bar.topAnchor.constraint(equalTo: g.topAnchor), bar.leadingAnchor.constraint(equalTo: g.leadingAnchor), bar.trailingAnchor.constraint(equalTo: g.trailingAnchor),
            head.topAnchor.constraint(equalTo: g.topAnchor, constant: 34), // below the red, yellow and green buttons
            head.leadingAnchor.constraint(equalTo: g.leadingAnchor, constant: 16), head.trailingAnchor.constraint(lessThanOrEqualTo: g.trailingAnchor, constant: -16),
            bar.bottomAnchor.constraint(equalTo: head.bottomAnchor, constant: 11),
            barLine.topAnchor.constraint(equalTo: bar.bottomAnchor), barLine.leadingAnchor.constraint(equalTo: g.leadingAnchor),
            barLine.trailingAnchor.constraint(equalTo: g.trailingAnchor), barLine.heightAnchor.constraint(equalToConstant: 1),
            lights.topAnchor.constraint(equalTo: barLine.bottomAnchor), lights.leadingAnchor.constraint(equalTo: g.leadingAnchor),
            lights.trailingAnchor.constraint(equalTo: g.trailingAnchor), lights.heightAnchor.constraint(equalToConstant: lights.isHidden ? 0 : 8),
            scroll.topAnchor.constraint(equalTo: lights.bottomAnchor), scroll.leadingAnchor.constraint(equalTo: g.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: g.trailingAnchor), scroll.bottomAnchor.constraint(equalTo: below.topAnchor, constant: -8),
            log.topAnchor.constraint(equalTo: scroll.contentView.topAnchor), log.leadingAnchor.constraint(equalTo: scroll.contentView.leadingAnchor),
            log.widthAnchor.constraint(equalTo: scroll.contentView.widthAnchor),
            empty.centerXAnchor.constraint(equalTo: scroll.centerXAnchor), empty.centerYAnchor.constraint(equalTo: scroll.centerYAnchor),
            below.leadingAnchor.constraint(equalTo: g.leadingAnchor, constant: 12), below.trailingAnchor.constraint(equalTo: g.trailingAnchor, constant: -12),
            below.bottomAnchor.constraint(equalTo: g.bottomAnchor, constant: -12),
            compose.widthAnchor.constraint(equalTo: below.widthAnchor), chips.widthAnchor.constraint(lessThanOrEqualTo: below.widthAnchor),
            note.widthAnchor.constraint(lessThanOrEqualTo: below.widthAnchor),
            clip.leadingAnchor.constraint(equalTo: compose.leadingAnchor, constant: 7), clip.bottomAnchor.constraint(equalTo: compose.bottomAnchor, constant: -7),
            camera.leadingAnchor.constraint(equalTo: clip.trailingAnchor, constant: 1), camera.bottomAnchor.constraint(equalTo: clip.bottomAnchor),
            field.leadingAnchor.constraint(equalTo: camera.trailingAnchor, constant: 6), field.trailingAnchor.constraint(equalTo: send.leadingAnchor, constant: -8),
            field.topAnchor.constraint(equalTo: compose.topAnchor, constant: 11), field.bottomAnchor.constraint(equalTo: compose.bottomAnchor, constant: -11),
            fieldHeight,
            send.trailingAnchor.constraint(equalTo: compose.trailingAnchor, constant: -6), send.bottomAnchor.constraint(equalTo: compose.bottomAnchor, constant: -6),
        ])
    }

    private func paint() {
        theme = ChatTheme(dark: root.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua, accent: accent)
        window.backgroundColor = theme.bar
        root.fill = theme.bg
        bar.layer?.backgroundColor = theme.bar.cgColor
        barLine.layer?.backgroundColor = theme.line.cgColor
        name.textColor = theme.text
        status.textColor = theme.muted
        for (i, v) in empty.arrangedSubviews.enumerated() { (v as? NSTextField)?.textColor = i == 0 ? theme.text : theme.muted }
        compose.fill = theme.panel
        compose.edge = window.firstResponder === text ? theme.accent : theme.line
        text.textColor = theme.text
        text.insertionPointColor = theme.accent
        text.hintColour = theme.muted
        clip.contentTintColor = theme.muted
        camera.contentTintColor = theme.muted
        note.textColor = noteCalm ? theme.muted : theme.bad
        connection()
        drawChips()
        shown = nil
        draw()
    }

    // MARK: Showing and hiding

    // front: the person asked for it. Otherwise a message came in, and the window must not take the keyboard away.
    func show(front: Bool) {
        if window.isMiniaturized && front { window.deminiaturize(nil) }
        if front {
            NSApp.activate(ignoringOtherApps: true)
            window.makeKeyAndOrderFront(nil)
            window.makeFirstResponder(text)
        } else {
            if !window.isVisible && !window.isMiniaturized { window.orderFrontRegardless() }
            NSApp.requestUserAttention(.informationalRequest)
        }
        if timer == nil {
            let t = Timer(timeInterval: 2, repeats: true) { [weak self] _ in self?.poll() }
            RunLoop.main.add(t, forMode: .common)
            timer = t
        }
        poll()
    }

    func windowDidBecomeKey(_ n: Notification) { poll() }

    func windowWillClose(_ n: Notification) {
        timer?.invalidate()
        timer = nil
        onClose()
    }

    // MARK: The conversation

    private func poll() {
        if polling { return }
        polling = true
        let reading = window.isKeyWindow && window.isVisible // nobody has read anything while the window is in the background
        agent.call(reading ? "m" : "m?peek=1") { [weak self] r in
            guard let s = self else { return }
            s.polling = false
            switch r {
            case .failure(let e):
                s.state?.online = false
                s.connection(e.text)
            case .success(let d):
                guard let st = try? JSONDecoder().decode(ChatState.self, from: d) else { s.connection("The Helm agent gave an answer this window does not understand"); return }
                s.state = st
                if (st.accent ?? "") != s.accent { s.accent = st.accent ?? ""; s.paint() }
                s.connection()
                s.draw()
            }
        }
        if !logoAsked {
            logoAsked = true
            agent.call("logo") { [weak self] r in
                guard let s = self else { return }
                guard case .success(let d) = r, let im = chatThumbnail(d, NSSize(width: 110, height: 32)) else { s.logoAsked = false; return }
                s.logo.image = im
                s.logo.isHidden = false
                if im.size.width == im.size.height, let big = NSImage(data: d) { NSApp.applicationIconImage = big } // for the Dock
            }
        }
    }

    private var canSend: Bool { state?.online == true && state?.enabled == true }

    private func connection(_ problem: String? = nil) {
        let org = state?.org ?? ""
        name.stringValue = org.isEmpty ? "Chat with support" : org + " support"
        window.title = name.stringValue
        status.stringValue = problem ?? (state == nil ? "Connecting…" : state?.enabled == false ? "Chat is turned off for this Mac" : canSend ? (typing.isEmpty ? "Connected" : typing) : "Not connected right now")
        dot.fill = state == nil && problem == nil ? theme.muted : canSend ? theme.ok : theme.bad
        let f = (state?.maxFile ?? 0) == 0
        clip.isHidden = f
        camera.isHidden = f
        send.isEnabled = canSend && !busy
        send.disc = send.isEnabled ? theme.accent : theme.hover
        send.contentTintColor = send.isEnabled ? theme.ink : theme.muted
        window.invalidateCursorRects(for: send)
    }

    /// Who is writing, or nothing.
    private var typing: String {
        guard canSend, state?.typing == true else { return "" }
        let who = state?.typer ?? ""
        return (who.isEmpty ? "Support" : who) + " is typing…"
    }

    private func draw() {
        guard let msgs = state?.messages else { return }
        let f = DateFormatter()
        f.dateStyle = .short
        let today = f.string(from: Date())
        let note = state?.note ?? "", typing = self.typing
        if let s = shown, s.messages == msgs, s.day == today, s.note == note, s.typing == typing { return }
        // Someone who scrolled up to read stays there, unless they have just written something themselves.
        let end = shown == nil || atEnd || (msgs.last?.mine == true && msgs.last != shown?.messages.last)
        shown = (msgs, today, note, typing)
        empty.isHidden = !msgs.isEmpty
        log.subviews.forEach { $0.removeFromSuperview() }
        var above = log.topAnchor, gap: CGFloat = 12, day = "", made: [NSLayoutConstraint] = []
        func place(_ v: NSView, _ side: NSLayoutConstraint.Attribute) {
            v.translatesAutoresizingMaskIntoConstraints = false
            log.addSubview(v)
            made.append(v.topAnchor.constraint(equalTo: above, constant: gap))
            switch side {
            case .leading: made.append(v.leadingAnchor.constraint(equalTo: log.leadingAnchor, constant: 14))
            case .trailing: made.append(v.trailingAnchor.constraint(equalTo: log.trailingAnchor, constant: -14))
            default: made.append(v.centerXAnchor.constraint(equalTo: log.centerXAnchor))
            }
            above = v.bottomAnchor
        }
        func small(_ s: String) -> NSTextField {
            let l = NSTextField(labelWithString: s)
            l.font = .systemFont(ofSize: 11)
            l.textColor = theme.muted
            return l
        }
        let clock = DateFormatter()
        clock.timeStyle = .short
        clock.dateStyle = .none
        if !note.isEmpty { // about the encryption
            let l = NSTextField(wrappingLabelWithString: note)
            l.font = .systemFont(ofSize: 11)
            l.textColor = theme.muted
            l.alignment = .center
            l.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
            place(l, .centerX)
            made.append(l.widthAnchor.constraint(equalTo: log.widthAnchor, constant: -48))
            gap = 14
        }
        for (i, m) in msgs.enumerated() {
            let at = chatDate(m.at), d = f.string(from: at)
            if d != day {
                day = d
                let long = DateFormatter()
                long.dateFormat = "EEEE, d MMMM"
                place(small(Calendar.current.isDateInToday(at) ? "Today" : Calendar.current.isDateInYesterday(at) ? "Yesterday" : long.string(from: at)), .centerX)
                gap = 10
            }
            place(bubble(m), m.mine ? .trailing : .leading)
            let next = i + 1 < msgs.count ? msgs[i + 1] : nil
            let nextAt = next.map { chatDate($0.at) } ?? at
            gap = 4
            if next == nil || next?.from != m.from || nextAt.timeIntervalSince(at) > 300 || f.string(from: nextAt) != d {
                let t = clock.string(from: at)
                place(small(m.mine ? t + (m.read == true ? " · Seen" : m.wait == true ? " · Waiting" : " · Sent") : "Support · " + t), m.mine ? .trailing : .leading)
                gap = 14
            }
        }
        if !typing.isEmpty {
            let l = small(typing)
            l.textColor = theme.accent
            l.lineBreakMode = .byTruncatingTail
            l.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
            place(l, .leading)
            made.append(l.trailingAnchor.constraint(lessThanOrEqualTo: log.trailingAnchor, constant: -14))
        }
        made.append(log.bottomAnchor.constraint(equalTo: above, constant: msgs.isEmpty && typing.isEmpty ? 0 : 10))
        NSLayoutConstraint.activate(made)
        if end { toEnd() }
    }

    @objc private func scrolled() { atEnd = scroll.contentView.bounds.maxY >= log.frame.maxY - 60 }

    @objc private func roomChanged() {
        DispatchQueue.main.async { [weak self] in // after the window has finished its layout
            guard let s = self else { return }
            s.fit()
            if s.atEnd { s.toEnd() }
        }
    }

    private func toEnd() {
        atEnd = true
        root.layoutSubtreeIfNeeded()
        let y = max(0, log.frame.height - scroll.contentView.bounds.height)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
    }

    private func bubble(_ m: ChatMessage) -> NSView {
        let b = BoxView()
        b.radii = m.mine ? [16, 16, 5, 16] : [16, 16, 16, 5]
        b.fill = m.mine ? theme.mine : theme.panel
        b.edge = m.mine ? nil : theme.line
        let s = NSStackView()
        s.orientation = .vertical
        s.alignment = .leading
        s.spacing = 7
        s.translatesAutoresizingMaskIntoConstraints = false
        var side: CGFloat = 13, top: CGFloat = 8
        if let f = m.file, f.image != nil {
            s.addArrangedSubview(picture(f))
            side = 5; top = 5
        } else if let f = m.file {
            s.addArrangedSubview(card(f))
        }
        if !m.text.isEmpty {
            let l = NSTextField(wrappingLabelWithString: m.text)
            l.font = .systemFont(ofSize: 14)
            l.textColor = theme.text
            l.isSelectable = true
            l.preferredMaxLayoutWidth = 280
            l.lineBreakMode = .byWordWrapping
            l.setContentHuggingPriority(.required, for: .horizontal)
            l.widthAnchor.constraint(lessThanOrEqualToConstant: 280).isActive = true
            if side == 5 { // text under a picture needs its own room
                let pad = NSStackView(views: [l])
                pad.edgeInsets = NSEdgeInsets(top: 0, left: 8, bottom: 4, right: 8)
                s.addArrangedSubview(pad)
            } else {
                s.addArrangedSubview(l)
            }
        }
        b.addSubview(s)
        NSLayoutConstraint.activate([
            s.topAnchor.constraint(equalTo: b.topAnchor, constant: top), s.bottomAnchor.constraint(equalTo: b.bottomAnchor, constant: -top),
            s.leadingAnchor.constraint(equalTo: b.leadingAnchor, constant: side), s.trailingAnchor.constraint(equalTo: b.trailingAnchor, constant: -side),
        ])
        return b
    }

    private func picture(_ f: ChatFile) -> NSView {
        let w = CGFloat(max(1, f.w ?? 260)), h = CGFloat(max(1, f.h ?? 160)), k = min(1, 270 / w, 240 / h)
        let b = PlainButton(pictures[f.id], "Open " + f.name, NSSize(width: max(40, w * k), height: max(30, h * k))) { [weak self] in self?.open(f) }
        b.imageScaling = .scaleProportionallyUpOrDown
        b.wantsLayer = true
        b.layer?.cornerRadius = 12
        b.layer?.masksToBounds = true
        b.layer?.backgroundColor = theme.hover.cgColor
        if pictures[f.id] == nil && !fetching.contains(f.id) {
            fetching.insert(f.id)
            agent.call("file/" + f.id, wait: 600) { [weak self] r in
                guard let s = self else { return }
                switch r {
                case .success(let d):
                    guard let im = chatThumbnail(d, NSSize(width: 270, height: 240)) else { return }
                    s.fetching.remove(f.id)
                    s.pictures[f.id] = im
                    s.shown = nil
                    s.draw()
                case .failure(let e): // try again with the next change, not every two seconds
                    b.toolTip = e.text
                    DispatchQueue.main.asyncAfter(deadline: .now() + 30) { s.fetching.remove(f.id) }
                }
            }
        }
        return b
    }

    private func tag(_ name: String) -> NSView {
        let ext = (name as NSString).pathExtension.uppercased()
        let l = NSTextField(labelWithString: 1...4 ~= ext.count ? ext : "FILE")
        l.font = .systemFont(ofSize: 11, weight: .semibold)
        l.textColor = theme.text
        l.translatesAutoresizingMaskIntoConstraints = false
        let b = BoxView()
        b.radii = [9, 9, 9, 9]
        b.fill = theme.accent.withAlphaComponent(0.24)
        b.translatesAutoresizingMaskIntoConstraints = false
        b.addSubview(l)
        NSLayoutConstraint.activate([b.widthAnchor.constraint(equalToConstant: 42), b.heightAnchor.constraint(equalToConstant: 38),
                                     l.centerXAnchor.constraint(equalTo: b.centerXAnchor), l.centerYAnchor.constraint(equalTo: b.centerYAnchor)])
        return b
    }

    private func names(_ n: String, _ below: String, _ width: CGFloat) -> NSView {
        let a = NSTextField(labelWithString: n), b = NSTextField(labelWithString: below)
        a.font = .systemFont(ofSize: 13, weight: .semibold)
        a.textColor = theme.text
        a.lineBreakMode = .byTruncatingMiddle
        a.toolTip = n
        a.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        a.widthAnchor.constraint(lessThanOrEqualToConstant: width).isActive = true
        b.font = .systemFont(ofSize: 11)
        b.textColor = theme.muted
        let s = NSStackView(views: [a, b])
        s.orientation = .vertical
        s.alignment = .leading
        s.spacing = 1
        return s
    }

    private func card(_ f: ChatFile) -> NSView {
        let get = PlainButton(chatSymbol("arrow.down.circle", 18, "Save in Downloads"), "Save in Downloads", NSSize(width: 28, height: 28)) { [weak self] in self?.save(f) }
        get.contentTintColor = theme.accent
        let s = NSStackView(views: [tag(f.name), names(f.name, chatSize(f.size), 170), get])
        s.spacing = 10
        return s
    }

    // MARK: Files that came in

    private func open(_ f: ChatFile) {
        agent.call("file/" + f.id, wait: 600) { [weak self] r in
            guard let s = self else { return }
            switch r {
            case .failure(let e): s.say(e.text)
            case .success(let d):
                if chatPictureKind(d).isEmpty { s.keep(f, d) } else { s.look(d, f.name, f.id) }
            }
        }
    }

    // Shows a picture in Preview, from a private temporary folder.
    private func look(_ d: Data, _ name: String, _ sub: String) {
        do {
            let dir = ChatWindow.temp.appendingPathComponent(sub.filter { $0.isLetter || $0.isNumber || $0 == "-" }, isDirectory: true)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            let u = dir.appendingPathComponent(chatPictureName(name, chatPictureKind(d)))
            try d.write(to: u, options: .atomic)
            NSWorkspace.shared.open(u)
        } catch { say(error.localizedDescription) }
    }

    private func save(_ f: ChatFile) {
        say("Fetching " + f.name + "…", calm: true)
        agent.call("file/" + f.id, wait: 600) { [weak self] r in
            switch r {
            case .failure(let e): self?.say(e.text)
            case .success(let d): self?.keep(f, d)
            }
        }
    }

    // Saves in Downloads under a name that is free, marked as downloaded so that macOS checks it when it is opened. Helm
    // shows it in the Finder and never opens it by itself.
    private func keep(_ f: ChatFile, _ d: Data) {
        guard let dir = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first else { return }
        let n = (f.name as NSString).lastPathComponent as NSString
        let stem = n.deletingPathExtension, ext = n.pathExtension.isEmpty ? "" : "." + n.pathExtension
        for i in 1..<200 {
            let u = dir.appendingPathComponent(stem + (i > 1 ? " (\(i))" : "") + ext)
            do {
                try d.write(to: u, options: .withoutOverwriting)
            } catch CocoaError.fileWriteFileExists {
                continue
            } catch {
                return say(error.localizedDescription)
            }
            try? (u as NSURL).setResourceValue([kLSQuarantineTypeKey as String: kLSQuarantineTypeOtherDownload as String, kLSQuarantineAgentNameKey as String: "Helm"],
                                               forKey: .quarantinePropertiesKey)
            say("Saved in Downloads: " + u.lastPathComponent, calm: true)
            NSWorkspace.shared.activateFileViewerSelecting([u])
            return
        }
        say("The file could not be saved")
    }

    // MARK: Files that go out

    func add(_ name: String, _ data: Data) {
        let limit = state?.maxFile ?? 0
        if limit == 0 || busy { return }
        if data.isEmpty { return say(name + " is empty.") }
        if data.count > limit { return say("\(name) is too large (at most \(limit >> 20) MB).") }
        if files.count >= ChatWindow.maxPending { return say("Up to \(ChatWindow.maxPending) files at a time.") }
        say("")
        files.append(Outgoing(name: name, data: data))
        drawChips()
    }

    func add(_ urls: [URL]) {
        let limit = state?.maxFile ?? 0
        if limit == 0 { return }
        for u in urls.prefix(ChatWindow.maxPending + 1) {
            let n = u.lastPathComponent
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                let v = try? u.resourceValues(forKeys: [.isDirectoryKey, .fileSizeKey])
                var problem = "", data = Data()
                if v?.isDirectory == true {
                    problem = n + " is a folder. Compress it in the Finder to send it."
                } else if Int64(v?.fileSize ?? 0) > limit {
                    problem = "\(n) is too large (at most \(limit >> 20) MB)."
                } else {
                    do { data = try Data(contentsOf: u) } catch { problem = error.localizedDescription }
                }
                DispatchQueue.main.async { [problem, data] in
                    if problem.isEmpty { self?.add(n, data) } else { self?.say(problem) }
                }
            }
        }
    }

    private func drawChips() {
        chips.arrangedSubviews.forEach { $0.removeFromSuperview() }
        chips.isHidden = files.isEmpty
        for f in files {
            let first: NSView
            if let im = chatThumbnail(f.data, NSSize(width: 48, height: 38)) { // look at the picture before sending it
                first = PlainButton(im, "Look at it", NSSize(width: 48, height: 38)) { [weak self] in self?.look(f.data, f.name, f.id.uuidString) }
            } else {
                first = tag(f.name)
            }
            let x = PlainButton(chatSymbol("xmark", 11, "Do not send this"), "Do not send this", NSSize(width: 24, height: 24)) { [weak self] in
                guard let s = self, !s.busy else { return }
                s.files.removeAll { $0.id == f.id }
                s.drawChips()
            }
            x.contentTintColor = theme.muted
            let s = NSStackView(views: [first, names(f.name, chatSize(Int64(f.data.count)), 220), x])
            s.spacing = 10
            s.translatesAutoresizingMaskIntoConstraints = false
            let b = BoxView()
            b.radii = [12, 12, 12, 12]
            b.fill = theme.panel
            b.edge = theme.line
            b.translatesAutoresizingMaskIntoConstraints = false
            b.addSubview(s)
            NSLayoutConstraint.activate([s.topAnchor.constraint(equalTo: b.topAnchor, constant: 6), s.bottomAnchor.constraint(equalTo: b.bottomAnchor, constant: -6),
                                         s.leadingAnchor.constraint(equalTo: b.leadingAnchor, constant: 7), s.trailingAnchor.constraint(equalTo: b.trailingAnchor, constant: -7)])
            chips.addArrangedSubview(b)
        }
    }

    private func pick() {
        let p = NSOpenPanel()
        p.allowsMultipleSelection = true
        p.canChooseDirectories = false
        p.prompt = "Attach"
        p.beginSheetModal(for: window) { [weak self] r in
            if r == .OK { self?.add(p.urls) }
        }
    }

    // True when the clipboard held files or a picture; text is left to the text field.
    private func paste(_ b: NSPasteboard) -> Bool {
        if (state?.maxFile ?? 0) == 0 { return false }
        if let u = b.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !u.isEmpty { add(u); return true }
        if b.string(forType: .string) != nil { return false }
        if let d = b.data(forType: .png) { add("Pasted picture.png", d); return true }
        if let t = b.data(forType: .tiff), let d = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) { add("Pasted picture.png", d); return true }
        return false
    }

    // A picture of the screen this window is on. The window steps aside for it, and the picture waits above the text field
    // until the person sends it.
    private func shoot() {
        if !CGPreflightScreenCaptureAccess() {
            CGRequestScreenCaptureAccess()
            return say("macOS must allow Helm to record the screen first: System Settings > Privacy & Security > Screen Recording. Then try again.")
        }
        let display = (NSScreen.screens.firstIndex { $0 == window.screen } ?? 0) + 1
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd HH.mm.ss"
        let name = "Screen \(f.string(from: Date())).png"
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("helm-screen-\(UUID().uuidString).png")
        window.orderOut(nil)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) { [weak self] in
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
            p.arguments = ["-x", "-D\(display)", "-t", "png", file.path]
            p.terminationHandler = { _ in
                let d = try? Data(contentsOf: file)
                try? FileManager.default.removeItem(at: file)
                DispatchQueue.main.async {
                    self?.show(front: true)
                    if let d = d { self?.add(name, d) } else { self?.say("The picture of the screen could not be taken.") }
                }
            }
            do { try p.run() } catch {
                self?.show(front: true)
                self?.say("The picture of the screen could not be taken.")
            }
        }
    }

    // MARK: Sending

    func textDidChange(_ n: Notification) {
        fit()
        if !text.string.isEmpty && Date().timeIntervalSince(told) > 3 { // support sees that somebody is writing
            told = Date()
            agent.call("typing", body: Data()) { _ in }
        }
    }

    // Makes the field as high as its text, up to a limit; from there on it scrolls.
    private func fit() {
        let w = field.contentSize.width
        if w > 0 && text.frame.width != w { text.setFrameSize(NSSize(width: w, height: text.frame.height)) }
        guard let m = text.layoutManager, let c = text.textContainer else { return }
        m.ensureLayout(for: c)
        let h = min(120, max(23, m.usedRect(for: c).height + 6))
        if fieldHeight.constant != h { fieldHeight.constant = h }
        text.needsDisplay = true
    }

    func write(_ s: String) {
        text.string = s
        fit()
        text.scrollRangeToVisible(text.selectedRange())
    }

    private func say(_ s: String, calm: Bool = false) {
        note.stringValue = s
        note.isHidden = s.isEmpty
        note.preferredMaxLayoutWidth = root.bounds.width - 24
        noteCalm = calm
        note.textColor = calm ? theme.muted : theme.bad
    }

    func post() {
        let t = String(text.string.trimmingCharacters(in: .whitespacesAndNewlines).prefix(2000))
        if busy || (t.isEmpty && files.isEmpty) { return }
        if !canSend { return say("This Mac is not connected right now, so nothing can be sent.") }
        busy = true
        text.isEditable = false
        connection()
        say("Sending…", calm: true)
        sendNext(t)
    }

    // One file after the other; the text goes with the last one, and what could not be sent stays where it was.
    private func sendNext(_ t: String) {
        let f = files.first, last = files.count <= 1
        let done: (Result<Data, ChatError>) -> Void = { [weak self] r in
            guard let s = self else { return }
            var problem = ""
            if case .failure(let e) = r { problem = e.text } else if f != nil {
                s.files.removeFirst()
                s.drawChips()
                if !last { return s.sendNext(t) }
            }
            s.busy = false
            s.text.isEditable = true
            if problem.isEmpty { s.write("") }
            s.say(problem)
            s.connection()
            s.window.makeFirstResponder(s.text)
            s.poll()
        }
        guard let f = f else {
            return agent.call("send", body: try? JSONSerialization.data(withJSONObject: ["text": t]), type: "application/json", done: done)
        }
        var q = URLComponents()
        q.queryItems = [URLQueryItem(name: "name", value: f.name), URLQueryItem(name: "text", value: last ? t : "")]
        // A plus sign would arrive as a space.
        agent.call("file?" + (q.percentEncodedQuery ?? "").replacingOccurrences(of: "+", with: "%2B"), body: f.data, wait: 660, done: done)
    }
}
