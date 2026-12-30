import Foundation
import Vision

// The simulator can report a PID even when SpringBoard is still foreground.
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.recognitionLanguages = ["en-US"]
let handler = VNImageRequestHandler(url: URL(fileURLWithPath: CommandLine.arguments[1]), options: [:])
try handler.perform([request])
let words = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ").lowercased()
guard words.contains("welcome back") && words.contains("send code") else {
    exit(1)
}
print("Property Manager sign-in screen verified.")
