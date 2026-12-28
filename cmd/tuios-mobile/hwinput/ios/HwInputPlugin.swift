import GameController
import UIKit

/// A hardware keyboard and a mouse or trackpad, for the app's layout.
final class HwInputPlugin: MyGoPlugin {
    private var watching = false
    private var last: [String: AnyHashable] = [:]

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        guard method == "start" else {
            reply(.failure(PluginFailure("NoMethod", method)))
            return
        }
        if !watching {
            watching = true
            for name in [Notification.Name.GCKeyboardDidConnect, .GCKeyboardDidDisconnect, .GCMouseDidConnect, .GCMouseDidDisconnect] {
                NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in self?.changed() }
            }
        }
        last = facts()
        reply(.success(last))
    }

    private func changed() {
        let now = facts()
        if now == last { return }
        last = now
        PluginHost.emit("tuioshwinput", "facts", now)
    }

    private func facts() -> [String: AnyHashable] {
        [
            "keyboard": GCKeyboard.coalesced != nil,
            "pointer": !GCMouse.mice().isEmpty,
            "multi_window": shared,
            "model": UIDevice.current.model,
        ]
    }

    private var shared: Bool {
        guard let w = PluginHost.window else { return false }
        return w.bounds.size != w.screen.bounds.size
    }
}
