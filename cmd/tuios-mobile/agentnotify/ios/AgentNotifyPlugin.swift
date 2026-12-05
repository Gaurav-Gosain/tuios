import UIKit
import UserNotifications

/// Rich notifications for agents that wait: Approve, Deny, and a reply
/// typed in place.
///
/// MyGo's host is the delegate of the notification center, and passes a tap
/// on to Go without the button pressed or the text typed. So this plugin
/// stands in front of it: it takes the responses of its own category and
/// hands every other one, and every notification shown, to MyGo's delegate.
final class AgentNotifyPlugin: NSObject, MyGoPlugin, UNUserNotificationCenterDelegate {
    private static let category = "tuios.agent"
    private static let replyCategory = "tuios.agent.reply"
    private weak var next: UNUserNotificationCenterDelegate?

    private func standInFront() {
        let center = UNUserNotificationCenter.current()
        if center.delegate === self { return }
        next = center.delegate
        center.delegate = self
        let approve = UNNotificationAction(identifier: "approve", title: "Approve", options: [.authenticationRequired])
        let deny = UNNotificationAction(identifier: "deny", title: "Deny", options: [.destructive])
        let reply = UNTextInputNotificationAction(identifier: "reply", title: "Reply", options: [.authenticationRequired],
                                                  textInputButtonTitle: "Send", textInputPlaceholder: "Reply to the agent")
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.category, actions: [approve, deny, reply], intentIdentifiers: []),
            UNNotificationCategory(identifier: Self.replyCategory, actions: [reply], intentIdentifiers: []),
        ])
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        standInFront()
        let center = UNUserNotificationCenter.current()
        switch method {
        case "allow":
            center.requestAuthorization(options: [.alert, .sound, .badge]) { granted, _ in
                reply(.success(["granted": granted]))
            }
        case "post":
            let content = UNMutableNotificationContent()
            content.title = args["title"] as? String ?? ""
            content.body = args["body"] as? String ?? ""
            content.sound = .default
            content.interruptionLevel = .timeSensitive
            let buttons = (args["approve"] as? Bool ?? false) || (args["deny"] as? Bool ?? false)
            content.categoryIdentifier = buttons ? Self.category : Self.replyCategory
            content.userInfo = [
                "session": args["session"] as? String ?? "",
                "window": args["window"] as? String ?? "",
                "prompt_id": args["prompt_id"] as? String ?? "",
            ]
            let id = args["id"] as? String ?? UUID().uuidString
            center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil)) { error in
                if let error { reply(.failure(PluginFailure("Failed", error.localizedDescription))) } else { reply(.success(nil)) }
            }
        case "settle":
            let id = args["id"] as? String ?? ""
            center.removeDeliveredNotifications(withIdentifiers: [id])
            let content = UNMutableNotificationContent()
            content.title = args["title"] as? String ?? ""
            content.body = args["body"] as? String ?? ""
            center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil)) { _ in }
            reply(.success(nil))
        case "cancel":
            let id = args["id"] as? String ?? ""
            center.removeDeliveredNotifications(withIdentifiers: [id])
            reply(.success(nil))
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent n: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        if let next, next.responds(to: #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:willPresent:withCompletionHandler:))) {
            next.userNotificationCenter?(center, willPresent: n, withCompletionHandler: done)
            return
        }
        done([.banner, .list, .sound])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        let content = response.notification.request.content
        let mine = content.categoryIdentifier == Self.category || content.categoryIdentifier == Self.replyCategory
        let action = response.actionIdentifier
        guard mine, action == "approve" || action == "deny" || action == "reply" else {
            if let next {
                next.userNotificationCenter?(center, didReceive: response, withCompletionHandler: done)
            } else {
                done()
            }
            return
        }
        var o: [String: Any] = [
            "id": response.notification.request.identifier,
            "session": content.userInfo["session"] as? String ?? "",
            "window": content.userInfo["window"] as? String ?? "",
            "prompt_id": content.userInfo["prompt_id"] as? String ?? "",
            "action": action,
        ]
        if let text = response as? UNTextInputNotificationResponse {
            o["text"] = text.userText
        }
        PluginHost.emit("tuiosnotify", "action", o)
        done()
    }
}
