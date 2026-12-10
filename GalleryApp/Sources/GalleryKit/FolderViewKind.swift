import Foundation

/// The two ways a folder can be looked at.
///
/// The names are the web frontend's own — one vocabulary across both frontends,
/// deliberately not translated into a parallel set of terms (GLOSSARY.md).
/// Both are recursive: `album` lists every folder below that directly holds
/// media, `image` every medium below. The old shallow view is gone:
/// a folder holds either media or subfolders, and the structure moved into the
/// location panel. See docs/adr/0011.
enum FolderViewKind: String, Hashable, Sendable, CaseIterable {
    /// Every descendant folder that directly holds media, flattened: a cover wall.
    case album
    /// Every descendant medium, flattened: a photo wall.
    case image

    /// Only `image` can run to six figures, so only `image` is paged.
    var isPaged: Bool { self == .image }

    /// Which views a folder offers.
    ///
    /// A folder without subfolders is an album, and its album wall would be
    /// empty — so it only has photos, and no switch at all.
    static func available(hasSubfolders: Bool) -> [FolderViewKind] {
        hasSubfolders ? [.album, .image] : [.image]
    }
}

/// One screen in the chain (`Navigator`): a folder, the view it was opened in,
/// and where Back from it goes.
///
/// The view travels with the route rather than living in a global preference —
/// a global toggle meant flipping it in one folder silently changed every other
/// one (docs/adr/0007, still in force).
///
/// `backPath` is fixed when the screen is opened: screens are only ever added
/// on top or dropped from the top, so the one below never changes. Kept here
/// rather than looked up, the header still names it while the screen slides out.
///
/// `id` makes each visit its own screen: a folder left and opened again starts
/// fresh instead of being handed the old screen's state.
struct Route: Hashable, Sendable, Identifiable {
    let path: String
    let view: FolderViewKind
    let backPath: String
    let id: UUID

    init(path: String, view: FolderViewKind, backPath: String, id: UUID = UUID()) {
        self.path = path
        self.view = view
        self.backPath = backPath
        self.id = id
    }
}
