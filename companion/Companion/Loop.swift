import Network
import NetworkExtension

/// The VPN that lets this app reach the phone's own developer services, at 10.7.0.1.
enum Loop {
    static func manager() async throws -> NETunnelProviderManager {
        let all = try await NETunnelProviderManager.loadAllFromPreferences()
        if let m = all.first { return m }
        let m = NETunnelProviderManager()
        let p = NETunnelProviderProtocol()
        p.providerBundleIdentifier = Bundle.main.bundleIdentifier! + ".tunnel"
        p.serverAddress = "This iPhone only"
        m.protocolConfiguration = p
        m.localizedDescription = "airswipe (on this phone)"
        m.isEnabled = true
        try await m.saveToPreferences()
        try await m.loadFromPreferences()
        return m
    }

    /// Starts it and waits until it is up.
    static func start() async throws {
        let m = try await manager()
        if !m.isEnabled { m.isEnabled = true; try await m.saveToPreferences(); try await m.loadFromPreferences() }
        if m.connection.status == .connected { return }
        try m.connection.startVPNTunnel()
        for _ in 0..<50 where m.connection.status != .connected { try await Task.sleep(for: .milliseconds(100)) }
        guard m.connection.status == .connected else { throw Failure("The VPN didn't start.") }
    }

    static func stop() async { (try? await manager())?.connection.stopVPNTunnel() }

    /// Whether something answers on this phone at the port, through the VPN.
    static func answers(port: UInt16) async -> Bool {
        await withCheckedContinuation { done in
            let c = NWConnection(host: "10.7.0.1", port: NWEndpoint.Port(rawValue: port)!, using: .tcp)
            var finished = false
            func finish(_ ok: Bool) { guard !finished else { return }; finished = true; c.cancel(); done.resume(returning: ok) }
            c.stateUpdateHandler = { s in
                switch s {
                case .ready: finish(true)
                case .failed, .waiting: finish(false)
                default: break
                }
            }
            c.start(queue: .main)
            DispatchQueue.main.asyncAfter(deadline: .now() + 2) { finish(false) }
        }
    }
}

struct Failure: LocalizedError {
    let errorDescription: String?
    init(_ s: String) { errorDescription = s }
}
