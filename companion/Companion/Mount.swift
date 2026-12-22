import Foundation
import Network
import idevice

/// Mounts the developer disk image on this phone, through the VPN, as a computer would.
/// It is installed as a "cryptex", which needs iOS 26.4 and stays after a restart.
enum Mount {
    /// The pairing file, made once on a Mac. Changing the passcode makes it invalid.
    static var pairingFile: URL { URL.documentsDirectory.appendingPathComponent("pairing.plist") }
    static var images: URL { Bundle.main.resourceURL!.appendingPathComponent("DDI/Restore") }

    enum State { case mounted, notMounted }

    /// Looks for the image's test service, as the computer does: after an iOS update an image could
    /// still be listed but not work.
    static func state() async throws -> State {
        try await session { _, handshake in
            var available = false
            try check(rsd_service_available(handshake, "com.apple.dt.testmanagerd.remote", &available))
            return available ? .mounted : .notMounted
        }
    }

    /// Installs the image. Call it only if its service is missing: it first removes an image that is
    /// listed, as that one doesn't work.
    static func mount() async throws {
        try await session { adapter, handshake in
            var assets: OpaquePointer?
            try check(cryptex1_assets_load(images.path, &assets))
            defer { cryptex1_assets_free(assets) }
            var old: UnsafeMutablePointer<InstalledCryptexC>?
            try check(cryptexd_installed_ddi(adapter, handshake, &old))
            if let old {
                defer { cryptexd_free_installed_cryptex(old) }
                var cryptexd: OpaquePointer?
                try check(cryptexd_connect_rsd(adapter, handshake, &cryptexd))
                try check(cryptexd_uninstall(cryptexd, old.pointee.identifier, old.pointee.version)) // frees cryptexd
            }
            try check(cryptexd_install_ddi(adapter, handshake, assets, nil))
        }
    }

    /// Opens a tunnel to this phone's developer services, does the work, and closes it.
    private static func session<T>(_ work: @escaping (OpaquePointer?, OpaquePointer?) throws -> T) async throws -> T {
        guard FileManager.default.fileExists(atPath: pairingFile.path) else { throw Failure("No pairing file yet. It is made once on a Mac.") }
        let port = await pairingPort()
        return try await Task.detached {
            var pairing: OpaquePointer?
            try check(rp_pairing_file_read(pairingFile.path, &pairing))
            defer { rp_pairing_file_free(pairing) }
            var addr = sockaddr_in()
            addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            addr.sin_family = sa_family_t(AF_INET)
            addr.sin_port = port.bigEndian
            inet_pton(AF_INET, "10.7.0.1", &addr.sin_addr)
            var adapter: OpaquePointer?, handshake: OpaquePointer?
            try withUnsafePointer(to: &addr) {
                try $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    try check(tunnel_create_rppairing($0, socklen_t(MemoryLayout<sockaddr_in>.size), "airswipe-setup", pairing, nil, nil, &adapter, &handshake))
                }
            }
            defer { rsd_handshake_free(handshake); adapter_free(adapter) }
            return try work(adapter, handshake)
        }.value
    }

    /// The phone announces its pairing service on the network; 49152 is the usual port.
    private static func pairingPort() async -> UInt16 {
        await withCheckedContinuation { done in
            var finished = false
            let b = NWBrowser(for: .bonjour(type: "_remotepairing._tcp", domain: nil), using: .tcp)
            func finish(_ p: UInt16) { guard !finished else { return }; finished = true; b.cancel(); done.resume(returning: p) }
            b.browseResultsChangedHandler = { results, _ in
                guard let r = results.first else { return }
                let c = NWConnection(to: r.endpoint, using: .tcp)
                c.stateUpdateHandler = { s in
                    if case .ready = s, case .hostPort(_, let port)? = c.currentPath?.remoteEndpoint { c.cancel(); finish(port.rawValue) }
                }
                c.start(queue: .main)
            }
            b.start(queue: .main)
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { finish(49152) }
        }
    }

    private static func check(_ e: UnsafeMutablePointer<IdeviceFfiError>?) throws {
        guard let e else { return }
        let message = e.pointee.message.map { String(cString: $0) } ?? "error \(e.pointee.code)"
        idevice_error_free(e)
        throw Failure(message)
    }
}
