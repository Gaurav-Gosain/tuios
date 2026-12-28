import ImageIO
import PDFKit
import QuickLook
import UIKit
import UniformTypeIdentifiers

final class ViewerPlugin: NSObject, MyGoPlugin, QLPreviewControllerDataSource {
    private var shown: URL?

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        guard let path = args["path"] as? String else {
            reply(.failure(PluginFailure("Failed", "no path")))
            return
        }
        let url = URL(fileURLWithPath: path)
        let out = URL(fileURLWithPath: args["out"] as? String ?? "")
        let most = args["max_px"] as? Int ?? 2048
        switch method {
        case "open":
            shown = url
            let vc = QLPreviewController()
            vc.dataSource = self
            PluginHost.present(vc)
            reply(.success(nil))
        case "picture":
            work(reply) {
                guard let src = CGImageSourceCreateWithURL(url as CFURL, nil),
                      let image = CGImageSourceCreateThumbnailAtIndex(src, 0, [
                          kCGImageSourceCreateThumbnailFromImageAlways: true,
                          kCGImageSourceCreateThumbnailWithTransform: true,
                          kCGImageSourceThumbnailMaxPixelSize: most,
                      ] as CFDictionary) else { throw PluginFailure("Failed", "not a picture") }
                try Self.keep(image, out)
                return [:]
            }
        case "pdf":
            let number = args["page"] as? Int ?? 1
            work(reply) {
                guard let doc = PDFDocument(url: url), !doc.isLocked, doc.pageCount > 0,
                      let page = doc.page(at: min(max(number - 1, 0), doc.pageCount - 1)) else { throw PluginFailure("Failed", "not a PDF that opens") }
                let box = page.bounds(for: .cropBox)
                let by = CGFloat(most) / max(box.width, box.height, 1)
                let image = page.thumbnail(of: CGSize(width: box.width * by, height: box.height * by), for: .cropBox)
                guard let cg = image.cgImage else { throw PluginFailure("Failed", "the page has no picture") }
                try Self.keep(cg, out)
                return ["pages": doc.pageCount]
            }
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    private func work(_ reply: @escaping PluginReply, _ run: @escaping () throws -> [String: Any]) {
        DispatchQueue.global(qos: .userInitiated).async {
            let got = Result { try run() }
            DispatchQueue.main.async {
                switch got {
                case .success(let v): reply(.success(v))
                case .failure(let e): reply(.failure(e as? PluginFailure ?? PluginFailure("Failed", e.localizedDescription)))
                }
            }
        }
    }

    private static func keep(_ image: CGImage, _ out: URL) throws {
        guard let dest = CGImageDestinationCreateWithURL(out as CFURL, UTType.png.identifier as CFString, 1, nil) else {
            throw PluginFailure("Failed", "the picture was not written")
        }
        CGImageDestinationAddImage(dest, image, nil)
        if !CGImageDestinationFinalize(dest) {
            throw PluginFailure("Failed", "the picture was not written")
        }
    }

    func numberOfPreviewItems(in controller: QLPreviewController) -> Int { shown == nil ? 0 : 1 }

    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> QLPreviewItem {
        (shown ?? URL(fileURLWithPath: "/")) as NSURL
    }
}
