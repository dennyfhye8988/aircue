import SwiftUI
import AVFoundation
import XCTest

/// iOS lets only a test control other apps. This test shows the chat and never ends.
final class Main: XCTestCase {
    private var window: UIWindow?

    override func setUp() { continueAfterFailure = true }
    // A failed touch must not end the test, and with it the app.
    override func record(_ issue: XCTIssue) { Agent.record("XCTest: \(issue.compactDescription.prefix(160))") }

    @MainActor func testAirswipe() {
        Agent.record("test started")
        if ProcessInfo.processInfo.environment["AIRSWIPE_KEYTEST"] != nil { Agent.record("key from the companion: \(Key.load() == "airswipe-shared-test"), any key: \(Key.load() != nil)") }
        for n in Phone.startupDone() { Agent.record("startup: \(n)") }
        Phone.shortenWaits()
        Hand.size = UIScreen.main.bounds.size
        Agent.record("screen \(Hand.size)")
        takeKey()
        Hand.selfInFront = UIApplication.shared.applicationState == .active
        for (n, front) in [(UIApplication.didEnterBackgroundNotification, false), (UIApplication.didBecomeActiveNotification, true)] {
            NotificationCenter.default.addObserver(forName: n, object: nil, queue: nil) { _ in
                Hand.selfInFront = front
                Agent.record(front ? "in front" : "in the background")
                // The key may have been entered in the companion app meanwhile.
                if front { Task { @MainActor in Agent.shared.hasKey = Key.load() != nil } }

            }
        }
        Voice.shared.serve()
        // For a computer, in place of WebDriverAgent.
        Server.shared.start()
        // Ask for the microphone now, while the app is in front.
        AVAudioApplication.requestRecordPermission { ok in Agent.record("microphone allowed: \(ok)") }
        let task = ProcessInfo.processInfo.environment["AIRSWIPE_TASK"]
        var started = false, shot = false // for testing from a computer
        // XCTest starts the app in the background.
        if !Hand.selfInFront { _ = Phone.openApp(Hand.me) }
        // airswipe://voice, from the Action button: listen. Opening the app from its icon doesn't.
        func links() {
            for url in Phone.takeLinks() {
                Agent.record("link \(url.scheme ?? "")://\(url.host ?? "")")
                guard url.host == "voice" else { continue }
                Task { @MainActor in
                    // The microphone can only start in front; a link brings the app there, maybe a moment later.
                    for _ in 0..<20 where !Hand.selfInFront { try? await Task.sleep(for: .milliseconds(100)) }
                    if Voice.shared.on { Voice.shared.attend() } else { await Voice.shared.start() }
                }
            }
        }
        NotificationCenter.default.addObserver(forName: Notification.Name("AirswipeLink"), object: nil, queue: .main) { _ in links() }
        links()
        while true {
            show()
            if let plan = ProcessInfo.processInfo.environment["AIRSWIPE_BENCH"], Hand.selfInFront, !started { started = true; Bench.run(plan) }
            if let steps = ProcessInfo.processInfo.environment["AIRSWIPE_STEPS"], Hand.selfInFront, !started { started = true; Bench.steps(steps) }
            if ProcessInfo.processInfo.environment["AIRSWIPE_SWITCHTEST"] != nil, Hand.selfInFront, !started {
                started = true
                Task.detached {
                    func call(_ path: String) async -> String {
                        guard let (d, _) = try? await URLSession.shared.data(from: URL(string: "http://127.0.0.1:8723\(path)")!) else { return "no answer" }
                        return String(decoding: d, as: UTF8.self)
                    }
                    // 1. From another app, the microphone can't start.
                    try? await Agent.phone { try Hand.open("com.apple.calculator") }
                    try? await Task.sleep(for: .seconds(1))
                    Agent.record("switch test: Calculator in front, /voice/on -> \(await call("/voice/on")), on \(await Voice.shared.on)")
                    // 2. As the Shortcut does: open the app, and call at once.
                    _ = Phone.openApp(Hand.me)
                    let a = Date()
                    let r = await call("/voice/on")
                    Agent.record("switch test: app just opened, /voice/on -> \(r) after \(Int(-a.timeIntervalSinceNow * 1000)) ms, on \(await Voice.shared.on), attentive \(await Voice.shared.attentive)")
                    // 3. Go elsewhere and listen.
                    try? await Agent.phone { try Hand.open("com.apple.calculator") }
                    let seen = Voice.lastLoud
                    try? await Task.sleep(for: .seconds(2))
                    Agent.record("switch test: sound in the background \(Voice.lastLoud > seen); speak now")
                    _ = await call("/voice/on")
                    for _ in 0..<25 {
                        Voice.loudest = -100
                        try? await Task.sleep(for: .seconds(1))
                        Agent.record("level \(Int(Voice.loudest)) dB, attentive \(await Voice.shared.attentive), heard: \(await Voice.shared.hearing.count) characters")
                    }
                    Agent.record("finished")
                }
            }
            if let name = ProcessInfo.processInfo.environment["AIRSWIPE_VOICEFILE"], Hand.selfInFront, !started {
                started = true
                Task { await Voice.shared.start(file: Agent.log.deletingLastPathComponent().appendingPathComponent(name)) }
            }
            if let task, Hand.selfInFront, !started { started = true; Agent.shared.start(task) }
            if ProcessInfo.processInfo.environment["AIRSWIPE_SHOT"] != nil, started, !Agent.shared.running, Hand.selfInFront, !shot {
                shot = true
                DispatchQueue.global().asyncAfter(deadline: .now() + 1) { try? Hand.jpeg().write(to: Agent.log.deletingLastPathComponent().appendingPathComponent("chat.jpg")) }
            }
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.25))
        }
    }

    @MainActor private func show() {
        guard window == nil, let scene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first else { return }
        let w = UIWindow(windowScene: scene)
        w.rootViewController = UIHostingController(rootView: Chat())
        w.windowLevel = .normal + 1
        w.makeKeyAndVisible()
        window = w
        Agent.record("chat shown")
    }

    /// A computer can leave the key in a file. Move it to the Keychain.
    @MainActor private func takeKey() {
        let file = Agent.log.deletingLastPathComponent().appendingPathComponent("openai.key")
        guard let key = try? String(contentsOf: file, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines) else { return }
        let saved = Key.save(key)
        try? FileManager.default.removeItem(at: file)
        Agent.shared.hasKey = Key.load() != nil
        Agent.record("key moved to the Keychain: \(saved)")
    }
}

