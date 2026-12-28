// Helm menu-bar app for macOS. It runs as the signed-in user, shows a small icon at the top of the screen and reads
// the status the Helm agent (a root daemon) writes to /Library/Application Support/Helm/public/status.json.
// It has the chat window (HelmChat.swift) and can send a support request through the agent's local endpoint.
import Cocoa
import WebKit

final class App: NSObject, NSApplicationDelegate, WKUIDelegate, WKNavigationDelegate {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    static let showChat = Notification.Name("com.helm.menu.show-chat")
    static let askAccess = Notification.Name("com.helm.menu.ask-access")
    var status = Status()
    var fresh = false
    let popover = NSPopover()
    var web: WKWebView?
    var talk: ChatWindow?
    var chatSeen = 0

    func applicationDidFinishLaunching(_ n: Notification) {
        popover.behavior = .transient
        popover.contentSize = NSSize(width: 360, height: 520)
        item.button?.target = self
        item.button?.action = #selector(clicked(_:))
        item.button?.sendAction(on: [.leftMouseUp, .rightMouseUp])
        DistributedNotificationCenter.default().addObserver(self, selector: #selector(chat), name: App.showChat, object: nil, suspensionBehavior: .deliverImmediately)
        DistributedNotificationCenter.default().addObserver(self, selector: #selector(askForAccess), name: App.askAccess, object: nil, suspensionBehavior: .deliverImmediately)
        if !UserDefaults.standard.bool(forKey: "askedForAccess") { // once; after that only when somebody wants to see the screen
            UserDefaults.standard.set(true, forKey: "askedForAccess")
            askForAccess()
        }
        refresh()
        Timer.scheduledTimer(withTimeInterval: 3, repeats: true) { [weak self] _ in self?.refresh() }
    }

    // The remote screen needs two permissions. Only an app that a person can see gets macOS to ask for them and to list Helm
    // in System Settings; the screen capture itself (HelmIO) runs in the background and uses what was given to this app.
    @objc func askForAccess() {
        if !CGPreflightScreenCaptureAccess() { CGRequestScreenCaptureAccess() }
        if !AXIsProcessTrusted() {
            _ = AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)
        }
    }

    func refresh() {
        fresh = false
        if let d = FileManager.default.contents(atPath: helmStatusPath()),
           let s = try? JSONDecoder().decode(Status.self, from: d) {
            status = s
            if let attrs = try? FileManager.default.attributesOfItem(atPath: helmStatusPath()),
               let m = attrs[.modificationDate] as? Date { fresh = Date().timeIntervalSince(m) < 180 }
        }
        let state = fresh ? (status.state ?? "offline") : "stopped"
        let symbol: String
        switch state {
        case "connected": symbol = helmFestive() ? "snowflake" : "checkmark.shield"
        case "pending", "connecting", "starting": symbol = "clock"
        default: symbol = "exclamationmark.triangle"
        }
        if let b = item.button {
            if #available(macOS 11.0, *), let img = NSImage(systemSymbolName: symbol, accessibilityDescription: "Helm") {
                img.isTemplate = true
                b.image = img
                b.title = (status.chatUnread ?? 0) > 0 ? " \(status.chatUnread ?? 0)" : ""
            } else {
                b.title = "Helm"
            }
            b.toolTip = headline()
        }
        // A message came in: show the chat, without taking the keyboard away from what the person is doing.
        if fresh, let n = status.chatSeq, n != chatSeen {
            chatSeen = n
            if (status.chatUnread ?? 0) > 0 && status.allowSupport == true { openChat(front: false) }
        }
    }

    func headline() -> String {
        switch fresh ? (status.state ?? "offline") : "stopped" {
        case "connected": return "Connected and protected"
        case "pending": return "Waiting for approval"
        case "connecting", "starting": return "Connecting…"
        case "stopped": return "The Helm agent is not running"
        default: return "Offline: will reconnect on its own"
        }
    }

