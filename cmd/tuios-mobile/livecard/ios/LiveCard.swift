import SwiftUI

#if os(iOS)
import ActivityKit

/// The Live Activity of the agents at work. The app and the widget each compile
/// this file, and iOS matches the two by the name of the type.
struct LiveCardAttributes: ActivityAttributes {
    typealias ContentState = LiveCardState
}
#endif

/// What the card says, as livecard.Card in Go.
struct LiveCardState: Codable, Hashable {
    enum Mood: String, Codable {
        case works, needs, ended, stopped, lost
    }

    var title = ""
    var body = ""
    var short = ""
    var chip = ""
    var mood = Mood.works
    /// The start of a timer, for one agent at work.
    var since: Date?
    /// When the app last heard from the machines.
    var at = Date()
}

/// Light and Dark of internal/appui/tokens.go.
struct LiveCardColors {
    let ground, text, soft: Color
    private let need, work, fault, good: Color

    init(_ scheme: ColorScheme) {
        let dark = scheme == .dark
        func pick(_ light: UInt32, _ night: UInt32) -> Color {
            let v = dark ? night : light
            return Color(red: Double(v >> 16 & 0xff) / 255, green: Double(v >> 8 & 0xff) / 255, blue: Double(v & 0xff) / 255)
        }
        ground = pick(0xffffff, 0x242433)
        text = pick(0x191924, 0xeeeef2)
        soft = pick(0x50505c, 0xb8b8c5)
        need = pick(0xa04d12, 0xf5ab71)
        work = pick(0x795bce, 0xb8a1f5)
        fault = pick(0xb82a36, 0xf78a91)
        good = pick(0x226a3d, 0x78d694)
    }

    func of(_ mood: LiveCardState.Mood) -> Color {
        switch mood {
        case .works: work
        case .needs: need
        case .ended: good
        case .stopped: fault
        case .lost: soft
        }
    }
}

/// How long the agent works, or when the card was last right. iOS stops the app
/// soon after it leaves the screen, and the card stays. A timer has no width of its
/// own: without one, the Lock Screen draws an empty card. On a dimmed screen iOS
/// rounds a timer, and says "5 minutes" after 25 seconds, so the card says there
/// when the work started.
struct LiveCardTime: View {
    @Environment(\.isLuminanceReduced) private var dimmed
    let card: LiveCardState
    let old: Bool

    var body: some View {
        if old {
            Text("As of \(card.at.formatted(date: .omitted, time: .shortened))").fixedSize()
        } else if let since = card.since, dimmed {
            Text("Since \(since.formatted(date: .omitted, time: .shortened))").fixedSize()
        } else if let since = card.since {
            Text(since, style: .timer).monospacedDigit().multilineTextAlignment(.trailing).frame(width: 72, alignment: .trailing)
        }
    }
}

/// The card on the Lock Screen. It has the short words only, because a person
/// who has not unlocked the device can read it.
struct LiveCardView: View {
    @Environment(\.colorScheme) private var scheme
    let card: LiveCardState
    let old: Bool

    var body: some View {
        let colors = LiveCardColors(scheme)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Circle().fill(colors.of(old ? .lost : card.mood)).frame(width: 9, height: 9).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 1 }
                Text(card.title).font(.headline).foregroundStyle(colors.text).lineLimit(2)
                Spacer(minLength: 8)
                LiveCardTime(card: card, old: old).font(.subheadline).foregroundStyle(colors.soft).lineLimit(1)
            }
            if !card.short.isEmpty {
                Text(card.short).font(.subheadline).foregroundStyle(colors.soft).lineLimit(4).padding(.leading, 19)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
    }
}
