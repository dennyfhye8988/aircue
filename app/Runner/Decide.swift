import Foundation

/// A test: OpenAI's Decisions API picks the next tap from the names on the screen, instead of a model that writes steps.
/// https://developers.openai.com/api/docs/guides/decisions   Started from a computer with AIRSWIPE_DECIDE. Needs the OpenAI key.
enum Decide {
    static let scroll = "(scroll down)", done = "(the task is done)", other = "(none of these)"
    struct Answer { var choice = "", confidence = 0.0, second = "", ms = 0, tokens = 0 }

    /// What can be tapped, without switches: this test changes nothing.
    static func names(_ s: Screen) -> [String] {
        var seen = Set<String>()
        return s.elements.filter { [9, 20, 37, 42, 44, 45, 75].contains($0.type) && !$0.label.isEmpty && !["Start", "Lap"].contains($0.label) }
            .map(\.label).filter { seen.insert($0).inserted }
    }

    static func ask(_ key: String, _ task: String, _ past: [String], _ s: Screen, image: String?, apps: [(String, String)] = []) async throws -> Answer {
        var content: [JSON] = [["type": "input_text", "text": """
            Task for the phone: \(task)
            Done so far: \(past.isEmpty ? "nothing" : past.joined(separator: ", then "))
            \(s.text)
            """]]
        if let image { content.append(["type": "input_image", "image_url": "data:image/jpeg;base64,\(image)"]) }
        let choices: [JSON] = apps.isEmpty ? names(s).map { ["value": $0] } + [
            ["value": scroll, "description": "What is needed is not in the list, but probably further down this page."],
            ["value": done, "description": "The screen already shows what the task asks for, or its result."],
            ["value": other, "description": "The task needs something else than a tap, such as going back or typing."],
        ] : apps.map { ["value": $0.0] }
        let body: JSON = ["model": "gpt-6-luna", "input": [["role": "user", "content": content] as JSON], "questions": [[
            "type": "choice", "name": "next", "choices": choices,
            "instructions": apps.isEmpty ? "Which element must be tapped next on this screen to do the task? Don't repeat what was done." : "Which app is needed for the task?",
        ] as JSON]]
        var req = URLRequest(url: URL(string: "https://api.openai.com/v1/decisions")!, timeoutInterval: 20)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        req.httpBody = try JSONSerialization.data(withJSONObject: body, options: .sortedKeys)
        let began = Date()
        let (data, res) = try await URLSession.shared.data(for: req)
        let ms = Int(-began.timeIntervalSinceNow * 1000)
        let json = (try? JSONSerialization.jsonObject(with: data)) as? JSON ?? [:]
        guard (res as? HTTPURLResponse)?.statusCode == 200, let a = (json["answers"] as? [JSON])?.first else {
            throw PhoneError.failed("Decisions: HTTP \((res as? HTTPURLResponse)?.statusCode ?? 0) \(((json["error"] as? JSON)?["message"] as? String ?? "").prefix(300))")
        }
        let all = (a["probabilities"] as? [JSON] ?? []).sorted { ($0["probability"] as? Double ?? 0) > ($1["probability"] as? Double ?? 0) }
        return Answer(choice: a["choice"] as? String ?? a["type"] as? String ?? "?", confidence: a["confidence"] as? Double ?? 0,
                      second: all.dropFirst().first.map { "\($0["value"] ?? "") \(String(format: "%.2f", $0["probability"] as? Double ?? 0))" } ?? "",
                      ms: ms, tokens: (json["usage"] as? JSON)?["input_tokens"] as? Int ?? 0)
    }

    static func run(_ plan: String) {
        guard let key = Key.load(.openai) else { return Agent.record("ended: no OpenAI key") }
        Task.detached {
            do {
                if plan.contains("same") { try await same(key) }
                if plan.contains("loop") { for round in 1...2 { for t in tasks { await loop(key, t, round) } } }
            } catch { Agent.record("decide: ended: \(error.localizedDescription)") }
            try? await Agent.phone { try Hand.open(Hand.me) }
            Agent.record("finished the comparison")
        }
    }

    // MARK: The same screens for both

