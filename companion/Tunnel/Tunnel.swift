import NetworkExtension

/// A VPN that never leaves the phone. Packets to 10.7.0.1 come back as if from 10.7.0.1,
/// so the app can reach this phone's own developer services, which refuse connections from 127.0.0.1.
final class Tunnel: NEPacketTunnelProvider {
    override func startTunnel(options: [String: NSObject]?) async throws {
        let s = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "10.7.0.0")
        let v4 = NEIPv4Settings(addresses: ["10.7.0.0"], subnetMasks: ["255.255.255.255"])
        // Only the one made-up address goes through here; everything else, and Wi-Fi's own network, is untouched.
        v4.includedRoutes = [NEIPv4Route(destinationAddress: "10.7.0.1", subnetMask: "255.255.255.255")]
        v4.excludedRoutes = [.default()]
        s.ipv4Settings = v4
        try await setTunnelNetworkSettings(s)
        loop()
    }

    private func loop() {
        packetFlow.readPackets { [weak self] packets, protocols in
            guard let self else { return }
            let back = packets.map(Self.turned)
            self.packetFlow.writePackets(back, withProtocols: protocols)
            self.loop()
        }
    }

    /// Swaps the addresses. Their sum stays the same, so the checksums stay right.
    private static func turned(_ p: Data) -> Data {
        guard p.count >= 20, p[p.startIndex] >> 4 == 4 else { return p }
        var d = p
        let i = d.startIndex
        let src = d[(i + 12)..<(i + 16)], dst = d[(i + 16)..<(i + 20)]
        let me: [UInt8] = [10, 7, 0, 0], phone: [UInt8] = [10, 7, 0, 1]
        if Array(src) == me { d.replaceSubrange((i + 12)..<(i + 16), with: phone) }
        if Array(dst) == phone { d.replaceSubrange((i + 16)..<(i + 20), with: me) }
        return d
    }
}
