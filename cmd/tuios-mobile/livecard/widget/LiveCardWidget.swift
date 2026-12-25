import ActivityKit
import SwiftUI
import WidgetKit

@main
struct LiveCardBundle: WidgetBundle {
    var body: some Widget { LiveCardWidget() }
}

/// The Live Activity on the Lock Screen and in the Dynamic Island. A touch opens
/// the agent.
struct LiveCardWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: LiveCardAttributes.self) { context in
            LockScreen(card: context.state, old: context.isStale).widgetURL(live)
        } dynamicIsland: { context in
            let card = context.state
            let old = context.isStale
            let colors = LiveCardColors(.dark)
            let sign = Image(systemName: "terminal.fill").foregroundStyle(colors.of(old ? .lost : card.mood)).accessibilityLabel("tuios")
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) { sign.font(.title3).padding(.leading, 4) }
                DynamicIslandExpandedRegion(.trailing) {
                    LiveCardTime(card: card, old: old).font(.subheadline).foregroundStyle(colors.soft).padding(.trailing, 4)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(card.title).font(.headline).lineLimit(1)
                        Text(card.body).font(.subheadline).foregroundStyle(colors.soft).lineLimit(4)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 4)
                }
            } compactLeading: {
                sign
            } compactTrailing: {
                Text(old ? "Old" : card.chip).font(.caption).foregroundStyle(colors.text).lineLimit(1)
                    .minimumScaleFactor(0.7).frame(maxWidth: 38, alignment: .trailing)
            } minimal: {
                sign
            }
            .widgetURL(live)
        }
    }

    private let live = URL(string: "tuios://live")
}

private struct LockScreen: View {
    @Environment(\.colorScheme) private var scheme
    let card: LiveCardState
    let old: Bool

    var body: some View {
        LiveCardView(card: card, old: old).activityBackgroundTint(LiveCardColors(scheme).ground)
    }
}
