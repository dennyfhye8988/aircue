import SwiftUI

struct Chat: View {
    @ObservedObject var agent = Agent.shared
    @ObservedObject var voice = Voice.shared
    @State private var text = ""
    @State private var reply = ""
    @State private var setup = false

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("airswipe").font(.headline)
                Spacer()
                if agent.running { Button("Stop", role: .destructive) { agent.stop() }.buttonStyle(.borderedProminent) }
                Button { voice.toggle() } label: { Image(systemName: voice.on ? "mic.fill" : "mic").font(.title2) }
                    .tint(voice.on ? .red : .accentColor)
                    .accessibilityLabel(voice.on ? "Stop listening" : "Listen")
                Button { setup = true } label: { Image(systemName: "gearshape").font(.title2) }.accessibilityLabel("Settings")
            }.padding()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        if agent.lines.isEmpty { Text("What should I do on this phone?").foregroundStyle(.secondary) }
                        ForEach(agent.lines) { row($0) }
                    }.padding(.horizontal)
                }
                .onChange(of: agent.lines.count) { if let l = agent.lines.last { proxy.scrollTo(l.id, anchor: .bottom) } }
            }
            if voice.on { Text(!voice.attentive ? "Microphone ready. Press the Action button to talk." : voice.hearing.isEmpty ? "Listening…" : voice.hearing).foregroundStyle(.secondary).padding(.horizontal) }
            if voice.refused {
                Text("airswipe may not use the microphone.").foregroundStyle(.secondary).padding(.horizontal)
                Button("Allow it in Settings") { UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!) }
            }
            if agent.limited {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Usage limit reached").font(.headline)
                    Text("Your ChatGPT plan, or the limit you set for airswipe in ChatGPT, is used up for now.").font(.footnote).foregroundStyle(.secondary)
                    Link("Manage usage", destination: Login.usage).buttonStyle(.borderedProminent)
                }
                .padding().frame(maxWidth: .infinity, alignment: .leading)
                .background(Color(.secondarySystemBackground), in: .rect(cornerRadius: 14)).padding(.horizontal)
            }
            if agent.ready {
                HStack {
                    TextField("Task", text: $text, axis: .vertical).textFieldStyle(.roundedBorder).lineLimit(1...4)
                    Button { agent.start(text.trimmingCharacters(in: .whitespacesAndNewlines)); text = "" } label: { Image(systemName: "arrow.up.circle.fill").font(.title) }
                        .accessibilityLabel("Start")
                        .disabled(agent.running || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }.padding()
                if agent.usesClaude { Text("Runs Claude Code").font(.footnote).foregroundStyle(.secondary).padding([.horizontal, .bottom]) }
                if agent.usesPlan {
                    HStack {
                        Text("Using ChatGPT plan").foregroundStyle(.secondary)
                        Spacer()
                        Link("Manage usage", destination: Login.usage)
                    }.font(.footnote).padding([.horizontal, .bottom])
                }
            } else {
                Button("Sign in or add a key") { setup = true }.buttonStyle(.borderedProminent).padding()
            }
        }
        .background(Color(.systemBackground))
        .sheet(isPresented: $setup) { SettingsView() }
        .alert("airswipe asks", isPresented: Binding(get: { agent.question != nil }, set: { _ in }), presenting: agent.question) { q in
            if q.yesNo {
                Button("Allow") { answer(q, "yes") }
                Button("Don't allow", role: .cancel) { answer(q, "no") }
            } else {
                TextField("Answer", text: $reply)
                Button("Answer") { answer(q, reply); reply = "" }
                Button("No answer", role: .cancel) { answer(q, nil) }
            }
        } message: { Text($0.text) }
    }

    private func answer(_ q: Question, _ a: String?) { agent.question = nil; q.answer(a) }

    @ViewBuilder private func row(_ l: Line) -> some View {
        switch l.kind {
        case .user: Text(l.text).padding(10).background(.blue, in: .rect(cornerRadius: 14)).foregroundStyle(.white).frame(maxWidth: .infinity, alignment: .trailing)
        case .agent: Text(l.text).padding(10).background(Color(.secondarySystemBackground), in: .rect(cornerRadius: 14))
        case .step: Text(l.text).font(.footnote).foregroundStyle(.secondary)
        case .problem: Text(l.text).foregroundStyle(.red)
        }
    }
}
