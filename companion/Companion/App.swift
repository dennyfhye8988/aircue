import AppIntents
import SwiftUI

/// The airswipe app on this phone is a test runner. This normal app does what a runner can't:
/// start it after a restart, and give it a Siri phrase.
@main struct CompanionApp: App {
    var body: some Scene { WindowGroup { Status() } }
}

enum Runner {
    /// Answers only while airswipe runs.
    static func running() async -> Bool {
        var r = URLRequest(url: URL(string: "http://127.0.0.1:8723/")!)
        r.timeoutInterval = 0.5
        guard let (d, _) = try? await URLSession.shared.data(for: r) else { return false }
        return String(decoding: d, as: UTF8.self) == "airswipe"
    }

    @MainActor static func open(listening: Bool) async -> Bool {
        await UIApplication.shared.open(URL(string: listening ? "airswipe://voice" : "airswipe://open")!)
    }
}

/// What happened, for checking from a computer: Documents/log.txt.
func note(_ s: String) {
    let line = "\(Date().formatted(.iso8601.time(includingFractionalSeconds: true))) \(s)\n"
    let url = URL.documentsDirectory.appendingPathComponent("log.txt")
    if let h = try? FileHandle(forWritingTo: url) { h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close() } else { try? line.write(to: url, atomically: true, encoding: .utf8) }
}

/// Gets airswipe going: the disk image it needs, then airswipe itself.
@MainActor final class Setup: ObservableObject {
    static let shared = Setup()
    @Published var mounted: Bool?
    @Published var busy: String?
    @Published var problem: String?

    /// Checks the disk image, mounts it if needed, and opens airswipe.
    func start(listening: Bool = false) async {
        guard busy == nil else { return }
        problem = nil
        let t = Date()
        do {
            if await Runner.running() == false {
                busy = "Connecting…"
                try await Loop.start()
                defer { Task { await Loop.stop() } }
                let state = try await Mount.state()
                note("disk image: \(state) after \(ms(t)) ms")
                if state == .notMounted {
                    busy = "Installing the disk image…"
                    try await install()
                    note("mounted after \(ms(t)) ms")
                }
                mounted = true
                await Loop.stop()
            }
            busy = "Opening airswipe…"
            if !(await Runner.open(listening: listening)) { throw Failure("iOS wouldn't open airswipe. Is it installed?") }
            note("opened airswipe after \(ms(t)) ms")
        } catch {
            problem = error.localizedDescription
            note("failed: \(error.localizedDescription)")
        }
        busy = nil
    }

    /// The install sometimes hangs, so it gets 15 seconds, then one more try on a new connection.
    private func install() async throws {
        for attempt in 1...2 {
            do { try await within(seconds: 15) { try await Mount.mount() }; break }
            catch is TimedOut where attempt == 1 { note("install hung, trying again") }
        }
        // Its services can take a moment to appear.
        for _ in 1...10 {
            if try await Mount.state() == .mounted { return }
            try await Task.sleep(for: .milliseconds(500))
        }
        throw Failure("The disk image was installed, but it doesn't work. Restart the iPhone and try again.")
    }

    /// Installs the disk image if it isn't there. This is all the app's button does.
    func installImage() async {
        guard busy == nil else { return }
        problem = nil
        let t = Date()
        do {
            busy = "Connecting…"
            try await Loop.start()
            if try await Mount.state() == .notMounted {
                busy = "Installing…"
                try await install()
                note("mounted after \(ms(t)) ms")
            } else { note("already mounted") }
            mounted = true
        } catch {
            problem = error.localizedDescription
            note("failed: \(error.localizedDescription)")
        }
        await Loop.stop()
        busy = nil
    }

    private func ms(_ t: Date) -> Int { Int(-t.timeIntervalSinceNow * 1000) }
}

struct TimedOut: Error {}

/// Runs work, but gives up after the time. A hung call keeps its thread, but the app goes on.
func within<T: Sendable>(seconds: Double, _ work: @escaping @Sendable () async throws -> T) async throws -> T {
    try await withThrowingTaskGroup(of: T.self) { g in
        g.addTask { try await work() }
        g.addTask { try await Task.sleep(for: .seconds(seconds)); throw TimedOut() }
        defer { g.cancelAll() }
        return try await g.next()!
    }
}

struct Status: View {
    @ObservedObject var setup = Setup.shared

    var body: some View {
        VStack(spacing: 24) {
            Spacer()
            Image(systemName: setup.mounted == true ? "checkmark.circle.fill" : "externaldrive.badge.plus")
                .font(.system(size: 64)).foregroundStyle(setup.mounted == true ? .green : .accentColor)
            Text(setup.mounted == true ? "Disk image installed" : "Install the disk image, so airswipe can run.")
                .multilineTextAlignment(.center).foregroundStyle(.secondary)
            Button { Task { await setup.installImage() } } label: {
                Text(setup.busy ?? "Install disk image").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent).controlSize(.large).disabled(setup.busy != nil)
            if let p = setup.problem { Text(p).foregroundStyle(.red).multilineTextAlignment(.center) }
            Spacer()
            KeyField()
            Spacer()
            // A Shortcut that opens airswipe listening, for the Action button. Shared from Shortcuts as an iCloud link.
            Link(destination: URL(string: "https://www.icloud.com/shortcuts/7fc9b64d2b8043c1839059ade260a0a8")!) {
                Label("Add the shortcut", systemImage: "plus.circle")
            }
            Text("Uses a VPN that never leaves this phone, for a few seconds.")
                .font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center)
        }
        .padding(32)
        .task {
            if ProcessInfo.processInfo.environment["SETUP_TEST"] == "install" { await setup.installImage() }
            if ProcessInfo.processInfo.environment["SETUP_TEST"] == "testkey" { note("test key saved: \(Key.save("airswipe-shared-test"))") }
            if ProcessInfo.processInfo.environment["SETUP_TEST"] == "nokey" { Key.delete(); note("test key removed, saved now: \(Key.saved)") }
        }
    }
}

struct Talk: AppIntent {
    static let title: LocalizedStringResource = "Talk to airswipe"
    static let description = IntentDescription("Opens airswipe and listens for a task.")
    static let supportedModes: IntentModes = .foreground

    @MainActor func perform() async throws -> some IntentResult {
        await Setup.shared.start(listening: true)
        if let p = Setup.shared.problem { throw Failure(p) }
        return .result()
    }
}

struct Shortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(intent: Talk(), phrases: ["Talk to \(.applicationName)", "Start \(.applicationName)"], shortTitle: "Talk to airswipe", systemImageName: "mic.fill")
    }
}
