import SwiftUI

/// An empty app with the identifiers of the test build. Xcode makes the
/// provisioning profiles for it, and mygo build signs the test build with them.
@main
struct Phone: App {
    var body: some Scene { WindowGroup { Text("tuios test") } }
}
