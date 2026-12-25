import ActivityKit
import Foundation

/// Starts, changes and ends the Live Activity of the agents at work, and does so
/// only when Go asks. A new run of the app takes over the activity of the last.
final class LiveCardPlugin: MyGoPlugin {
    /// How long after an update the card says when it was last right.
    private static let fresh: TimeInterval = 60

    private var activity: Activity<LiveCardAttributes>?
    private var watch: Task<Void, Never>?
    /// The last change on its way to iOS. In the background iOS can take seconds
    /// for one, so Go does not wait, and each change waits for the one before.
    private var sent: Task<Void, Never>?

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "adopt":
            adopt()
            MainActor.assumeIsolated { LiveCardDesk.shared.listen { PluginHost.emit("tuioslive", "answer", ["id": $0, "action": $1]) } }
            reply(.success(["running": activity != nil]))
        case "answered":
            let id = args["id"] as? String ?? ""
            MainActor.assumeIsolated { LiveCardDesk.shared.done(id) }
            reply(.success(nil))
        case "start":
            start(args, reply)
        case "update":
            update(args, reply)
        case "end":
            end(args["last"] as? [String: Any])
            reply(.success(nil))
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    /// iOS has no Live Activity that stays off the Lock Screen, so a card that
    /// must not show there does not start.
    private func start(_ args: [String: Any], _ reply: @escaping PluginReply) {
        guard ActivityAuthorizationInfo().areActivitiesEnabled, args["hidden"] as? Bool != true else {
            reply(.failure(PluginFailure("NotAllowed", "Live Activities are off")))
            return
        }
        adopt()
        if activity != nil {
            update(args, reply)
            return
        }
        do {
            own(try Activity.request(attributes: LiveCardAttributes(), content: Self.content(args)))
            reply(.success(nil))
        } catch {
            reply(.failure(PluginFailure("NotAllowed", error.localizedDescription)))
        }
    }

    private func adopt() {
        guard activity == nil else { return }
        let left = Activity<LiveCardAttributes>.activities.filter { $0.activityState == .active || $0.activityState == .stale }
        if let first = left.first { own(first) }
        for a in left.dropFirst() { Task { await a.end(nil, dismissalPolicy: .immediate) } }
    }

    private func own(_ a: Activity<LiveCardAttributes>) {
        activity = a
        watch = Task { [weak self] in
            for await state in a.activityStateUpdates where state == .dismissed {
                await self?.hidden(a.id)
            }
        }
    }

    private func update(_ args: [String: Any], _ reply: @escaping PluginReply) {
        guard let activity else {
            reply(.success(nil))
            return
        }
        let content = Self.content(args), before = sent, call = Self.alert(args)
        sent = Task {
            await before?.value
            await activity.update(content, alertConfiguration: call)
        }
        reply(.success(nil))
    }

    private func end(_ last: [String: Any]?) {
        watch?.cancel()
        watch = nil
        guard let a = activity else { return }
        activity = nil
        let content = last.flatMap { $0["hidden"] as? Bool == true ? nil : Self.content($0, stays: true) }
        let before = sent
        sent = Task {
            await before?.value
            await a.end(content, dismissalPolicy: content == nil ? .immediate : .default)
        }
    }

    /// The person took the card away.
    @MainActor private func hidden(_ id: String) {
        guard activity?.id == id else { return }
        activity = nil
        PluginHost.emit("tuioslive", "hide")
    }

    /// A question on the card calls the person with light and sound. Only a watch shows
    /// the words.
    private static func alert(_ args: [String: Any]) -> AlertConfiguration? {
        guard let call = args["alert"] as? [String: Any] else { return nil }
        let title = call["title"] as? String ?? "", body = call["body"] as? String ?? ""
        return AlertConfiguration(title: "\(title)", body: "\(body)", sound: .default)
    }

    private static func content(_ args: [String: Any], stays: Bool = false) -> ActivityContent<LiveCardState> {
        let s = LiveCardState(args)
        return ActivityContent(state: s, staleDate: stays ? nil : s.at.addingTimeInterval(fresh))
    }
}