    private static func same(_ key: String) async throws {
        let settings = "com.apple.Preferences", clock = "com.apple.mobiletimer", calc = "com.apple.calculator"
        let auto = "Check in Settings, under General > Keyboard, whether Auto-Capitalization is on. Don't change it."
        // App, what is tapped first, task, what was done, the right answers.
        let cases: [(String, [String], String, [String], [String])] = [
            (settings, [], "Open Settings and open General.", ["opened Settings"], ["General"]),
            (settings, [], auto, ["opened Settings"], ["General"]),
            (settings, [], "Check in the Camera settings whether the grid is on. Don't change it.", ["opened Settings"], ["Camera", scroll]),
            (settings, ["General"], auto, ["opened Settings", "tapped General"], ["Keyboard", scroll]),
            (settings, ["General", "Keyboard"], auto, ["opened Settings", "tapped General", "tapped Keyboard"], [done]),
            (clock, ["World Clock"], "Open the stopwatch in the Clock app, but don't start it.", ["opened Clock"], ["Stopwatch"]),
            (calc, [], "Use the Calculator app to work out 9 times 8.", ["opened Calculator", "tapped 9"], ["Multiply"]),
            (calc, [], "Use the Calculator app to work out 9 times 8.", ["opened Calculator", "tapped 9", "tapped Multiply", "tapped 8"], ["Equals"]),
        ]
        for (i, c) in cases.enumerated() {
            try await Agent.phone { try Bench.reset(c.0); try Hand.open(c.0) }
            let steps = Pixel.Runner()
            for name in c.1 { steps.add(.named(name)) }
            await steps.finished()
            _ = try await Agent.phone { try Hand.settled() }
            let (jpeg, screen) = try await Agent.phone { try Hand.look() }
            guard let s = screen else { continue }
            let image = jpeg.base64EncodedString()
            for (kind, picture) in [("text", nil), ("text+image", image)] as [(String, String?)] {
                var all: [Answer] = []
                for _ in 0..<4 { all.append(try await ask(key, c.2, c.3, s, image: picture)) }
                let ms = all.map(\.ms).sorted(), a = all[0]
                Agent.record("SAME \(i + 1) | decisions \(kind) | \(all.filter { c.4.contains($0.choice) }.count)/4 right | \(ms) ms | \(a.choice) \(String(format: "%.2f", a.confidence)) | then \(a.second) | \(a.tokens) tokens, \(names(s).count) names")
            }
            for m in ["gpt-6.1-terra", "gpt-6-luna"] {
                let model = Model(access: .key(key), setup: Setup(model: m, effort: "low", style: .listed)) { Agent.record($0) }
                let input: [JSON] = [["role": "user", "content": "Task: \(c.2)\n\nDone so far: \(c.3.joined(separator: ", then "))\n\nScreenshot now:"],
                    ["role": "user", "content": [["type": "input_image", "image_url": "data:image/jpeg;base64,\(image)", "detail": "original"], ["type": "input_text", "text": "Names on the screen: \(s.allNames)"]] as [JSON]]]
                var ms: [Int] = [], said: [String] = []
                for _ in 0..<2 {
                    let began = Date()
                    var first: JSON?
                    let r = try await model.next(input) { if first == nil { first = $0; ms.append(Int(-began.timeIntervalSinceNow * 1000)) } }
                    if first == nil { ms.append(Int(-began.timeIntervalSinceNow * 1000)) }
                    said.append(first.map { "\($0["do"] ?? "") \($0["name"] ?? $0["at"] ?? "")" } ?? r.calls.first?.name ?? "text")
                }
                Agent.record("SAME \(i + 1) | \(m) | \(ms) ms | \(said)")
            }
        }
    }

    // MARK: A loop

    struct Job { let name: String, app: String, task: String, end: String }
    static let tasks = [
        Job(name: "general", app: "com.apple.Preferences", task: "Open Settings and open General.", end: "About"),
        Job(name: "keyboard", app: "com.apple.Preferences", task: "Check in Settings, under General > Keyboard, whether Auto-Capitalization is on. Don't change it.", end: "Auto-Capitalization"),
        Job(name: "grid", app: "com.apple.Preferences", task: "Check in the Camera settings whether the grid is on. Don't change it.", end: "Grid"),
        Job(name: "stopwatch", app: "com.apple.mobiletimer", task: "Open the stopwatch in the Clock app, but don't start it.", end: "Lap"),
        Job(name: "times", app: "com.apple.calculator", task: "Use the Calculator app to work out 9 times 8.", end: "72"),
    ]
    static let apps = [("Settings", "com.apple.Preferences"), ("Clock", "com.apple.mobiletimer"), ("Calculator", "com.apple.calculator"), ("Notes", "com.apple.mobilenotes"),
                       ("Safari", "com.apple.mobilesafari"), ("Messages", "com.apple.MobileSMS"), ("Maps", "com.apple.Maps"), ("Camera", "com.apple.camera"), ("Calendar", "com.apple.mobilecal")]

    private static func loop(_ key: String, _ job: Job, _ round: Int) async {
        do {
            try await Agent.phone { try Bench.reset(job.app) }
            var past: [String] = [], waited = 0, log: [String] = []
            let began = Date()
            let start = Screen(app: "none yet", pid: 0, elements: [])
            let app = try await ask(key, job.task, [], start, image: nil, apps: apps)
            waited += app.ms; log.append("\(app.choice) \(app.ms) ms")
            guard let id = apps.first(where: { $0.0 == app.choice })?.1, id == job.app else { return Agent.record("LOOP \(round) \(job.name) | wrong app \(app.choice)") }
            try await Agent.phone { try Hand.open(id) }
            past.append("opened \(app.choice)")
            var before = "", why = "too many steps", s = start
            for _ in 0..<12 {
                // Until the screen has changed, and is the same twice.
                let from = Date()
                s = try await Agent.phone { try Hand.read() }
                while -from.timeIntervalSinceNow < 1.5 {
                    let next = try await Agent.phone { try Hand.read() }
                    let still = next.text == s.text
                    s = next
                    if still, s.text != before { break }
                }
                let a = try await ask(key, job.task, past, s, image: nil)
                waited += a.ms; log.append("\(a.choice) \(a.ms) ms \(String(format: "%.2f", a.confidence))")
                if a.choice == done { why = "done"; break }
                if a.choice == other || a.confidence < 0.3 { why = "unsure"; break }
                before = s.text
                if a.choice == scroll {
                    guard let p = s.scroller else { why = "nothing to scroll"; break }
                    try await Agent.phone { try Hand.scroll([p.bottom - p.top], x: p.x, top: p.top, bottom: p.bottom) }
                    past.append("scrolled down")
                } else {
                    let r = Pixel.Runner()
                    r.add(.named(a.choice))
                    await r.finished()
                    let said = r.report()
                    if !said.isEmpty { why = String(said.prefix(120)); break }
                    past.append("tapped \(a.choice)")
                }
            }
            let right = s.text.contains(job.end)
            Agent.record("LOOP \(round) \(job.name) | \(why), \(right ? "right" : "WRONG") screen | \(String(format: "%.1f", -began.timeIntervalSinceNow)) s, \(String(format: "%.1f", Double(waited) / 1000)) s of it Decisions | \(log.joined(separator: "; "))")
        } catch { Agent.record("LOOP \(round) \(job.name) | error: \(error.localizedDescription)") }
    }
}
