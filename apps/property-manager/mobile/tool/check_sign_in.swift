import Foundation
import Vision

// The simulator can report a PID even when SpringBoard is still foreground.
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.recognitionLanguages = ["en-US"]
let handler = VNImageRequestHandler(url: URL(fileURLWithPath: CommandLine.arguments[1]), options: [:])
try handler.perform([request])
let words = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ").lowercased()
let preview = CommandLine.arguments.dropFirst(2).first == "preview"
let expected = preview ? ["mandates", "overdue", "approvals"] : ["welcome back", "send code"]
guard expected.allSatisfy({ words.contains($0) }) else {
    exit(1)
}
print(preview ? "Preview dashboard verified." : "Property Manager sign-in screen verified.")
