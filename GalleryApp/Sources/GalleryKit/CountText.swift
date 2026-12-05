import Foundation

/// How counts are written under titles and in the location panel.
enum CountText {
    /// Grouped the way the rest of the app's Chinese copy expects: 3,272.
    private static func number(_ value: Int) -> String {
        value.formatted(.number.grouping(.automatic).locale(Locale(identifier: "zh_CN")))
    }

    static func albums(_ count: Int) -> String { "\(number(count)) 个相册" }

    static func folders(_ count: Int) -> String { "\(number(count)) 个文件夹" }

    /// "86 张 · 3 个视频". A kind with none is left out; nil when there is
    /// nothing at all, so the caller can drop the line rather than print zeros.
    static func media(images: Int, videos: Int) -> String? {
        var parts: [String] = []
        if images > 0 { parts.append("\(number(images)) 张") }
        if videos > 0 { parts.append("\(number(videos)) 个视频") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    /// One row of the location panel: what the folder opens on. A folder with
    /// albums below it opens on its album wall, so it reports those; an album
    /// reports its pictures.
    static func row(_ counts: FolderCounts) -> String? {
        counts.albums > 0 ? albums(counts.albums) : media(images: counts.images, videos: counts.videos)
    }
}
