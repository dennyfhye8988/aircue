import Security
import SwiftUI

/// The OpenAI key, kept in a Keychain group shared with the airswipe app, which reads it from there.
enum Key {
    static let group = Bundle.main.object(forInfoDictionaryKey: "AirswipeSharedKeychain") as! String
    private static let query: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: "airswipe", kSecAttrAccount: "openai", kSecAttrAccessGroup: group]

    static var saved: Bool { SecItemCopyMatching(query as CFDictionary, nil) == errSecSuccess }

    @discardableResult static func save(_ key: String) -> Bool {
        SecItemDelete(query as CFDictionary)
        let q = query.merging([kSecValueData: Data(key.utf8), kSecAttrAccessible: kSecAttrAccessibleWhenUnlockedThisDeviceOnly]) { $1 }
        return SecItemAdd(q as CFDictionary, nil) == errSecSuccess
    }

    static func delete() { SecItemDelete(query as CFDictionary) }
}

struct KeyField: View {
    @State private var text = ""
    @State private var saved = Key.saved
    @State private var failed = false

    var body: some View {
        VStack(spacing: 10) {
            Text(saved ? "OpenAI key saved" : "OpenAI key").font(.headline)
            SecureField(saved ? "Paste a new key to replace it" : "Paste your key", text: $text)
                .textFieldStyle(.roundedBorder).textContentType(.password).autocorrectionDisabled().textInputAutocapitalization(.never)
            HStack {
                Button("Save") {
                    failed = !Key.save(text.trimmingCharacters(in: .whitespacesAndNewlines)); text = ""; saved = Key.saved
                }.disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                if saved { Button("Remove", role: .destructive) { Key.delete(); saved = Key.saved } }
            }
            if failed { Text("Couldn't save the key.").foregroundStyle(.red) }
        }
    }
}
