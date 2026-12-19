import SwiftUI
import Observation

@Observable final class SettingsNavigation {
    var request = "pending"
}

@main struct Fixture: App {
    @State var navigation = SettingsNavigation()
    var body: some Scene {
        Settings {
            SettingsRoot()
        }
    }
}

struct SettingsRoot: View {
    var body: some View {
        content
    }
    @ViewBuilder private var content: some View {
        SettingsView()
    }
}

struct SettingsView: View {
    @Environment(SettingsNavigation.self) private var navigation
    var body: some View {
        Text("🪟 " + navigation.request + navigation.request)
    }
}

#Preview {
    SettingsView().environment(SettingsNavigation())
}
