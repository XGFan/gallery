import Foundation
import Observation

/// Where the user is: a chain of screens going down.
///
/// Every screen in `routes` is inside the folder of the one below it, and the
/// root — the library, never itself a route — is below them all. So Back, in
/// every form (the edge swipe on iOS, the toolbar on macOS, the header's line),
/// always goes up: to the page this one was opened from, never down into a
/// folder the user has left or sideways into another branch (docs/adr/0011).
///
/// That page is above the current folder but not necessarily its parent. The
/// album wall lists every album underneath it, so a cover tapped on the
/// library's wall is usually three levels down, and Back takes the user
/// straight back to the wall they were browsing. Going up one level at a time
/// is the location panel's job.
///
/// The root screen is not part of `routes` (a NavigationStack's root never is)
/// and opens on the library's album wall (`RootView`).
@Observable
@MainActor
final class Navigator {
    /// Each entry inside the folder of the one before it — see the type.
    var routes: [Route] = []

    /// The folder on screen.
    var currentPath: String { routes.last?.path ?? "" }

    /// A picture or video a `gallery://` link asked for (`open(item:)`). The
    /// photo wall of its folder opens the player on it once it has loaded that
    /// far, and clears this.
    var pendingItem: String?

    /// A cover on the album wall. A cover *is* an album, and the only reason to
    /// open one is to look at what is in it.
    func open(album path: String) {
        land(on: path, view: .image)
    }

    /// The location panel: a level's “进入”, or one of the rows under the levels.
    ///
    /// A folder with subfolders opens on its album wall, one without on its
    /// photos. Choosing the folder already on screen does nothing.
    func go(to path: String, hasSubfolders: Bool) {
        land(on: path, view: hasSubfolders ? .album : .image)
    }

    /// A `gallery://` link to a folder that names its view (`DeepLink`).
    func go(to path: String, view: FolderViewKind) {
        land(on: path, view: view)
    }

    /// A `gallery://` link to one picture or video: its album's photos, with
    /// the player opened on it there.
    func open(item path: String) {
        pendingItem = path
        land(on: LocationModel.parentPath(of: path), view: .image)
    }

    /// The header's line, which is Back by another name.
    func goBack() {
        guard !routes.isEmpty else { return }
        routes.removeLast()
    }

    /// Screens above the destination stay, with their scroll positions; the
    /// rest — folders the user is leaving, other branches — are dropped, which
    /// is what keeps Back going up. A destination already in the chain (an
    /// upper level entered from the panel) is popped back to as it was left.
    private func land(on path: String, view: FolderViewKind) {
        guard path != currentPath else { return }
        let kept = Array(routes.prefix { $0.path == path || Self.isInside(path, $0.path) })
        if path.isEmpty || kept.last?.path == path {
            routes = kept
        } else {
            routes = kept + [Route(path: path, view: view, backPath: kept.last?.path ?? "")]
        }
    }

    /// Whether `path` is strictly inside `folder`.
    private static func isInside(_ path: String, _ folder: String) -> Bool {
        folder.isEmpty ? !path.isEmpty : path.hasPrefix(folder + "/")
    }
}
