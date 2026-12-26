import SwiftUI

/// The colors, for light and dark. web/index.html has the same ones.
enum Look {
    private static func color(_ light: UInt32, _ dark: UInt32) -> Color {
        func ui(_ v: UInt32) -> UIColor { UIColor(red: CGFloat(v >> 16) / 255, green: CGFloat(v >> 8 & 255) / 255, blue: CGFloat(v & 255) / 255, alpha: 1) }
        return Color(UIColor { ui($0.userInterfaceStyle == .dark ? dark : light) })
    }
    static let ground = color(0xEDF2F2, 0x000000)
    static let surface = color(0xFFFFFF, 0x1C1C1E)
    static let track = color(0xDBE4E5, 0x1C1C1E)
    static let picked = color(0xFFFFFF, 0x48484A)
    static let line = color(0xDCE4E5, 0x38383A)
    static let ink = color(0x0D1B20, 0xF2F2F2)
    static let soft = color(0x4A5A60, 0xA1A1A6)
    /// On ink.
    static let onInk = color(0xFFFFFF, 0x000000)
    static let softOnInk = color(0xC9D5D8, 0x48484A)
    /// The microphone is on, and the button that sends a task.
    static let live = color(0xF2481B, 0xFF6A3D)
    /// The model is working.
    static let work = color(0x1F4BD8, 0x7598FF)
    /// A switch that is on. Its knob is always white.
    static let toggle = color(0x0D1B20, 0x5B7FF0)
    static let danger = color(0xB8300B, 0xFF8D69)
}

struct Filled: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration c: Configuration) -> some View {
        c.label.font(.headline).multilineTextAlignment(.center).foregroundStyle(Look.onInk).frame(maxWidth: .infinity, minHeight: 58)
            .background(Look.ink, in: .capsule).contentShape(.capsule).opacity(!enabled ? 0.4 : c.isPressed ? 0.75 : 1)
    }
}

struct Outlined: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration c: Configuration) -> some View {
        c.label.font(.headline).multilineTextAlignment(.center).foregroundStyle(Look.ink).frame(maxWidth: .infinity, minHeight: 58)
            .overlay { Capsule().strokeBorder(Look.ink, lineWidth: 1.5) }.contentShape(.capsule).opacity(!enabled ? 0.4 : c.isPressed ? 0.6 : 1)
    }
}

/// One of a few, side by side.
struct Segments<T: Hashable>: View {
    let label: String
    let all: [(T, String)]
    @Binding var picked: T
    var body: some View {
        HStack(spacing: 4) {
            ForEach(all, id: \.0) { value, name in
                Button { picked = value } label: {
                    Text(name).font(.callout.weight(.semibold)).foregroundStyle(Look.ink).frame(maxWidth: .infinity, minHeight: 48)
                        .background(picked == value ? Look.picked : .clear, in: .capsule).contentShape(.capsule)
                }
                .buttonStyle(.plain).accessibilityAddTraits(picked == value ? .isSelected : [])
            }
        }
        .padding(4).background(Look.track, in: .capsule).accessibilityElement(children: .contain).accessibilityLabel(label)
    }
}

/// A field with an outline.
struct Outline: ViewModifier {
    func body(content: Content) -> some View {
        content.foregroundStyle(Look.ink).padding(.horizontal, 20).frame(minHeight: 58)
            .background(Look.surface, in: .rect(cornerRadius: 18)).overlay { RoundedRectangle(cornerRadius: 18).strokeBorder(Look.ink, lineWidth: 1.5) }
    }
}

/// The rings around a fingertip. They show what airswipe does: at rest, hearing you, or swiping by itself.
struct Rings: View {
    enum Mode { case idle, listening, working, asking }
    var mode: Mode
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var motion = Motion()
    @State private var resting = true
    static let disc: CGFloat = 112

    private var tone: Color {
        switch mode { case .idle: Look.ink; case .listening: Look.live; case .working, .asking: Look.work }
    }

