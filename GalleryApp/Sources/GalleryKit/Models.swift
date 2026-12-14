import Foundation

/// One viewable thing in the library: an image or a video.
///
/// Mirrors the backend's paged `MediaItem`. The backend merges images and videos
/// into a single path-sorted sequence precisely so the client can render them
/// into one wall — see `docs/api_endpoints.md` §2.3.1.
struct MediaItem: Decodable, Identifiable, Hashable, Sendable {
    enum Kind: String, Decodable, Sendable {
        case image
        case video
    }

    let type: Kind
    let name: String
    let path: String
    let width: Int
    let height: Int
    let durationSec: Double?

    var id: String { path }
    var isVideo: Bool { type == .video }

    /// Sizes are decoded leniently on purpose.
    ///
    /// The backend tags `Size` with `omitempty`, which *does* apply to `int` —
    /// so a medium whose size probe has not run yet (freshly scanned, or a video
    /// whose ffprobe failed) serialises with no `width`/`height` at all. Making
    /// them required would fail the decode at the top level and take the whole
    /// page down over one un-probed file. Zero then falls through to the
    /// portrait fallback in `aspectRatio`.
    /// Declared explicitly: providing `init(from:)` stops Swift from
    /// synthesising these. The snake_case `duration_sec` is handled by the
    /// decoder's key strategy, so the name here stays camelCase.
    enum CodingKeys: String, CodingKey {
        case type, name, path, width, height, durationSec
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        type = try container.decode(Kind.self, forKey: .type)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try container.decode(String.self, forKey: .path)
        width = try container.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try container.decodeIfPresent(Int.self, forKey: .height) ?? 0
        durationSec = try container.decodeIfPresent(Double.self, forKey: .durationSec)
    }

    /// Made by hand rather than decoded.
    init(type: Kind, name: String, path: String, width: Int = 0, height: Int = 0, durationSec: Double? = nil) {
        self.type = type
        self.name = name
        self.path = path
        self.width = width
        self.height = height
        self.durationSec = durationSec
    }

    /// Width / height. Falls back to 2:3 (the library skews portrait) when the
    /// backend has not probed the size yet, so the wall never divides by zero.
    var aspectRatio: Double {
        guard width > 0, height > 0 else { return 2.0 / 3.0 }
        return Double(width) / Double(height)
    }
}

/// A page of the recursive view.
struct MediaPage: Decodable, Sendable {
    let items: [MediaItem]
    let total: Int
    let offset: Int
    let limit: Int
}

/// A folder as `/api/album` and `/api/folders` return it: a cover to show,
/// and what the folder holds.
struct FolderNode: Decodable, Identifiable, Hashable, Sendable {
    let name: String
    let path: String
    let cover: CoverNode?
    /// Optional because the field is `omitempty` on the backend; every
    /// endpoint the app calls fills it, but a missing one must not take the
    /// whole listing down with it.
    let counts: FolderCounts?

    var id: String { path }
}

/// A folder's cover.
///
/// Every field is optional, `path` included. The backend declares cover as a
/// non-pointer struct with `omitempty` — which does nothing for a struct — so a
/// folder whose whole subtree holds no media serialises as `"cover": {}`.
/// A required `path` would make that empty object fail to decode, and because
/// the failure is at the top level it would take the *entire* folder listing
/// with it: one media-less subfolder anywhere would blank out its parent.
struct CoverNode: Decodable, Hashable, Sendable {
    let name: String?
    let path: String?
    let width: Int?
    let height: Int?

    var aspectRatio: Double {
        guard let width, let height, width > 0, height > 0 else { return 2.0 / 3.0 }
        return Double(width) / Double(height)
    }

    /// Folder covers can themselves be videos, which need the poster route
    /// rather than the thumbnail route.
    var isVideo: Bool {
        path.map(MediaKindGuess.isVideoPath) ?? false
    }
}

/// How much a folder holds, counted through its whole subtree.
///
/// `albums` counts the folders *below* this one that directly hold media — the
/// same set `/api/album` lists — so a plain album reports 0 there and its
/// pictures in `images` / `videos`. That split is what the location panel
/// keys on: a row with albums under it opens an album wall, one without opens
/// its photos.
struct FolderCounts: Decodable, Hashable, Sendable {
    let albums: Int
    let images: Int
    let videos: Int

    init(albums: Int, images: Int, videos: Int) {
        self.albums = albums
        self.images = images
        self.videos = videos
    }

    /// A cover gets a play glyph when there is nothing in it but video. Decided
    /// from the counts rather than the cover: a folder's cover can be empty
    /// (an unprobed video yields none), and that must not hide the mark.
    var isVideoOnly: Bool { images == 0 && videos > 0 }
}

/// `/api/folders`: one folder's subfolders, and the folder's own counts.
///
/// This is the structure behind the location panel and the leaf test for a
/// folder screen — not a way of looking at a folder. The old shallow view of
/// subfolders and media mixed together is gone; see docs/adr/0011.
struct FolderListing: Decodable, Sendable {
    let counts: FolderCounts
    let folders: [FolderNode]
}

/// What a cell on the wall can be: an album on the album wall, a picture or a
/// video on the photo wall. The two never mix on one wall.
enum WallEntry: Identifiable, Hashable, Sendable {
    case folder(FolderNode)
    case media(MediaItem)

    var id: String {
        switch self {
        case .folder(let f): "d:" + f.path
        case .media(let m): "m:" + m.path
        }
    }

    var aspectRatio: Double {
        switch self {
        case .folder(let f): f.cover?.aspectRatio ?? 2.0 / 3.0
        case .media(let m): m.aspectRatio
        }
    }
}

enum MediaKindGuess {
    static let videoExtensions: Set<String> = [
        "mp4", "m4v", "mov", "webm", "mkv", "avi", "flv", "wmv", "ts", "ogv",
    ]

    static func isVideoPath(_ path: String) -> Bool {
        guard let ext = path.split(separator: ".").last else { return false }
        return videoExtensions.contains(ext.lowercased())
    }

    /// The backend's picture extensions (`picExts` in common/storage/fs.go).
    static let imageExtensions: Set<String> = ["jpg", "jpeg", "png", "gif", "bmp"]

    /// Whether the last segment of `path` names a picture or a video rather
    /// than a folder. Only the last segment: album names carry dots of their own
    /// ("[2024.04] 奈良公园 [4P]").
    static func isMediaPath(_ path: String) -> Bool {
        guard let name = path.split(separator: "/").last, let dot = name.lastIndex(of: ".") else { return false }
        let ext = name[name.index(after: dot)...].lowercased()
        return videoExtensions.contains(ext) || imageExtensions.contains(ext)
    }
}
