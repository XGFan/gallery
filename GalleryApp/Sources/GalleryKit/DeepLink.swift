import Foundation

/// A `gallery://` link: an address of the web frontend with its origin swapped
/// for the app's scheme. `https://gallery.test4x.com/摄影/2024?mode=image` is
/// `gallery:///摄影/2024?mode=image` — the same path, the same `mode` (album or
/// image), so one vocabulary covers both frontends (GLOSSARY.md).
///
/// The web has no address for a single picture or video. Here a path that ends
/// in one opens its album's photos with the player on it, which is what makes a
/// link worth having for checking how one particular file plays.
enum DeepLink: Equatable, Sendable {
    /// A folder. A nil view leaves the choice to the folder, as the location
    /// panel does: its album wall if it has subfolders, its photos if not.
    case folder(path: String, view: FolderViewKind?)
    /// A picture or a video.
    case media(path: String)

    static let scheme = "gallery"

    init?(_ url: URL) {
        guard url.scheme?.lowercased() == Self.scheme else { return nil }
        // Everything after "gallery:", host included, so `gallery://摄影/2024`
        // works as well as `gallery:///摄影/2024`. Read off the string rather
        // than URL's host and path: the first folder of a path is no host, and
        // a host would be case-folded.
        var rest = url.absoluteString.dropFirst(Self.scheme.count + 1)
        if let end = rest.firstIndex(where: { $0 == "?" || $0 == "#" }) {
            rest = rest[..<end]
        }
        guard let decoded = String(rest).removingPercentEncoding else { return nil }
        let path = decoded.split(separator: "/").joined(separator: "/")
        if MediaKindGuess.isMediaPath(path) {
            self = .media(path: path)
        } else {
            let mode = URLComponents(url: url, resolvingAgainstBaseURL: false)?
                .queryItems?.first { $0.name == "mode" }?.value
            self = .folder(path: path, view: mode.flatMap(FolderViewKind.init(rawValue:)))
        }
    }
}
