import Foundation
import ImageIO
import UniformTypeIdentifiers

/// Makes a small PNG of a picture in any format the system reads, such as
/// HEIC, turned upright and without its metadata.
final class PromptMediaPlugin: MyGoPlugin {
    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        guard method == "decode" else {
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
