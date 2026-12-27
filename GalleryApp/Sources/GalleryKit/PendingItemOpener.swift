import Foundation

/// A paged window into a folder starting at `baseOffset`, used when opening a
/// deep-linked media item directly without loading prior pages into the wall's
/// `FolderStore`.
@MainActor
final class MediaWindow {
    let path: String
    let baseOffset: Int
    let pageSize: Int
    private let client: GalleryClient

    private(set) var items: [MediaItem]
    private(set) var total: Int
    private var isLoading = false
    private var reachedEnd: Bool

    init(
        path: String,
        client: GalleryClient,
        page: MediaPage,
        pageSize: Int = FolderStore.pageSize
    ) {
        self.path = path
        self.client = client
        self.baseOffset = page.offset
        self.pageSize = pageSize
        self.items = page.items
        self.total = page.total
        self.reachedEnd = page.items.isEmpty || (page.offset + page.items.count) >= page.total
    }

    /// Fetches the next page after the current window so swiping forward in
    /// the viewer continues seamlessly past the initial target page.
    func loadMoreIfNeeded() async {
        guard !reachedEnd, !isLoading else { return }
        isLoading = true
        defer { isLoading = false }

        do {
            let nextOffset = baseOffset + items.count
            let page = try await client.mediaPage(
                path: path,
                offset: nextOffset,
                limit: pageSize
            )
            items.append(contentsOf: page.items)
            total = page.total
            reachedEnd = page.items.isEmpty || (baseOffset + items.count) >= page.total
        } catch {
            // Leave reachedEnd false so a subsequent swipe near the end can retry.
        }
    }
}

/// Resolves `navigator.pendingItem` for `folderPath` in a single targeted
/// `/api/media/*` request and presents `ViewerPresenter` on the returned window.
@MainActor
enum PendingItemOpener {
    static func open(
        folderPath: String,
        client: GalleryClient,
        navigator: Navigator,
        presenter: ViewerPresenter,
        pageSize: Int = FolderStore.pageSize
    ) async {
        guard let target = navigator.pendingItem,
              navigator.currentPath == folderPath,
              LocationModel.parentPath(of: target) == folderPath else { return }

        do {
            let page = try await client.mediaPage(
                path: folderPath,
                limit: pageSize,
                target: target
            )
            // Guard against cancellation or a superseded deep link so we never
            // present a duplicate or stale viewer.
            guard !Task.isCancelled, navigator.pendingItem == target else { return }
            navigator.pendingItem = nil

            guard let startIndex = page.items.firstIndex(where: { $0.path == target }) else {
                return
            }

            let window = MediaWindow(
                path: folderPath,
                client: client,
                page: page,
                pageSize: pageSize
            )
            presenter.present(
                items: window.items,
                startIndex: startIndex,
                baseOffset: window.baseOffset,
                totalCount: window.total,
                extend: {
                    await window.loadMoreIfNeeded()
                    return window.items
                }
            )
        } catch is CancellationError {
            // Superseded by a task restart or navigation; leave pendingItem for
            // the replacement task.
        } catch let urlError as URLError where urlError.code == .cancelled {
            // Same cancellation reported by URLSession.
        } catch {
            if navigator.pendingItem == target {
                navigator.pendingItem = nil
            }
        }
    }
}
