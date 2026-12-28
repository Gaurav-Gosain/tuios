import Foundation
#if os(iOS)
import ActivityKit

/// The Live Activity of the agents at work. The app and the widget each compile
/// this file, and iOS matches the two by the name of the type.
struct LiveCardAttributes: ActivityAttributes {
    typealias ContentState = LiveCardState
}
#endif

/// What the card says, as livecard.Card in Go. Go decides every word and the look,
/// and the widget draws. A field that is missing takes its zero value, so an older
/// state still reads.
struct LiveCardState: Codable, Hashable {
    enum Mood: String, Codable {
        case works, needs, ended, stopped, lost
    }

    enum Look: String, Codable {
        case task, list, tilly
    }

    struct Agent: Codable, Hashable {
        var name = "", place = ""
        var state = Mood.works
        /// When this state began.
        var since: Date?
        /// How long an agent that ended worked.
        var took: TimeInterval?
        var step: Step?
        var plan: Plan?
        var changes: Changes?
        var say = ""
        var ask: Ask?
    }

    struct Step: Codable, Hashable {
        var kind = "", word = "", text = ""

        var line: String { word.isEmpty || text.isEmpty ? word + text : word + " " + text }
    }

    struct Plan: Codable, Hashable {
        var done = 0, total = 0
        /// The step in work, from 1, or 0 when none is.
        var at = 0
        var now = ""
    }

    struct Changes: Codable, Hashable {
        var files = 0, added = 0, removed = 0
    }

    struct Ask: Codable, Hashable {
        /// short says only what kind of question it is, "asks to run a command", for a
        /// screen that shows no more.
        var id = "", kind = "", short = "", words = "", command = ""
        /// The command is one for a shell, and no file or address.
        var shell = false
        var risky = false
        /// The answers that a press may give, of allow and deny.
        var may: [String] = []
        /// What happened to the answer. It takes the place of the buttons.
        var note = ""
    }

    var look = Look.task
    /// The Lock Screen shows what the agent does and says.
    var full = false
    /// The colours without a hue.
    var grey = false
    var title = "", side = ""
    /// What the card says without agents. iOS takes 4 KB for the whole state, so with
    /// agents these two stay out.
    var body = "", short = ""
    var chip = ""
    var mood = Mood.works
    var agents: [Agent] = []
    /// How many agents the card leaves out.
    var more = 0
    /// When the app last heard from the machines.
    var at = Date()
}

extension LiveCardState {
    /// Reads the arguments of a call from Go. A word that this version does not know
    /// reads as the zero value.
    init(_ args: [String: Any]) {
        func text(_ from: [String: Any], _ key: String) -> String { from[key] as? String ?? "" }
        func count(_ from: [String: Any], _ key: String) -> Int { max(0, (from[key] as? NSNumber)?.intValue ?? 0) }
        func date(_ from: [String: Any], _ key: String) -> Date? {
            guard let ms = (from[key] as? NSNumber)?.doubleValue, ms > 0 else { return nil }
            return Date(timeIntervalSince1970: ms / 1000)
        }
        look = Look(rawValue: text(args, "look")) ?? .task
        full = args["full"] as? Bool ?? false
        grey = args["grey"] as? Bool ?? false
        title = text(args, "title")
        side = text(args, "side")
        chip = text(args, "chip")
        mood = Mood(rawValue: text(args, "mood")) ?? .works
        more = count(args, "more")
        agents = (args["agents"] as? [[String: Any]] ?? []).prefix(3).map { from in
            var a = Agent(name: text(from, "name"), place: text(from, "where"))
            a.state = Mood(rawValue: text(from, "state")) ?? .lost
            a.since = date(from, "since")
            let took = count(from, "took")
            a.took = took > 0 ? Double(took) / 1000 : nil
            a.say = text(from, "say")
            if let s = from["step"] as? [String: Any], !text(s, "word").isEmpty || !text(s, "text").isEmpty {
                a.step = Step(kind: text(s, "kind"), word: text(s, "word"), text: text(s, "text"))
            }
            if let p = from["plan"] as? [String: Any], count(p, "total") > 0 {
                a.plan = Plan(done: min(count(p, "done"), count(p, "total")), total: count(p, "total"), at: min(count(p, "at"), count(p, "total")), now: text(p, "now"))
            }
            if let c = from["changes"] as? [String: Any] {
                a.changes = Changes(files: count(c, "files"), added: count(c, "added"), removed: count(c, "removed"))
            }
            if let q = from["ask"] as? [String: Any] {
                a.ask = Ask(id: text(q, "id"), kind: text(q, "kind"), short: text(q, "short"), words: text(q, "words"), command: text(q, "command"),
                            shell: q["shell"] as? Bool ?? false,
                            risky: q["risky"] as? Bool ?? false, may: q["may"] as? [String] ?? [], note: text(q, "note"))
            }
            return a
        }
        if agents.isEmpty {
            body = text(args, "body")
            short = text(args, "short")
        }
    }
}
