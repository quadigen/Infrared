import SwiftUI

struct ContentView: View {
    @State private var source = """
    print("Hello from Infrared on iOS")
    """
    @State private var output = "Ready"
    @State private var isRunning = false

    private var documentsDirectory: String {
        FileManager.default.urls(for: .documentDirectory, in: .userDomainMask).first!.path
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 12) {
                TextEditor(text: $source)
                    .font(.system(.body, design: .monospaced))
                    .padding(8)
                    .overlay {
                        RoundedRectangle(cornerRadius: 12)
                            .stroke(.secondary.opacity(0.25), lineWidth: 1)
                    }

                HStack {
                    Button {
                        runSource()
                    } label: {
                        Label("Run Luau", systemImage: "play.fill")
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isRunning)

                    Spacer()

                    if isRunning {
                        ProgressView()
                    }
                }

                ScrollView {
                    Text(output)
                        .font(.system(.footnote, design: .monospaced))
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .padding(12)
                }
                .frame(minHeight: 100, maxHeight: 160)
                .background(.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 12))
            }
            .padding()
            .navigationTitle("Infrared")
        }
    }

    private func runSource() {
        let program = source
        let directory = documentsDirectory
        isRunning = true
        output = "Running..."

        DispatchQueue.global(qos: .userInitiated).async {
            let result = program.withCString { sourcePointer in
                directory.withCString { directoryPointer in
                    guard let message = InfraredRunSource(
                        UnsafeMutablePointer(mutating: sourcePointer),
                        UnsafeMutablePointer(mutating: directoryPointer)
                    ) else {
                        return "Infrared returned no result."
                    }
                    defer { InfraredFreeString(message) }
                    return String(cString: message)
                }
            }

            DispatchQueue.main.async {
                output = result
                isRunning = false
            }
        }
    }
}
