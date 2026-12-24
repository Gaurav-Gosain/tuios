import XCTest

/// Touches what belongs to iOS and not to the app: the Home and lock buttons,
/// the Dynamic Island, the Lock Screen and the questions of iOS. simctl can do
/// none of this. A test of qa/simapp starts it beside the app, and the two talk
/// through the files ask and did in the folder TUIOS_ROBOT.
final class Robot: XCTestCase {
    @MainActor func testRobot() throws {
        guard let path = ProcessInfo.processInfo.environment["TUIOS_ROBOT"] else {
            throw XCTSkip("TUIOS_ROBOT names no folder")
        }
        continueAfterFailure = true
        let dir = URL(fileURLWithPath: path)
        let system = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        var last = 0
        try "0 ok".write(to: dir.appendingPathComponent("did"), atomically: true, encoding: .utf8)
        let end = Date().addingTimeInterval(1200)
        while Date() < end {
            RunLoop.current.run(until: Date().addingTimeInterval(0.1))
            guard let text = try? String(contentsOf: dir.appendingPathComponent("ask"), encoding: .utf8) else { continue }
            let words = text.split(separator: " ", maxSplits: 2).map(String.init)
            guard words.count >= 2, let n = Int(words[0]), n > last else { continue }
            last = n
            if words[1] == "stop" { return }
            let answer = act(system, words[1], words.count > 2 ? words[2] : "")
            try "\(n) \(answer)".write(to: dir.appendingPathComponent("did"), atomically: true, encoding: .utf8)
        }
    }

    @MainActor private func act(_ system: XCUIApplication, _ verb: String, _ arg: String) -> String {
        switch verb {
        case "home":
            XCUIDevice.shared.press(.home)
        case "lock":
            XCUIDevice.shared.perform(NSSelectorFromString("pressLockButton"))
        case "island":
            let island = system.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.037))
            if arg == "hold" { island.press(forDuration: 1) } else { island.tap() }
        case "tap":
            var found = system.buttons[arg].firstMatch
            if !found.waitForExistence(timeout: 3) {
                found = system.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", arg)).firstMatch
            }
            guard found.waitForExistence(timeout: 7) else { return "nothing says \(arg):\n\(system.debugDescription)" }
            found.tap()
        default:
            return "no action \(verb)"
        }
        return "ok"
    }
}
