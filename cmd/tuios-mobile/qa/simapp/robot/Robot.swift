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
        let app = XCUIApplication(bundleIdentifier: "dev.tuios.mobile")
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
            let answer = act(system, app, words[1], words.count > 2 ? words[2] : "")
            try "\(n) \(answer)".write(to: dir.appendingPathComponent("did"), atomically: true, encoding: .utf8)
        }
    }

    @MainActor private func act(_ system: XCUIApplication, _ app: XCUIApplication, _ verb: String, _ arg: String) -> String {
        switch verb {
        case "home":
            XCUIDevice.shared.press(.home)
        case "lock":
            XCUIDevice.shared.perform(NSSelectorFromString("pressLockButton"))
        case "island":
            let island = system.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.037))
            if arg == "hold" { island.press(forDuration: 1) } else { island.tap() }
        case "tap":
            let button = system.buttons[arg].firstMatch
            let found = button.waitForExistence(timeout: 3) ? button : saying(arg, in: system)
            guard found.waitForExistence(timeout: 7) else { return "nothing says \(arg):\n\(system.debugDescription)" }
            found.tap()
        case "open":
            let found = saying(arg, in: system)
            guard found.waitForExistence(timeout: 10) else { return "nothing says \(arg):\n\(system.debugDescription)" }
            found.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
            if app.wait(for: .runningForeground, timeout: 8) { return "ok" }
            if found.exists { found.swipeRight() }
            let button = system.buttons["Open"].firstMatch
            if !app.wait(for: .runningForeground, timeout: 2), button.exists { button.tap() }
            if app.wait(for: .runningForeground, timeout: 8) { return "ok with a swipe to the right, a touch did nothing" }
            return "the app does not come after a touch on \(arg):\n\(found.debugDescription)\n\(system.debugDescription)"
        case "answer":
            guard saying(arg, in: system).waitForExistence(timeout: 2) else { break }
            let allow = system.buttons["Allow"].firstMatch
            if allow.exists { allow.tap() }
        case "find":
            guard saying(arg, in: system).waitForExistence(timeout: 10) else { return "nothing says \(arg):\n\(system.debugDescription)" }
        case "shot":
            do {
                try XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: arg))
            } catch { return "no picture: \(error)" }
        case "clean":
            let note = saying(arg, in: system)
            guard note.waitForExistence(timeout: 2) else { break }
            note.swipeLeft()
            let clear = system.buttons["Clear"].firstMatch
            if clear.waitForExistence(timeout: 3) { clear.tap() }
        case "turn":
            XCUIDevice.shared.orientation = arg == "left" ? .landscapeLeft : arg == "right" ? .landscapeRight : .portrait
        case "point":
            let at = arg.split(separator: ",").compactMap { Double($0) }
            guard at.count == 2 else { return "no point \(arg)" }
            app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: at[0], dy: at[1])).tap()
        case "order":
            do {
                var lines: [String] = []
                func read(_ e: XCUIElementSnapshot) {
                    if !e.label.isEmpty || e.value != nil {
                        lines.append("\(e.elementType.rawValue)|\(e.label)|\(e.value ?? "")|\(Int(e.frame.minX)),\(Int(e.frame.minY)),\(Int(e.frame.width)),\(Int(e.frame.height))")
                    }
                    e.children.forEach(read)
                }
                read(try app.snapshot())
                try lines.joined(separator: "\n").write(to: URL(fileURLWithPath: arg), atomically: true, encoding: .utf8)
            } catch { return "no elements: \(error)" }
        case "hides":
            if saying(arg, in: system).exists { return "the screen says \(arg):\n\(system.debugDescription)" }
        case "see", "touch":
            let found = saying(arg, in: app)
            guard found.waitForExistence(timeout: 30) else { return "the app does not say \(arg):\n\(app.debugDescription)" }
            if verb == "touch" { found.tap() }
        default:
            return "no action \(verb)"
        }
        return "ok"
    }

    @MainActor private func saying(_ text: String, in app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
    }
}
