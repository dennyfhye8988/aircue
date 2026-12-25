import Foundation

/// Does the simple steps before the model is asked: opens the app, taps by name and scrolls down, as long as OpenAI's Decisions API
/// is sure. It answers in about 0.2 s, but only picks from a list. It gets the names on the screen, no screenshot.
/// https://developers.openai.com/api/docs/guides/decisions   Needs an OpenAI key, also when the model runs on a ChatGPT plan.
enum Quick {
    static let sure = 0.8
    private static let scroll = "(scroll down)", done = "(the task is done)", other = "(none of these)", stay = "(stay in this app)"

    private static let apps = ["Settings": "com.apple.Preferences", "Clock": "com.apple.mobiletimer", "Calculator": "com.apple.calculator", "Notes": "com.apple.mobilenotes",
        "Reminders": "com.apple.reminders", "Calendar": "com.apple.mobilecal", "Safari": "com.apple.mobilesafari", "Messages": "com.apple.MobileSMS", "Mail": "com.apple.mobilemail",
        "Maps": "com.apple.Maps", "Camera": "com.apple.camera", "Photos": "com.apple.mobileslideshow", "Weather": "com.apple.weather", "App Store": "com.apple.AppStore",
        "Contacts": "com.apple.MobileAddressBook", "Phone": "com.apple.mobilephone", "Music": "com.apple.Music", "Files": "com.apple.DocumentsApp", "Health": "com.apple.Health",
        "Podcasts": "com.apple.podcasts", "Shortcuts": "com.apple.shortcuts", "Wallet": "com.apple.Passbook", "Find My": "com.apple.findmy", "Voice Memos": "com.apple.VoiceMemos"]

    private struct Choice { let value: String, confidence: Double, ms: Int }

    private static func ask(_ key: String, _ text: String, _ question: String, _ choices: [(String, String?)]) async throws -> Choice {
        var req = URLRequest(url: URL(string: "https://api.openai.com/v1/decisions")!, timeoutInterval: 3)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        let list: [JSON] = choices.map { v, about in about.map { ["value": v, "description": $0] } ?? ["value": v] }
        req.httpBody = try JSONSerialization.data(withJSONObject: ["model": "gpt-6-luna", "input": text,
            "questions": [["type": "choice", "name": "next", "instructions": question, "choices": list] as JSON]] as JSON, options: .sortedKeys)
        let began = Date()
        let (data, res) = try await URLSession.shared.data(for: req)
        let json = (try? JSONSerialization.jsonObject(with: data)) as? JSON ?? [:], code = (res as? HTTPURLResponse)?.statusCode ?? 0
        guard code == 200, let a = (json["answers"] as? [JSON])?.first, let v = a["choice"] as? String else {
            throw PhoneError.failed("Decisions gave no answer (HTTP \(code)): \(((json["error"] as? JSON)?["message"] as? String ?? "").prefix(200))")
        }
        return Choice(value: v, confidence: a["confidence"] as? Double ?? 0, ms: Int(-began.timeIntervalSinceNow * 1000))
    }

    /// What may be tapped without the model: no switches, and nothing that sends, buys or deletes.
    private static func names(_ s: Screen) -> [String] {
        var seen = Set<String>()
        return Array(s.elements.filter { [9, 20, 37, 42, 44, 45, 75].contains($0.type) && !$0.label.isEmpty && !Agent.dangerous($0.label) }
            .map(\.label).filter { seen.insert($0).inserted }.prefix(100))
    }

    /// Goes on until it isn't sure, the task seems done, or the owner says something. Returns what it did, for the model.
    static func go(_ task: String, _ stats: Agent.Stats) async throws -> [String] {
        guard let key = Key.load(.openai) else { return [] }
        var did: [String] = [], before = ""
        func note(_ s: String, _ from: Date) { stats.trace?.did(["quick: \(s)"], from: from) }
        func end(_ why: String) -> [String] { Agent.record("quick: \(did.count) steps, then the model: \(why)"); return did }
        do {
            do {
                let from = Date(), here = Hand.selfInFront ? nil : try await Agent.phone { try Hand.read() }
                let a = try await ask(key, "Task for an iPhone: \(task)\nApp in front: \(here?.app ?? "none")", "Which app must be open to do this task? Settings of the phone and of its apps are in Settings.",
                                      apps.keys.sorted().map { ($0, nil) } + [(other, "The task needs another app, or it isn't clear which.")] + (here == nil ? [] : [(stay, "The app in front is the right one.")]))
                Agent.record("quick: \(a.value) \(String(format: "%.2f", a.confidence)) in \(a.ms) ms")
                guard a.confidence >= sure, a.value != other else { return end("unsure of the app") }
                if let id = apps[a.value] {
                    try await Agent.phone { try Hand.open(id) }
                    did.append("opened \(a.value)"); note("open \(a.value)", from)
                }
            }
            var scrolls = 0
            steps: for _ in 0..<15 {
                let from = Date()
                var s = try await Agent.phone { try Hand.read() }
                var picked: (Choice, Screen)?
                // It picks while the screen is read again. The answer counts if the screen stayed the same.
                while picked == nil {
                    try Task.checkCancellation()
                    if -from.timeIntervalSinceNow > 2.5 { return end("the screen didn't change or settle") }
                    let now = s, all = names(now), past = did
                    if now.text == before || all.isEmpty { try await Task.sleep(for: .milliseconds(40)); s = try await Agent.phone { try Hand.read() }; continue }
                    async let answer = ask(key, "Task for the phone: \(task)\nDone so far: \(past.isEmpty ? "nothing" : past.joined(separator: ", then "))\n\(now.text)",
                                           "Which element must be tapped next on this screen to do the task? Don't repeat what was done.", all.map { ($0, nil) } + [
                        (scroll, "What is needed is not in the list, but probably further down this page."),
                        (done, "The screen already shows what the task asks for, or its result."),
                        (other, "The task needs something else than one tap, such as going back, typing, a switch or several keys.")])
                    async let again = Agent.phone { try Hand.read() }
                    let next = try await again
                    if next.text == now.text { picked = (try await answer, next) } else { _ = try? await answer }
                    s = next
                }
                guard let (a, screen) = picked else { break }
                Agent.record("quick: \(a.value.prefix(40)) \(String(format: "%.2f", a.confidence)) in \(a.ms) ms")
                let late = Voice.take()
                if !late.isEmpty { Voice.putBack(late); return end("the owner said something") }
                if a.value == done { return end("it seems done") }
                guard a.confidence >= sure, a.value != other else { return end("unsure") }
                before = screen.text
                if a.value == scroll {
                    scrolls += 1
                    guard scrolls <= 4, let p = screen.scroller else { return end("can't scroll further") }
                    try await Agent.phone { try Hand.scroll([p.bottom - p.top], x: p.x, top: p.top, bottom: p.bottom) }
                    did.append("scrolled down")
                } else {
                    scrolls = 0
                    guard case .one(let e) = screen.find(a.value), let p = screen.reach(e).point else { return end("\(a.value.prefix(40)) can't be tapped by name") }
                    // Several keys go faster in one reply of the model.
                    if screen.sameKeypad(e, e) { return end("it is a keypad") }
                    if stats.forbid?(e) == true { return end("not in this test") }
                    try Task.checkCancellation()
                    try await Agent.phone { try Hand.tap(p, hold: 0.03) }
                    did.append("tapped \(a.value)")
                }
                note(did.last!, from)
            }
            return end("enough steps")
        } catch is CancellationError { throw CancellationError() } catch {
            if Task.isCancelled { throw CancellationError() }
            return end(error.localizedDescription)
        }
    }
}