    var body: some View {
        TimelineView(.animation(paused: still || resting)) { t in
            Canvas { g, size in
                motion.step(to: mode, at: t.date, still: still)
                let scale = min(size.width / 390, size.height / 360, 1.15)
                g.translateBy(x: size.width / 2, y: size.height / 2)
                g.scaleBy(x: scale, y: scale)
                for i in (0..<Motion.count).reversed() {
                    let p = motion.ring(i)
                    if i == 0 { g.fill(p, with: .style(.foreground)) } else {
                        g.stroke(p, with: .style(.foreground.opacity(0.8 * (1 - Double(i) / 12.5))), lineWidth: 1.5)
                    }
                }
            }
            .foregroundStyle(tone)
        }
        .animation(.easeInOut(duration: 0.4), value: mode)
        .accessibilityHidden(true)
        .task(id: mode) {
            resting = false
            guard mode == .idle || mode == .asking else { return }
            // Nothing moves after this, so don't draw either.
            try? await Task.sleep(for: .seconds(1.5))
            if !Task.isCancelled { resting = true }
        }
    }

    /// Where the rings are. Drawing moves it on, so it isn't observed.
    @MainActor final class Motion {
        static let count = 12
        private struct Shape { var gap, voice, sweep: Double }
        private static func shape(_ m: Mode) -> Shape {
            switch m {
            case .idle, .asking: Shape(gap: 4, voice: 0, sweep: 0)
            case .listening: Shape(gap: 6, voice: 1, sweep: 0)
            case .working: Shape(gap: -3.4, voice: 0, sweep: 1)
            }
        }
        private var now = Motion.shape(.idle), t = 1.15, last: Date?, level = 0.0
        /// How loud it was, newest first, one every 1/60 s. Each ring hears it a little later, so the voice travels outwards.
        private var heard = [Double](repeating: 0, count: 48)

        func step(to mode: Mode, at date: Date, still: Bool) {
            let to = Self.shape(mode)
            if still { now = to; t = 1.15; heard = .init(repeating: 0.3, count: heard.count); last = nil; return }
            let dt = min(max(date.timeIntervalSince(last ?? date), 0), 0.05), k = 1 - exp(-dt * 7)
            last = date; t += dt
            now.gap += (to.gap - now.gap) * k; now.voice += (to.voice - now.voice) * k; now.sweep += (to.sweep - now.sweep) * k
            // Quick to rise and slow to fall, as an ear expects.
            let loud = Voice.loudness
            level += (loud - level) * (1 - exp(-dt * (loud > level ? 25 : 6)))
            for _ in 0..<Int((dt * 60).rounded()) { heard.insert(level, at: 0); heard.removeLast() }
        }

        func ring(_ i: Int) -> Path {
            let n = Double(i), v = now.voice * heard[i * 4]
            let r = Double(Rings.disc) / 2 + n * (now.gap + 4.6 * v) + (i == 0 ? 5 * v : 0)
            let a = t * 1.7 - n * 0.12
            let x = now.sweep * 112 * sin(a), y = -now.sweep * 46 * cos(2 * a)
            return Path { p in
                for k in 0..<72 {
                    let b = Double(k) / 72 * 2 * .pi
                    let w = 1 + 0.035 * v * n / 11 * (sin(3 * b + t + n * 0.2) + sin(5 * b - t * 0.8))
                    let point = CGPoint(x: x + r * w * cos(b), y: y + r * w * sin(b))
                    if k == 0 { p.move(to: point) } else { p.addLine(to: point) }
                }
                p.closeSubpath()
            }
        }
    }
}

/// A swipe, frozen: on the sign-in page.
struct Trail: View {
    var body: some View {
        Canvas { g, size in
            let s = size.width / 390
            for i in (0..<26).reversed() {
                let k = Double(i) / 25, r = (58 - k * 44) * s
                let c = CGPoint(x: (302 - k * 300) * s, y: size.height * 0.4 + (96 * sin(k * .pi * 0.9) + k * 40) * s)
                let p = Path(ellipseIn: CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r))
                if i == 0 { g.fill(p, with: .color(Look.live)) } else { g.stroke(p, with: .color(Look.live.opacity(0.85 - k * 0.65)), lineWidth: 1.5) }
            }
        }
        .accessibilityHidden(true)
    }
}
