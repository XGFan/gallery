import Foundation
import Observation

/// The navigation history.
///
/// Every way of moving declares where it lands; together they are the table in
/// the redesign's spec (docs/superpowers/specs/2026-12-05-gallery-app-redesign-design.md)
/// and docs/adr/0011. Back is the system's: the edge swipe on iOS, the toolbar
/// on macOS — it returns to wherever the user came from.
///
/// The root screen is not part of `routes` (a NavigationStack's root never is)
/// and opens on the library's album wall (`RootView`).
@Observable
@MainActor
final class Navigator {
    var routes: [Route] = []

    /// What each screen is showing right now — its route's view to begin with,
    /// then whatever its switch was set to. The root, which has no route, is
    /// kept apart. Up looks at this rather than at how a screen was entered: a
    /// wall switched to its photos is not the album wall up promises.
    @ObservationIgnored private var shown: [UUID: FolderViewKind] = [:]
    @ObservationIgnored private var rootShown: FolderViewKind = .album

    /// Told by each screen as its view changes; `nil` is the root.
    func show(_ view: FolderViewKind, on route: UUID?) {
        guard let route else {
            rootShown = view
            return
        }
        shown[route] = view
        // Screens popped since are gone for good: a route's id is never reused.
        let live = Set(routes.map(\.id))
        shown = shown.filter { live.contains($0.key) }
    }

    private func shownView(of route: Route) -> FolderViewKind {
        shown[route.id] ?? route.view
    }

    /// The folder on screen.
    var currentPath: String { routes.last?.path ?? "" }

    /// A cover on the album wall. A cover *is* an album, and the only reason to
    /// open one is to look at what is in it.
    func open(album path: String) {
        routes.append(Route(path: path, view: .image))
    }

    /// The location panel: a level's “进入”, or one of the rows under the levels.
    ///
    /// Pushed, never swapped in: Back has to return to where the user was, and
    /// rewinding to an ancestor already in the history would throw away the
    /// screens after it. A folder with subfolders opens on its album wall, one
    /// without on its photos. Choosing the folder already on screen does nothing.
    func go(to path: String, hasSubfolders: Bool) {
        guard path != currentPath else { return }
        routes.append(Route(path: path, view: hasSubfolders ? .album : .image))
    }

    /// The header's way up: the parent's album wall, by structure rather than
    /// by history.
    ///
    /// When the screen before this one already *is* that album wall — the
    /// parent, showing its albums now — going up is the same as going back, and
    /// is done as a pop so the wall keeps its place. Otherwise the parent is
    /// pushed: the user may well have arrived from somewhere else entirely, and
    /// Back should still take them there.
    func goUp(from path: String) {
        guard !path.isEmpty else { return }
        let parent = LocationModel.parentPath(of: path)
        if routes.count >= 2 {
            let previous = routes[routes.count - 2]
            if previous.path == parent, shownView(of: previous) == .album {
                routes.removeLast()
                return
            }
        } else if routes.count == 1, parent.isEmpty, rootShown == .album {
            routes.removeLast()
            return
        }
        routes.append(Route(path: parent, view: .album))
    }
}
