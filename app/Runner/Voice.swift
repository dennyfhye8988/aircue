import AVFoundation
import AudioToolbox
import Network
import Speech

/// Listens and turns speech into tasks, on the phone. While a task runs, what you say goes to the model as well.
@MainActor final class Voice: ObservableObject {
    static let shared = Voice()
    /// The microphone runs.
    @Published var on = false
    /// What is said becomes a task, or goes to the running one. Otherwise speech is ignored.
    @Published var attentive = false
    /// What is being heard right now, before it is sent.
    @Published var hearing = ""
    /// The person didn't allow the microphone. iOS never asks again, so only Settings can change it.
    @Published var refused = false
    private var asking = false

    private var engine: AVAudioEngine?
    private var analyzer: SpeechAnalyzer?
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var reading: Task<Void, Never>?
    private var done = "", partial = ""
    private var sentUpTo = CMTime.zero, lastEnd = CMTime.zero
    private var changed = Date(), heardAt = Date()

    /// Said while a task runs, for the model to read before its next turn.
    nonisolated(unsafe) private static var inbox: [String] = []
    private nonisolated static let lock = NSLock()
    nonisolated static func putBack(_ s: [String]) { lock.lock(); inbox = s + inbox; lock.unlock() }
    nonisolated static func take() -> [String] { lock.lock(); defer { inbox = []; lock.unlock() }; return inbox }

    nonisolated static func record(_ s: String) { Agent.record("voice: \(s)") }

    /// When the audio was last louder than quiet.
    nonisolated(unsafe) static var lastLoud = Date()
    nonisolated(unsafe) static var loudest = -100.0

    /// Notes whether the audio holds sound, from its level.
    nonisolated static func level(_ b: AVAudioPCMBuffer) {
        guard let d = b.floatChannelData?[0], b.frameLength > 0 else { return }
        var sum: Float = 0
        for i in 0..<Int(b.frameLength) { sum += d[i] * d[i] }
        let db = 10 * log10(Double(sum) / Double(b.frameLength) + 1e-12)
        loudest = max(loudest, db)
        if db > -45 { lastLoud = Date() }
    }
    func toggle() { if on { stop() } else { Task { await start() } } }

    /// Listens to the next request. Returns false if the microphone is off, which only the app in front can change.
    @discardableResult func attend() -> Bool {
        guard on else { return false }
        attentive = true
        done = ""; partial = ""; sentUpTo = lastEnd; heardAt = Date()
        AudioServicesPlaySystemSound(1113)
        Self.record("attentive")
        return true
    }

    /// Back to ignoring speech, with the microphone still on.
    func rest() {
        guard attentive else { return }
        attentive = false
        done = ""; partial = ""; hearing = ""
        AudioServicesPlaySystemSound(1057)
        Self.record("resting")
    }

    /// A task asked by voice ended.
    func taskEnded() { heardAt = Date() }

    /// Asks for the microphone the first time voice is used, so that someone who never uses it isn't asked.
    private func microphoneAllowed() async -> Bool {
        if AVAudioApplication.shared.recordPermission == .undetermined {
            // iOS only shows its question over the app in front.
            guard Hand.selfInFront else { Self.record("can't ask for the microphone in the background"); return false }
            asking = true
            let ok = await AVAudioApplication.requestRecordPermission()
            asking = false
            Self.record("microphone allowed: \(ok)")
        }
        refused = AVAudioApplication.shared.recordPermission == .denied
        return AVAudioApplication.shared.recordPermission == .granted
    }

