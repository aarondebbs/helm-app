// Draws the chat window of HelmChat.swift into pictures while it talks to a running agent (HELM_PUBLIC_DIR), and sends a
// picture and a file through it. Used by screen-check.yml; not part of any package.
//   chat-shots <folder for the pictures> <a picture to send>
import Cocoa

let out = CommandLine.arguments[1], pic = CommandLine.arguments[2]

func wait(_ s: TimeInterval) { RunLoop.main.run(until: Date(timeIntervalSinceNow: s)) }

func shot(_ w: ChatWindow, _ name: String) {
    wait(0.5)
    guard let v = w.window.contentView?.superview, let r = v.bitmapImageRepForCachingDisplay(in: v.bounds) else { fatalError("no picture") }
    v.cacheDisplay(in: v.bounds, to: r)
    try! r.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: out + "/" + name + ".png"))
}

NSApplication.shared.setActivationPolicy(.regular)
NSApp.appearance = NSAppearance(named: .darkAqua)
let w = ChatWindow()
w.show(front: true)
wait(4)
shot(w, "mac-1")
func scroller(_ v: NSView) -> NSScrollView? { // the conversation: the tallest scroll view
    var l: [NSScrollView] = []
    func look(_ v: NSView) { if let s = v as? NSScrollView { l.append(s) }; v.subviews.forEach(look) }
    look(v)
    return l.max { $0.frame.height < $1.frame.height }
}
if let s = w.window.contentView.flatMap(scroller) { // the note about the encryption is on top
    let end = s.contentView.bounds.origin
    s.contentView.scroll(to: .zero)
    shot(w, "mac-top")
    s.contentView.scroll(to: end)
}
w.add([URL(fileURLWithPath: pic)])
w.add("Notes from today.txt", Data("Printer: OK\n".utf8))
wait(1)
w.write("Here is my screen,\nand my notes + 50% more")
shot(w, "mac-2")
w.post()
wait(5)
shot(w, "mac-3")
NSApp.appearance = NSAppearance(named: .aqua)
shot(w, "mac-4")
w.write("One more thing: does this also work after a restart, or should I leave the Mac switched on tonight so that you can have a look at it yourself?")
w.window.setContentSize(NSSize(width: 360, height: 460))
shot(w, "mac-5")
w.post()
wait(3)
w.window.close()
wait(0.5)
print("done")
