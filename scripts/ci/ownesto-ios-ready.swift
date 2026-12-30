// Run on the macOS simulator host. Never write recognised screen content to CI logs.
import Foundation
import Vision

guard CommandLine.arguments.count == 2 else { exit(2) }
let image = URL(fileURLWithPath: CommandLine.arguments[1])
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.recognitionLanguages = ["en-US"]
do {
    try VNImageRequestHandler(url: image, options: [:]).perform([request])
} catch {
    exit(2)
}
let text = (request.results ?? [])
    .compactMap { $0.topCandidates(1).first?.string }
    .joined(separator: " ")
    .lowercased()
    .filter { $0.isLetter }
let entry = text.contains("emailorphonenumber")
let action = text.contains("sendsignincode")
exit(entry && action ? 0 : 1)