    func buildMenu() -> NSMenu {
        let m = NSMenu()
        let title = (status.org ?? "").isEmpty ? "Helm Agent" : "Helm · \(status.org ?? "")"
        let h = NSMenuItem(title: title, action: nil, keyEquivalent: ""); h.isEnabled = false; m.addItem(h)
        let s = NSMenuItem(title: headline(), action: nil, keyEquivalent: ""); s.isEnabled = false; m.addItem(s)
        if let t = status.supportText, !t.isEmpty { let i = NSMenuItem(title: t, action: nil, keyEquivalent: ""); i.isEnabled = false; m.addItem(i) }
        m.addItem(.separator())
        if status.allowSupport == true && fresh {
            m.addItem(NSMenuItem(title: "Request support", action: #selector(support), keyEquivalent: ""))
            let unread = status.chatUnread ?? 0
            m.addItem(NSMenuItem(title: unread > 0 ? "Chat with support (\(unread) new)" : "Chat with support", action: #selector(chat), keyEquivalent: ""))
            m.addItem(.separator())
        }
        m.addItem(NSMenuItem(title: "About Helm Agent", action: #selector(about), keyEquivalent: ""))
        for i in m.items where i.action != nil { i.target = self }
        return m
    }

    // A click opens the status panel (the same page Windows shows); a right-click or control-click shows the short menu.
    @objc func clicked(_ sender: Any?) {
        let e = NSApp.currentEvent
        if false {
            item.menu = buildMenu()
            item.button?.performClick(nil)
            item.menu = nil
            return
        }
        if popover.isShown { popover.performClose(nil); return }
        guard fresh, let c = status.control, let t = status.chatToken, let u = URL(string: "http://\(c)/panel/\(t)/"), let b = item.button else {
            let a = NSAlert(); a.messageText = "Helm Agent"; a.informativeText = headline(); a.runModal(); return
        }
        let w = WKWebView(frame: NSRect(x: 0, y: 0, width: 360, height: 520))
        w.uiDelegate = self
        w.navigationDelegate = self
        w.setValue(false, forKey: "drawsBackground")
        w.load(URLRequest(url: u))
        let vc = NSViewController(); vc.view = w
        popover.contentViewController = vc
        web = w
        popover.show(relativeTo: b.bounds, of: b, preferredEdge: .minY)
        NSApp.activate(ignoringOtherApps: true)
    }

    // Links that leave the panel (anything but the local agent page) open in the browser.
    func webView(_ w: WKWebView, createWebViewWith c: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures f: WKWindowFeatures) -> WKWebView? {
        if let u = a.request.url { NSWorkspace.shared.open(u) }
        return nil
    }

    // The panel's chat button leads to the chat window.
    func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard a.request.url?.path.hasPrefix("/chat/") == true else { return decisionHandler(.allow) }
        decisionHandler(.cancel)
        popover.performClose(nil)
        chat()
    }

    @objc func chat() { openChat(front: true) }

    // While the chat is open, Helm is a normal app with a Dock icon and a menu (copy and paste need its Edit menu).
    func openChat(front: Bool) {
        let w = talk ?? ChatWindow()
        if talk == nil {
            talk = w
            w.onClose = { [weak self] in
                DispatchQueue.main.async { // not in the middle of the window's own closing
                    self?.talk = nil
                    NSApp.setActivationPolicy(.accessory)
                }
            }
        }
        if NSApp.mainMenu == nil { NSApp.mainMenu = chatMenu() }
        NSApp.setActivationPolicy(.regular)
        w.show(front: front)
    }

    func chatMenu() -> NSMenu {
        func sub(_ title: String, _ items: [(String, Selector, String)]) -> NSMenuItem {
            let m = NSMenu(title: title), i = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            for (t, s, k) in items { m.addItem(t.isEmpty ? .separator() : NSMenuItem(title: t, action: s, keyEquivalent: k)) }
            i.submenu = m
            return i
        }
        let none = #selector(NSWindow.performClose(_:))
        let bar = NSMenu()
        // Closing the chat leaves the icon in the menu bar, so Command-Q does the same as Command-W.
        bar.addItem(sub("Helm", [("Hide Helm", #selector(NSApplication.hide(_:)), "h"), ("", none, ""), ("Close Chat", none, "q")]))
        bar.addItem(sub("Edit", [("Undo", Selector(("undo:")), "z"), ("Redo", Selector(("redo:")), "Z"), ("", none, ""), ("Cut", #selector(NSText.cut(_:)), "x"),
                                 ("Copy", #selector(NSText.copy(_:)), "c"), ("Paste", #selector(NSText.paste(_:)), "v"), ("Select All", #selector(NSText.selectAll(_:)), "a")]))
        bar.addItem(sub("Window", [("Minimise", #selector(NSWindow.performMiniaturize(_:)), "m"), ("Close", none, "w")]))
        return bar
    }

    func applicationShouldHandleReopen(_ a: NSApplication, hasVisibleWindows v: Bool) -> Bool {
        if talk != nil { openChat(front: true) }
        return false
    }

    @objc func support() {
        guard let c = status.control, let u = URL(string: "http://\(c)/support") else { return }
        var r = URLRequest(url: u); r.httpMethod = "POST"; r.timeoutInterval = 8
        r.setValue("1", forHTTPHeaderField: "X-Helm-Tray")
        let body = ["msg": "Support requested from the menu bar on \(status.computer ?? "this Mac") by \(NSUserName())"]
        r.httpBody = try? JSONSerialization.data(withJSONObject: body)
        URLSession.shared.dataTask(with: r) { _, resp, err in
            DispatchQueue.main.async {
                let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
                let text: String
                if err != nil { text = "Could not reach the Helm agent on this Mac." }
                else if code == 204 { text = "Your request was sent. Your administrator will see it in the Helm portal." }
                else if code == 429 { text = "A request was sent a moment ago. Please wait a minute before sending another." }
                else { text = "The request could not be sent because this Mac is not connected to the portal right now." }
                let a = NSAlert(); a.messageText = "Helm Agent"; a.informativeText = text; a.runModal()
            }
        }.resume()
    }

    @objc func about() {
        let a = NSAlert(); a.messageText = "Helm Agent"
        a.informativeText = "Version \(status.version ?? "unknown")\n\(headline())"
        a.runModal()
    }
}

if let ask = ["--show-chat": App.showChat, "--ask-access": App.askAccess][CommandLine.arguments.last ?? ""] { // the agent asks the app that is already running
    DistributedNotificationCenter.default().postNotificationName(ask, object: nil, userInfo: nil, deliverImmediately: true)
    RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.2))
    exit(0)
}
let app = NSApplication.shared
app.setActivationPolicy(.accessory) // menu bar only, no Dock icon
let delegate = App()
app.delegate = delegate
app.run()
