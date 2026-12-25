import SwiftUI
import WidgetKit

/// An empty widget, for the profile of the widget that draws the Live Activity.
@main
struct Card: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "none", provider: Never_()) { _ in EmptyView() }
    }
}

struct Never_: TimelineProvider {
    struct Entry: TimelineEntry { let date = Date() }
    func placeholder(in context: Context) -> Entry { Entry() }
    func getSnapshot(in context: Context, completion: @escaping (Entry) -> Void) { completion(Entry()) }
    func getTimeline(in context: Context, completion: @escaping (Timeline<Entry>) -> Void) { completion(Timeline(entries: [Entry()], policy: .never)) }
}
