import SwiftUI
import XCTest

/// iOS lets only a test control other apps. This test shows the chat and never ends.
final class Main: XCTestCase {
    private var window: UIWindow?

    override func setUp() { continueAfterFailure = true }
    // A failed touch must not end the test, and with it the app.
    override func record(_ issue: XCTIssue) { Agent.record("XCTest: \(issue.compactDescription.prefix(160))") }

    @MainActor func testAirswipe() {
        Agent.record("test started")
        Phone.shortenWaits()
        Hand.size = UIScreen.main.bounds.size
        Agent.record("screen \(Hand.size)")
        takeKey()
        Hand.selfInFront = UIApplication.shared.applicationState == .active
        for (n, front) in [(UIApplication.didEnterBackgroundNotification, false), (UIApplication.didBecomeActiveNotification, true)] {
            NotificationCenter.default.addObserver(forName: n, object: nil, queue: nil) { _ in
                Hand.selfInFront = front
                Agent.record(front ? "in front" : "in the background")
            }
        }
        let task = ProcessInfo.processInfo.environment["AIRSWIPE_TASK"]
        var started = false, shot = false // for testing from a computer
        // XCTest starts the app in the background.
        if !Hand.selfInFront { _ = Phone.openApp(Hand.me) }
        while true {
            show()
            if let plan = ProcessInfo.processInfo.environment["AIRSWIPE_BENCH"], Hand.selfInFront, !started { started = true; Bench.run(plan) }
            if let steps = ProcessInfo.processInfo.environment["AIRSWIPE_STEPS"], Hand.selfInFront, !started { started = true; Bench.steps(steps) }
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
