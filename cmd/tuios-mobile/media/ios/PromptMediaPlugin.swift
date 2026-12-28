import Foundation
import ImageIO
import UIKit
import UniformTypeIdentifiers

/// Makes a small PNG of a picture in any format the system reads, such as
/// HEIC, turned upright and without its metadata. Says what the clipboard
/// holds, and copies it into files.
final class PromptMediaPlugin: MyGoPlugin {
    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "decode": break
        case "clip":
            reply(.success(["kind": clipKind()]))
            return
        case "paste":
            pasteFiles(reply)
            return
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
            return
        }
        let path = args["path"] as? String ?? "", output = args["output"] as? String ?? ""
        let side = args["side"] as? Int ?? 0
        DispatchQueue.global(qos: .userInitiated).async {
            reply(shrink(path, to: output, side: side) ? .success(true) : .failure(PluginFailure("DecodeFailed")))
        }
    }
}

/// What the clipboard holds. The kinds alone make the system ask nothing.
private func clipKind() -> String {
    let board = UIPasteboard.general
    if board.hasImages { return "picture" }
    return board.itemProviders.contains(where: isFile) ? "file" : ""
}

private func firstType(of provider: NSItemProvider, _ fits: (UTType) -> Bool) -> String? {
    provider.registeredTypeIdentifiers.first { UTType($0).map(fits) ?? false }
}

private func dataType(of provider: NSItemProvider) -> String? {
    firstType(of: provider) { $0.conforms(to: .data) && !$0.conforms(to: .url) }
}

/// Whether provider is a file. Copied words and links have the types of text and
/// of addresses too, but no file behind them.
private func isFile(_ provider: NSItemProvider) -> Bool {
    if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) { return true }
    guard dataType(of: provider) != nil else { return false }
    if provider.hasRepresentationConforming(toTypeIdentifier: UTType.data.identifier, fileOptions: .openInPlace) { return true }
    return firstType(of: provider) { $0.conforms(to: .text) || $0.conforms(to: .url) } == nil
}

/// Copies the pictures of the clipboard when it has some, and else its files. A
/// picture often comes with its address or a text, which are left out.
private func pasteFiles(_ reply: @escaping PluginReply) {
    let board = UIPasteboard.general
    let pictures = board.hasImages
    let providers = board.itemProviders
    let base = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    let group = DispatchGroup()
    let lock = NSLock()
    var paths = [String?](repeating: nil, count: providers.count)

    func keep(_ url: URL, at i: Int) -> Bool {
        let dir = base.appendingPathComponent(String(i))
        let to = dir.appendingPathComponent(url.lastPathComponent)
        guard (try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)) != nil,
              (try? FileManager.default.copyItem(at: url, to: to)) != nil
        else { return false }
        lock.lock()
        paths[i] = to.path
        lock.unlock()
        return true
    }

    func load(_ type: String?, of provider: NSItemProvider, at i: Int) {
        guard let type else { return }
        group.enter()
        provider.loadFileRepresentation(forTypeIdentifier: type) { url, _ in
            if let url { _ = keep(url, at: i) }
            group.leave()
        }
    }

    for (i, provider) in providers.enumerated() {
        if pictures {
            load(firstType(of: provider) { $0.conforms(to: .image) }, of: provider, at: i)
        } else if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
            group.enter()
            _ = provider.loadObject(ofClass: URL.self) { url, _ in
                let open = url?.startAccessingSecurityScopedResource() ?? false
                let done = url.map { $0.isFileURL && keep($0, at: i) } ?? false
                if open { url?.stopAccessingSecurityScopedResource() }
                if !done { load(dataType(of: provider), of: provider, at: i) }
                group.leave()
            }
        } else if isFile(provider) {
            load(dataType(of: provider), of: provider, at: i)
        }
    }
    group.notify(queue: .main) { reply(.success(["paths": paths.compactMap { $0 }])) }
}

private func shrink(_ path: String, to output: String, side: Int) -> Bool {
    let options: [CFString: Any] = [
        kCGImageSourceCreateThumbnailFromImageAlways: true,
        kCGImageSourceCreateThumbnailWithTransform: true,
        kCGImageSourceThumbnailMaxPixelSize: side,
    ]
    guard let source = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil),
          let small = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
          let out = CGImageDestinationCreateWithURL(URL(fileURLWithPath: output) as CFURL, UTType.png.identifier as CFString, 1, nil)
    else { return false }
    CGImageDestinationAddImage(out, small, nil)
    return CGImageDestinationFinalize(out)
}
