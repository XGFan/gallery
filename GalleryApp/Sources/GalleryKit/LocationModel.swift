import Foundation

/// Where a folder sits, in the terms the location panel and the header speak.
///
/// Pure on purpose: what the panel opens on and which row it marks are easy to
/// get subtly wrong at the root and one level below it, and the panel itself
/// cannot be tested without a backend.
enum LocationModel {
    /// One level above the current folder.
    struct Level: Hashable, Sendable {
        let name: String
        let path: String
    }

    static let rootName = "图库"

    static func name(of path: String) -> String {
        path.isEmpty ? rootName : String(path.split(separator: "/").last ?? "")
    }

    /// The folder above `path`. The root's parent is the root itself, which is
    /// what lets "the level that holds the current folder" be asked of any path.
    static func parentPath(of path: String) -> String {
        guard let slash = path.lastIndex(of: "/") else { return "" }
        return String(path[..<slash])
    }

    /// The folders above `path`, the library first.
    ///
    /// `path` itself is not among them: the list under the levels already
    /// shows it, marked, among its siblings.
    static func ancestors(of path: String) -> [Level] {
        guard !path.isEmpty else { return [] }
        let segments = path.split(separator: "/").map(String.init)
        var levels = [Level(name: rootName, path: "")]
        for index in 0..<(segments.count - 1) {
            levels.append(Level(
                name: segments[index],
                path: segments[0...index].joined(separator: "/")
            ))
        }
        return levels
    }

    /// The level the panel opens on: the one holding the current folder, so the
    /// folder shows among its siblings and a sibling is one tap away.
    static func initialLevel(for path: String) -> String {
        parentPath(of: path)
    }

    /// The row of `level`'s list that marks where the user is: the current
    /// folder itself, or the subfolder of `level` on the way down to it. Nil
    /// when the current folder is not below `level` at all.
    static func markedChild(in level: String, current: String) -> String? {
        let prefix = level.isEmpty ? "" : level + "/"
        guard current != level, current.hasPrefix(prefix) else { return nil }
        guard let first = current.dropFirst(prefix.count).split(separator: "/").first else { return nil }
        return prefix + first
    }
}