    /// source: an audio file to play in as if spoken, for tests. Without it, the microphone.
    func start(file: URL? = nil) async {
        guard !on, !asking else { return }
        if file == nil { guard await microphoneAllowed() else { return } }
        on = true
        attentive = true
        do {
            let locale = await DictationTranscriber.supportedLocale(equivalentTo: Locale(identifier: "en-US")) ?? Locale(identifier: "en-US")
            // The keyboard's dictation, made for short things said to the phone.
            let transcriber = DictationTranscriber(locale: locale, contentHints: [.shortForm], transcriptionOptions: [.punctuation], reportingOptions: [.volatileResults, .frequentFinalization], attributeOptions: [])
            if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
                Self.record("downloading the speech model")
                try await request.downloadAndInstall()
            }
            guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else { throw PhoneError.failed("no audio format") }
            let (stream, input) = AsyncStream<AnalyzerInput>.makeStream()
            self.input = input
            let analyzer = SpeechAnalyzer(modules: [transcriber])
            self.analyzer = analyzer
            try await analyzer.start(inputSequence: stream)
            reading = Task { [weak self] in
                do {
                    for try await r in transcriber.results { self?.heard(String(r.text.characters), final: r.isFinal, range: r.range) }
                } catch { Self.record("results ended: \(error.localizedDescription)") }
            }
            // The page of Claude Code must record first. See Claude.record.
            if file == nil, Agent.shared.usesClaude { await Claude.shared.record() }
            guard self.analyzer === analyzer else { return } // stopped meanwhile
            if let file { try feed(file, format: format) } else { try listen(format: format) }
            changed = Date(); heardAt = Date(); done = ""; partial = ""
            AudioServicesPlaySystemSound(1113)
            Self.record("listening (\(locale.identifier))")
            Task { await watch() }
        } catch {
            Self.record("could not start: \(error.localizedDescription)")
            stop()
        }
    }

    func stop() {
        guard on else { return }
        on = false; attentive = false
        engine?.stop(); engine?.inputNode.removeTap(onBus: 0); engine = nil
        input?.finish(); input = nil
        reading?.cancel(); reading = nil
        if !Agent.shared.running { Claude.shared.quiet() }
        let a = analyzer; analyzer = nil
        Task { await a?.cancelAndFinishNow() }
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        hearing = ""
        AudioServicesPlaySystemSound(1114)
        Self.record("stopped listening")
    }

    private func listen(format: AVAudioFormat) throws {
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .default, options: [.mixWithOthers, .defaultToSpeaker, .allowBluetoothHFP])
        try session.setActive(true)
        watchSession()
        try startEngine(format)
    }

    private func startEngine(_ format: AVAudioFormat) throws {
        let engine = AVAudioEngine()
        let mic = engine.inputNode.outputFormat(forBus: 0)
        Self.record("microphone format \(Int(mic.sampleRate)) Hz, \(mic.channelCount) ch")
        let input = self.input
        var convert: AVAudioConverter?
        var seen: AVAudioFormat?
        engine.inputNode.installTap(onBus: 0, bufferSize: 2048, format: nil) { buffer, _ in
            if seen != buffer.format {
                Self.record("audio arrives as \(Int(buffer.format.sampleRate)) Hz, \(buffer.format.channelCount) ch")
                seen = buffer.format
                convert = AVAudioConverter(from: buffer.format, to: format)
            }
            Self.level(buffer)
            guard let c = convert, let out = Self.converted(buffer, c, format) else { return }
            input?.yield(AnalyzerInput(buffer: out))
        }
        engine.prepare()
        try engine.start()
        self.engine = engine
        self.format = format
    }

    private var format: AVAudioFormat?
    private var watching = false
    private func watchSession() {
        guard !watching else { return }
        watching = true
        let c = NotificationCenter.default
        c.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { n in
            let t = (n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt).flatMap(AVAudioSession.InterruptionType.init)
            Self.record("audio interrupted: \(t == .began ? "began" : "ended")")
            Task { @MainActor in await Voice.shared.recover() }
        }
        c.addObserver(forName: AVAudioSession.routeChangeNotification, object: nil, queue: .main) { n in
            let r = (n.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt) ?? 0
            let i = AVAudioSession.sharedInstance().currentRoute.inputs.first?.portType.rawValue ?? "none"
            Self.record("audio route changed (reason \(r)), input \(i), \(Int(AVAudioSession.sharedInstance().sampleRate)) Hz")
        }
        c.addObserver(forName: .AVAudioEngineConfigurationChange, object: nil, queue: .main) { _ in
            Task { @MainActor in
                let v = Voice.shared
                Self.record("audio setup changed, restarting the microphone")
                guard v.on, let f = v.format, v.engine != nil else { return }
                v.engine?.inputNode.removeTap(onBus: 0); v.engine?.stop(); v.engine = nil
                do { try v.startEngine(f) } catch { Self.record("restart failed: \(error.localizedDescription)") }
            }
        }
    }

    private var recovering = false
    /// Another recording, a call or Siri took the microphone. Takes it back as soon as iOS allows it.
    private func recover() async {
        guard !recovering, engine != nil, let f = format else { return }
        recovering = true
        defer { recovering = false }
        for wait in [0.3, 0.5, 1, 2, 4, 8, 15, 30, 60] {
            try? await Task.sleep(for: .seconds(wait))
            guard on, engine != nil else { return }
            engine?.inputNode.removeTap(onBus: 0); engine?.stop()
            do {
                try AVAudioSession.sharedInstance().setActive(true)
                try startEngine(f)
                return Self.record("the microphone is back")
            } catch { Self.record("no microphone yet: \(error.localizedDescription)") }
        }
        Self.record("gave up on the microphone")
        stop()
    }

    /// Plays a file in at its real speed, as a test of the whole path.
    private func feed(_ url: URL, format: AVAudioFormat) throws {
        let file = try AVAudioFile(forReading: url)
        guard let convert = AVAudioConverter(from: file.processingFormat, to: format) else { throw PhoneError.failed("can't convert the file") }
        let input = self.input
        Task.detached {
            let chunk = AVAudioFrameCount(file.processingFormat.sampleRate / 10)
            while let b = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: chunk), (try? file.read(into: b, frameCount: chunk)) != nil, b.frameLength > 0 {
                Self.level(b)
                if let out = Self.converted(b, convert, format) { input?.yield(AnalyzerInput(buffer: out)) }
                try? await Task.sleep(for: .milliseconds(100))
            }
            // Silence after the file, so the last words end.
            if let quiet = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(format.sampleRate / 10)) {
                quiet.frameLength = quiet.frameCapacity
                for _ in 0..<30 { input?.yield(AnalyzerInput(buffer: quiet)); try? await Task.sleep(for: .milliseconds(100)) }
            }
            Self.record("file played")
        }
    }

    private nonisolated static func converted(_ b: AVAudioPCMBuffer, _ c: AVAudioConverter, _ f: AVAudioFormat) -> AVAudioPCMBuffer? {
        let frames = AVAudioFrameCount(Double(b.frameLength) * f.sampleRate / b.format.sampleRate) + 16
        guard let out = AVAudioPCMBuffer(pcmFormat: f, frameCapacity: frames) else { return nil }
        var given = false
        var error: NSError?
        c.convert(to: out, error: &error) { _, status in
            if given { status.pointee = .noDataNow; return nil }
            given = true; status.pointee = .haveData; return b
        }
        return error == nil && out.frameLength > 0 ? out : nil
    }

    private func heard(_ text: String, final: Bool, range: CMTimeRange) {
        // Words already sent can be finalized again later.
        guard CMTimeCompare(range.start, sentUpTo) >= 0 else { return }
        guard attentive else { sentUpTo = CMTimeMaximum(sentUpTo, range.end); lastEnd = CMTimeMaximum(lastEnd, range.end); return }
        // Noise can come out as only dots.
        let words = text.unicodeScalars.contains { CharacterSet.alphanumerics.contains($0) }
        if final { if words { done += (done.isEmpty || done.hasSuffix(" ") || text.hasPrefix(" ") ? "" : " ") + text }; partial = "" } else { partial = words ? text : "" }
        if final { Self.record("final: \"\(text)\"") }
        lastEnd = CMTimeMaximum(lastEnd, range.end)
        changed = Date(); heardAt = Date()
        hearing = (done + partial).trimmingCharacters(in: .whitespaces)
    }

    /// A pause ends what was said. Long quiet without a task ends listening.
    private func watch() async {
        while on {
            try? await Task.sleep(for: .milliseconds(100))
            let text = (done + partial).trimmingCharacters(in: .whitespacesAndNewlines)
            // A pause in the sound ends what was said. Then the last words are made final.
            if attentive, !text.isEmpty, -Self.lastLoud.timeIntervalSinceNow > 0.6 {
                try? await analyzer?.finalize(through: nil)
                try? await Task.sleep(for: .milliseconds(150))
                let all = (done + partial).trimmingCharacters(in: .whitespacesAndNewlines)
                done = ""; partial = ""; sentUpTo = lastEnd; hearing = ""
                send(all)
            }
            // Nothing more said, and no task: stop listening to speech, but keep the microphone ready.
            if attentive, !Agent.shared.running, -heardAt.timeIntervalSinceNow > 10 { rest() }
        }
    }

    private func send(_ text: String) {
        Self.record("heard \"\(text)\" (\(text.count) characters, \(Int(-Self.lastLoud.timeIntervalSinceNow * 1000)) ms after the sound ended (loudest \(Int(Self.loudest)) dB))")
        AudioServicesPlaySystemSound(1519)
        let words = text.lowercased().trimmingCharacters(in: .punctuationCharacters.union(.whitespaces))
        // "Stop" ends everything: the task, the microphone and the app, with its "Automation Running".
        if ["stop", "stop it", "quit", "close"].contains(words) {
            Agent.shared.stop()
            stop()
            Self.record("closing the app")
            Task { try? await Task.sleep(for: .milliseconds(400)); exit(0) }
            return
        }
        // These only end the task.
        if ["cancel", "never mind"].contains(words) {
            if Agent.shared.running { Agent.shared.stop() } else { rest() }
            return
        }
        if Agent.shared.running {
            Self.lock.lock(); Self.inbox.append(text); Self.lock.unlock()
            Agent.shared.add(.user, text)
        } else {
            Agent.shared.start(text, byVoice: true)
        }
    }

    // MARK: A switch for Shortcuts

    private var listener: NWListener?

    /// Shortcuts can call http://127.0.0.1:8723/voice without leaving the app you are in. Only this phone can reach it.
    func serve() {
        let p = NWParameters.tcp
        p.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: 8723)
        guard let l = try? NWListener(using: p) else { return Self.record("no switch for Shortcuts") }
        l.newConnectionHandler = { c in
            c.start(queue: .main)
            c.receive(minimumIncompleteLength: 1, maximumLength: 4096) { data, _, _, _ in
                let line = String(decoding: data ?? Data(), as: UTF8.self).split(separator: "\r\n").first ?? ""
                // Answers "off" when the microphone is off, so the Shortcut can open the app to start it.
                func answer(_ body: String) {
                    let reply = "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: \(body.utf8.count)\r\nConnection: close\r\n\r\n\(body)"
                    c.send(content: Data(reply.utf8), completion: .contentProcessed { _ in c.cancel() })
                }
                guard line.hasPrefix("GET /voice") else { return answer("airswipe") }
                Task { @MainActor in
                    let v = Voice.shared
                    Self.record("called from Shortcuts")
                    if line.hasPrefix("GET /voice/off") { v.stop(); return answer("off") }
                    if line.hasPrefix("GET /voice/on") {
                        if !v.on {
                            // Called right after the Shortcut opened the app, which may not be in front yet.
                            for _ in 0..<20 where !Hand.selfInFront { try? await Task.sleep(for: .milliseconds(100)) }
                            await v.start()
                            return answer(v.on ? "listening" : "off")
                        }
                        v.attend()
                        return answer("listening")
                    }
                    if !v.on { return answer("off") }
                    if v.attentive, !Agent.shared.running { v.rest(); return answer("resting") }
                    v.attend()
                    answer("listening")
                }
            }
        }
        l.start(queue: .main)
        listener = l
    }
}
