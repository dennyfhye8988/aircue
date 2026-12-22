import SwiftUI

/// The OpenAI key, and the Shortcut for the Action button.
struct SettingsView: View {
    @ObservedObject var agent = Agent.shared
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var failed = false

    private var key: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            Form {
                Section(agent.hasKey ? "OpenAI key: saved" : "OpenAI key") {
                    SecureField(agent.hasKey ? "Paste a new key to replace it" : "Paste your key", text: $text)
                        .textContentType(.password).autocorrectionDisabled().textInputAutocapitalization(.never)
                    Button("Save") {
                        failed = !Key.save(key)
                        agent.hasKey = Key.load() != nil
                        if !failed { text = "" }
                    }.disabled(key.isEmpty)
                    if agent.hasKey { Button("Remove", role: .destructive) { Key.delete(); agent.hasKey = Key.load() != nil } }
                    if failed { Text("Couldn't save the key.").foregroundStyle(.red) }
                }
                Section {
                    // Opens airswipe://voice. Shared from Shortcuts as an iCloud link.
                    Link(destination: URL(string: "https://www.icloud.com/shortcuts/7fc9b64d2b8043c1839059ade260a0a8")!) {
                        Label("Add the shortcut", systemImage: "plus.circle")
                    }
                } footer: { Text("Opens airswipe and listens. Use it with the Action button, or say its name to Siri.") }
            }
            .navigationTitle("Settings").navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { dismiss() } }
        }
    }
}
