import Foundation

/// The one line written on an album's cover.
///
/// The cover wall is about the pictures, so it carries a single line, and the
/// library's names are long — so that line is cleaned up for the wall only.
/// The header, the location panel and VoiceOver keep the full name.
enum CoverTitle {
    /// Names that say what kind of files are inside rather than what they are
    /// of — mostly the subfolders an album was split into by media type. Shown
    /// on a cover they would read "图片", "图片", "V"…, so the parent's name is
    /// used instead. Compared case-insensitively.
    static let genericNames: Set<String> = [
        "图片", "视频", "图片和视频", "未分组", "v", "pic", "gif",
        "自拍", "花絮", "壁纸", "新建文件夹",
    ]

    /// The cover line for the album at `path`.
    static func text(for path: String) -> String {
        let segments = path.split(separator: "/").map(String.init)
        guard var name = segments.last else { return LocationModel.rootName }
        if segments.count >= 2, genericNames.contains(name.lowercased()) {
            name = segments[segments.count - 2]
        }
        return strippingLeadingTags(name)
    }

    /// Drops leading `[…]` / `【…】` groups — dates and source tags such as
    /// `[2025-11-30]` or `[XiuRen]` — and the separators that follow them.
    /// They eat most of a single line and are what the wall can most easily do
    /// without. A name that is nothing but tags is kept whole.
    static func strippingLeadingTags(_ name: String) -> String {
        guard let tags = name.prefixMatch(of: #/(?:\s*(?:\[[^\]]*\]|【[^】]*】))+/#) else { return name }
        var rest = name[tags.range.upperBound...]
        // Only the separators the tags leave behind: a name that merely starts
        // with one keeps it.
        if let separators = rest.prefixMatch(of: #/[\s_\-–·]+/#) {
            rest = rest[separators.range.upperBound...]
        }
        return rest.isEmpty ? name : String(rest)
    }
}
