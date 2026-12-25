import ActivityKit
import AppIntents
import SwiftUI
import WidgetKit

@main
struct LiveCardBundle: WidgetBundle {
    var body: some Widget { LiveCardWidget() }
}

/// The Live Activity on the Lock Screen and in the Dynamic Island. A touch opens
/// the agent, and a press on a button answers it.
struct LiveCardWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: LiveCardAttributes.self) { context in
            LockScreen(card: context.state, old: context.isStale).widgetURL(live)
        } dynamicIsland: { context in
            let card = context.state
            let place = LiveCardPlace(colors: LiveCardColors(.dark, grey: card.grey), card: card, old: context.isStale, full: true, island: true)
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) { LiveCardHead(place: place).padding(.leading, 6) }
                DynamicIslandExpandedRegion(.trailing) {
                    LiveCardTail(place: place).padding(.trailing, 6)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    LiveCardBody(place: place, head: false).dynamicTypeSize(...DynamicTypeSize.xxxLarge).padding(.horizontal, 6)
                }
            } compactLeading: {
                LiveCardMark(place: place, size: 22)
            } compactTrailing: {
                Text(LiveCardMark.chip(place)).font(.caption.weight(.semibold)).monospacedDigit().foregroundStyle(LiveCardMark.color(place))
                    .lineLimit(1).minimumScaleFactor(0.7).frame(maxWidth: 38, alignment: .trailing)
            } minimal: {
                LiveCardMark(place: place, size: 22)
            }
            .widgetURL(live)
        }
    }

    private let live = URL(string: "tuios://live")
}

/// The sign of the card where there is little room: the ring of the plan, a dot for
/// each agent, or Tilly.
struct LiveCardMark: View {
    let place: LiveCardPlace
    let size: CGFloat

    var body: some View {
        if let agent = place.card.agents.first {
            switch place.card.look {
            case .task: LiveCardRing(place: place, agent: agent, size: size, width: size > 30 ? 3.5 : 2.5)
            case .tilly: LiveCardFace().frame(width: size, height: size).accessibilityLabel("tuios")
            case .list: dots
            }
        } else {
            Image(systemName: "terminal.fill").foregroundStyle(Self.color(place)).accessibilityLabel("tuios")
        }
    }

    private var dots: some View {
        HStack(spacing: size > 30 ? 5 : 3) {
            ForEach(place.card.agents, id: \.self) { agent in
                Image(systemName: agent.state == .needs ? "exclamationmark.circle.fill" : agent.state == .ended ? "checkmark.circle.fill" : "circle.fill")
                    .font(.system(size: size * (agent.state == .works || agent.state == .lost ? 0.32 : 0.45))).foregroundStyle(place.color(agent))
            }
        }
        .accessibilityElement().accessibilityLabel(place.card.title)
    }

    static func color(_ place: LiveCardPlace) -> Color { place.colors.of(place.old ? .lost : place.card.mood) }

    static func chip(_ place: LiveCardPlace) -> String {
        if place.old { return "Old" }
        if place.card.look == .task, place.card.mood == .works, let plan = place.card.agents.first?.plan { return "\(max(plan.at, plan.done))/\(plan.total)" }
        return place.card.chip
    }
}

/// The left and the right of the camera in the large island.
struct LiveCardHead: View {
    let place: LiveCardPlace

    var body: some View {
        HStack(spacing: 7) {
            LiveCardMark(place: place, size: 32)
            if place.card.look != .list, let agent = place.card.agents.first {
                VStack(alignment: .leading, spacing: 0) {
                    Text(agent.name).font(.footnote.weight(.semibold)).foregroundStyle(place.colors.text)
                    Text(place.rest(agent)).font(.caption2).foregroundStyle(place.colors.soft)
                }
                .lineLimit(1).minimumScaleFactor(0.7)
            }
        }
        .frame(height: 34).dynamicTypeSize(...DynamicTypeSize.large)
    }
}

struct LiveCardTail: View {
    let place: LiveCardPlace

    var body: some View {
        Group {
            if place.card.look == .list, !place.old {
                Text(place.card.side).foregroundStyle(place.colors.soft).lineLimit(1).minimumScaleFactor(0.7)
            } else if let agent = place.card.agents.first {
                LiveCardTime(place: place, agent: agent)
            }
        }
        .font(.footnote).frame(height: 34).dynamicTypeSize(...DynamicTypeSize.large)
    }
}

struct LiveCardPress<Label: View>: View {
    let id: String, action: String
    @ViewBuilder let label: Label

    var body: some View {
        Button(intent: LiveCardAnswer(request: id, answer: action)) { label }.buttonStyle(.plain)
    }
}

private struct LockScreen: View {
    @Environment(\.colorScheme) private var scheme
    let card: LiveCardState
    let old: Bool

    var body: some View {
        LiveCardView(card: card, old: old).activityBackgroundTint(LiveCardColors(scheme, grey: card.grey).ground)
    }
}
