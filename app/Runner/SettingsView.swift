import AuthenticationServices
import SwiftUI

/// What pays for the model, and the Shortcut for the Action button.
struct SettingsView: View {
    @ObservedObject var agent = Agent.shared
    @Environment(\.dismiss) private var dismiss
    @AppStorage("useKey") private var useKey = false
    @AppStorage("useClaude") private var useClaude = false
    @ObservedObject var claude = Claude.shared
    @State private var text = ""
    @State private var failed = false
    @State private var busy = false
    @State private var problem = ""
    @State private var welcome = false

    private var key: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var signedIn: Bool { agent.account?.signedIn == true }

    var body: some View {
        NavigationStack {
            Form {
                chatGPT
                claudeCode
                if [signedIn, agent.hasKey, Claude.signedIn || useClaude].filter({ $0 }).count > 1 {
                    Section {
                        Picker("Pay with", selection: Binding(get: { useClaude ? 2 : useKey || !signedIn ? 1 : 0 }, set: { useClaude = $0 == 2; if $0 != 2 { useKey = $0 == 1 } })) {
                            if signedIn { Text("ChatGPT plan").tag(0) }
                            if agent.hasKey { Text("OpenAI key").tag(1) }
                            if Claude.signedIn || useClaude { Text("Claude Code").tag(2) }
                        }
                        // The chat shows which one is used.
                        .onChange(of: useKey) { agent.objectWillChange.send() }
                        .onChange(of: useClaude) { agent.objectWillChange.send() }
                    }
                }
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
            // Not on the section: it would count for each of its rows.
            .sheet(isPresented: $claude.signingIn) {
                NavigationStack { ClaudeSignIn().toolbar { Button("Done") { claude.signingIn = false } } }
            }
            .navigationTitle("Settings").navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { dismiss() } }
            .alert("You're using your ChatGPT plan", isPresented: $welcome) { Button("Got it") {} } message: {
                Text("Tasks in airswipe use your ChatGPT plan. You can manage this in ChatGPT's settings.")
            }
        }
    }

    private var chatGPT: some View {
        Section {
            if signedIn {
                Text(agent.account?.email ?? "").foregroundStyle(.secondary)
                Link("Manage usage", destination: Login.usage)
                Button("Sign out", role: .destructive, action: signOut).disabled(busy)
            } else {
                Button(action: signIn) {
                    Text("Continue with ChatGPT").fontWeight(.semibold).frame(maxWidth: .infinity).padding(.vertical, 6)
                }
                .buttonStyle(.borderedProminent).tint(.black).foregroundStyle(.white).disabled(busy)
                if let email = agent.account?.email {
                    Button("Use another account") { Login.forget(); agent.account = nil; signIn() }.disabled(busy)
                    Text("Last used: \(email)").font(.footnote).foregroundStyle(.secondary)
                }
            }
            if !problem.isEmpty { Text(problem).foregroundStyle(.red) }
        } header: { Text("Use your ChatGPT plan") } footer: { Text("Tasks use what is included in your ChatGPT plan, instead of an OpenAI key that is billed separately.") }
    }

    private var claudeCode: some View {
        Section {
            switch claude.state {
            case .off: Button(Claude.signedIn ? "Start Claude Code" : "Set up Claude Code") { claude.open() }
            case .starting: HStack { ProgressView(); Text("Starting Linux…") }
            case .unsupported: Text("Needs iOS 27.").foregroundStyle(.secondary)
            case .missing: Button("Install Claude Code from Anthropic") { claude.install() }
            case .installing: HStack { ProgressView(); Text("Installing…") }
            case .signedOut:
                Button("Sign in to Claude Code") { claude.signIn(billing: false) }
                Button("Sign in with API billing") { claude.signIn(billing: true) }
            case .ready: Button("Sign out of Claude Code", role: .destructive) { claude.signOut() }
            }
            if !claude.problem.isEmpty { Text(claude.problem).font(.footnote).foregroundStyle(.red) }
        } header: { Text("Claude Code") } footer: {
            Text("Runs Claude Code, by Anthropic, on this phone. You sign in to it yourself, and use counts towards your own account. While it works, the microphone stays on so that iOS doesn't slow it down.")
        }
    }

    private func signIn() {
        busy = true; problem = ""
        Task {
            do {
                welcome = try await Login.shared.signIn { try await Browser.show($0) }
                useKey = false; useClaude = false
            } catch is CancellationError {} catch { problem = error.localizedDescription }
            agent.account = Login.saved
            busy = false
        }
    }

    private func signOut() {
        busy = true; problem = ""
        if agent.usesPlan { agent.stop() }
        Task {
            if !(await Login.shared.signOut()) { problem = "Signed out on this phone, but ChatGPT couldn't be told. You can disconnect airswipe in ChatGPT's settings." }
            agent.account = Login.saved
            busy = false
        }
    }
}

/// Safari's sign-in sheet. The app stays in front, so it can take the answer.
@MainActor final class Browser: NSObject, ASWebAuthenticationPresentationContextProviding {
    private var session: ASWebAuthenticationSession?
    private var waiting: CheckedContinuation<Void, Error>?

    /// Returns when the sheet has closed. Throws CancellationError if the owner closed it.
    static func show(_ url: URL) async throws {
        let b = Browser()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { c in
                b.waiting = c
                let s = ASWebAuthenticationSession(url: url, callback: .customScheme(Login.done)) { _, error in
                    let closed = (error as? ASWebAuthenticationSessionError)?.code == .canceledLogin
                    Task { @MainActor in b.end(closed ? CancellationError() : error) }
                }
                s.presentationContextProvider = b
                b.session = s
                if !s.start() { b.end(PhoneError.failed("couldn't open the sign-in page")) }
            }
        } onCancel: { Task { @MainActor in b.session?.cancel(); b.end(CancellationError()) } }
    }

    /// Only the first end counts: the sheet doesn't always say that it was cancelled.
    private func end(_ error: Error?) {
        if let error { waiting?.resume(throwing: error) } else { waiting?.resume() }
        waiting = nil
    }

    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        let all = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
        return all.first(where: \.isKeyWindow) ?? all.first ?? ASPresentationAnchor()
    }
}
