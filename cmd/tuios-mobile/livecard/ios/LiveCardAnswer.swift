import AppIntents

/// A press on Allow or Reject on the card. iOS runs it in the app, starts the app in
/// the background when it must, and asks for the passcode first on a locked device.
/// It carries the identity of the request as Go wrote it, and Go checks it again
/// before it sends.
struct LiveCardAnswer: LiveActivityIntent {
    static var title: LocalizedStringResource = "Answer an agent"
    static var isDiscoverable = false
    static var authenticationPolicy = IntentAuthenticationPolicy.requiresAuthentication

    @Parameter(title: "Request") var request: String
    @Parameter(title: "Answer") var answer: String

    init() {}

    init(request: String, answer: String) {
        self.request = request
        self.answer = answer
    }

    func perform() async throws -> some IntentResult {
        await LiveCardDesk.shared.take(request, answer)
        return .result()
    }
}

/// Hands the presses to Go. A press can start the app, so it waits here until Go
/// listens. iOS keeps the app awake while a press runs, so a press ends only when
/// Go is done with it, or after most.
@MainActor final class LiveCardDesk {
    static let shared = LiveCardDesk()
    private static let most: TimeInterval = 20

    private var listener: ((_ request: String, _ answer: String) -> Void)?
    private var early: [(String, String)] = []
    private var open: [String: [CheckedContinuation<Void, Never>]] = [:]

    func take(_ request: String, _ answer: String) async {
        if let listener { listener(request, answer) } else { early.append((request, answer)) }
        Task {
            try? await Task.sleep(nanoseconds: UInt64(Self.most * 1e9))
            done(request)
        }
        await withCheckedContinuation { open[request, default: []].append($0) }
    }

    func listen(_ fn: @escaping (_ request: String, _ answer: String) -> Void) {
        listener = fn
        for (request, answer) in early { fn(request, answer) }
        early = []
    }

    func done(_ request: String) {
        for press in open.removeValue(forKey: request) ?? [] { press.resume() }
    }
}
