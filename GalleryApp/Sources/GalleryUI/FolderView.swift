import SwiftUI

/// One folder screen.
///
/// A folder with subfolders opens on its album wall — every album below it as a
/// cover — and can switch to its photos; a folder without subfolders *is* an
/// album and shows its photos only. See docs/adr/0011 and the redesign spec
/// (docs/superpowers/specs/2026-12-05-gallery-app-redesign-design.md).
///
/// The title block scrolls with the wall. The only floating chrome is the bottom
/// bar, which folds down to one capsule while the user scrolls down: the wall is
/// the product.
///
/// macOS draws neither the title block nor the capsule: the window's title bar
/// already names the folder and stays put while the wall scrolls, and the
/// location panel is the sidebar, which is always open. With both, the name
/// showed three times on one screen.
struct FolderView: View {
    let client: GalleryClient
    /// Where Back from this screen goes (`Route.backPath`); `nil` for the root,
    /// which has nothing above it.
    let backPath: String?
    @Binding var locationOpen: Bool

    @State private var store: FolderStore
    @State private var scroll = ScrollIntent()
    /// Held for as long as the random viewer is open — it is the sequence.
    @State private var randomStream: RandomStream?
    /// The status-bar inset. The wall runs under it edge to edge, so the title
    /// block has to step down by it on its own.
    @State private var topInset: CGFloat = 0

    @Environment(Navigator.self) private var navigator
    @Environment(FolderListStore.self) private var folderLists
    @Environment(ViewerPresenter.self) private var presenter
    @Environment(\.dismiss) private var dismiss

    private let columns = WallColumns.shared

    #if os(macOS)
    private static let showsOwnLocation = false
    #else
    private static let showsOwnLocation = true
    #endif

    init(path: String, view: FolderViewKind, backPath: String?, client: GalleryClient, locationOpen: Binding<Bool>) {
        self.client = client
        self.backPath = backPath
        _locationOpen = locationOpen
        _store = State(initialValue: FolderStore(path: path, view: view, client: client))
    }

    var body: some View {
        content
            .overlay(alignment: .bottom) { bottomChrome }
            .background {
                // Measured on a view that ignores the safe area, so it reports
                // the inset rather than the zero a view inside it would see.
                Color.clear
                    .ignoresSafeArea()
                    .onGeometryChange(for: CGFloat.self) { $0.safeAreaInsets.top } action: { topInset = $0 }
            }
            .task { await store.loadInitial() }
            .task { await folderLists.load(store.path, refresh: true) }
            // Both answers come from a library that may still be being
            // scanned, and the listing, asked first, can predate the scan
            // reaching this folder. Covers on the album wall beside "no
            // subfolders" is that: ask again — once per change, so a library
            // still mid-scan is not asked in a loop — and the switch and the
            // location panel catch up.
            .task(id: "\(store.entries.isEmpty)|\(String(describing: hasSubfolders))") {
                guard store.view == .album, !store.entries.isEmpty, hasSubfolders == false else { return }
                await folderLists.load(store.path, refresh: true)
            }
            #if os(iOS)
            // No navigation bar: the title block replaces it. Hiding the bar
            // also disables the left-edge swipe, so that has to be put back by
            // hand — see InteractivePopEnabler.
            .toolbar(.hidden, for: .navigationBar)
            .background { InteractivePopEnabler().frame(width: 0, height: 0) }
            #endif
            .navigationTitle(store.displayName)
            #if os(macOS)
            // What the title block's count line says on iOS.
            .navigationSubtitle(headerDetail ?? "")
            #endif
            // With the bar hidden there is no visible Back for VoiceOver either;
            // the escape gesture is its way out.
            .accessibilityAction(.escape) { dismiss() }
            // Whether a folder has subfolders is only known once /api/folders
            // answers. An album wall asked of a folder that turns out to have
            // none would sit empty, so it falls back to the photos — but only
            // with pictures to show. A library still being scanned answers
            // "nothing here" for everything, and settling on photos then would
            // stick after the scan had landed.
            .onChange(of: isAlbumWithMedia, initial: true) { _, album in
                guard album, store.view == .album else { return }
                store.view = .image
            }    }

    // MARK: - Content

    private var hasSubfolders: Bool? { folderLists.hasSubfolders(store.path) }

    private var isAlbumWithMedia: Bool {
        guard hasSubfolders == false, let counts = folderLists.listing(for: store.path)?.counts else { return false }
        return counts.images + counts.videos > 0
    }

    @ViewBuilder
    private var content: some View {
        if let error = store.error, store.entries.isEmpty {
            ErrorStateView(error: error) {
                Task {
                    await store.reload()
                    await folderLists.load(store.path, refresh: true)
                }
            }
        } else if store.entries.isEmpty {
            ScrollView {
                VStack(spacing: 0) {
                    if Self.showsOwnLocation { header }
                    if store.isComplete {
                        ContentUnavailableView("这个文件夹是空的", systemImage: "photo.on.rectangle")
                            .padding(.top, 96)
                    } else {
                        WallPlaceholder(kind: store.view, columns: columns.count)
                    }
                }
            }
            .scrollIndicators(.hidden)
            .ignoresSafeArea(edges: Self.showsOwnLocation ? .top : [])
            // An empty answer can be a library still being scanned; this is
            // the way to ask again without leaving the screen.
            .refreshable {
                await store.reload()
                await folderLists.load(store.path, refresh: true)
            }
        } else {
            wall
        }
    }

    private var wall: some View {
        MasonryWall(
            items: store.entries,
            columnCount: columnBinding,
            columnRange: WallColumns.range,
            // Edge to edge between cells too: the wall is one surface of
            // pictures, not a grid of cards.
            spacing: 0,
            aspectRatio: { $0.aspectRatio },
            onNearEnd: { Task { await store.loadMoreIfNeeded() } },
            scroll: scroll,
            reveal: { [presenter] in presenter.focused.map { WallEntry.media($0).id } },
            header: Self.showsOwnLocation ? AnyView(header) : nil
        ) { entry, size in
            Button {
                // A pinch that starts on a cell has to resize the wall, not
                // open the cell — and SwiftUI fires a Button on the lift of
                // the still finger all the same. Nor does a sideways swipe
                // that happens to end on the cell it began on. See MultiTouch.
                guard MultiTouch.shared.acceptsTap(), MultiTouch.shared.liftedInPlace() else { return }
                open(entry)
            } label: {
                WallCell(entry: entry, size: size, imageURL: client.wallImageURL(for: entry))
            }
            .buttonStyle(.plain)
            // On the button itself, not inside its label — a Button absorbs the
            // accessibility of its content, which would hide the identifier.
            .accessibilityIdentifier(WallCell.identifier(for: entry))
            .modifier(ZoomSource(entry: entry))
        }
        .accessibilityIdentifier("masonry-wall")
        // Edge to edge at the top: the title block carries the status-bar inset
        // itself, and once it has scrolled away the pictures get that strip too.
        // Without a title block (macOS) the wall starts below the title bar.
        .ignoresSafeArea(edges: Self.showsOwnLocation ? .top : [])
    }

    private var columnBinding: Binding<Int> {
        Binding(get: { columns.count }, set: { columns.count = $0 })
    }

    // MARK: - Title block

    /// The capsule's second line: where this folder sits.
    private var parentName: String? {
        store.path.isEmpty ? nil : LocationModel.name(of: LocationModel.parentPath(of: store.path))
    }

    private var header: some View {
        FolderHeader(
            // Where Back goes, which is not always the parent (Navigator).
            backName: backPath.map(LocationModel.name(of:)),
            title: store.displayName,
            detail: headerDetail,
            prominent: hasSubfolders ?? (store.view == .album),
            topInset: topInset,
            onUp: { navigator.goBack() }
        )
    }

    /// The album wall counts what it shows — the entries it was handed — so the
    /// number cannot disagree with the wall across a rescan. Photos are counted
    /// by /api/folders, since the photo wall arrives a page at a time.
    private var headerDetail: String? {
        switch store.view {
        case .album:
            return store.isComplete ? CountText.albums(store.entries.count) : "正在加载"
        case .image:
            if let counts = folderLists.listing(for: store.path)?.counts {
                return CountText.media(images: counts.images, videos: counts.videos)
            }
            return folderLists.error(for: store.path) == nil ? "正在加载" : nil
        }
    }

    // MARK: - Bottom bar

    /// The switch only where there is something to switch: a folder without
    /// subfolders is an album, and has photos only. Unknown counts as "none
    /// yet", so a slow answer never flashes a switch that then disappears.
    private var availableViews: [FolderViewKind] {
        hasSubfolders == true ? FolderViewKind.available(hasSubfolders: true) : []
    }

    /// The bar, plus the two things that must stay on screen whatever the
    /// scroll does: a page that failed to load (or the wall silently stops
    /// growing, indistinguishable from having reached the end), and a page on
    /// its way.
    private var bottomChrome: some View {
        VStack(spacing: 8) {
            if let error = store.error, !store.entries.isEmpty {
                retryBar(error)
            } else if store.isLoading, !store.entries.isEmpty {
                ProgressView()
                    .padding(10)
                    .glassEffect(.regular, in: .circle)
            }

            BottomBar(
                name: store.displayName,
                parentName: parentName,
                showsLocation: Self.showsOwnLocation,
                views: availableViews,
                current: store.view,
                isExpanded: scroll.chromeVisible,
                onLocation: { locationOpen = true },
                onSelect: { store.view = $0 },
                onRandom: startRandom
            )
        }
        .padding(.bottom, 4)
    }

    private func retryBar(_ error: GalleryError) -> some View {
        Button {
            Task { await store.retry() }
        } label: {
            Label(error.localizedDescription, systemImage: "arrow.clockwise")
                .font(.caption)
                .lineLimit(2)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: .capsule)
        .padding(.horizontal, 16)
    }

    // MARK: - Opening things

    private func open(_ entry: WallEntry) {
        switch entry {
        case .folder(let folder):
            navigator.open(album: folder.path)
        case .media(let media):
            openViewer(at: media)
        }
    }

    /// The player's sequence is the wall's own order, which is what makes a
    /// single horizontal-swipe player enough for both images and videos.
    /// See docs/adr/0001.
    private func openViewer(at media: MediaItem) {
        let all = store.mediaEntries
        guard let index = all.firstIndex(of: media) else { return }
        let paged = store.view.isPaged
        // Opening out of the cell is the player's own animation; the cover's
        // slide-up on top of it would carry the picture away from the cell.
        var transaction = Transaction()
        transaction.disablesAnimations = presenter.cellFrame(of: media) != nil
        withTransaction(transaction) {
            presenter.present(
                items: all,
                startIndex: index,
                totalCount: paged ? store.total : nil,
                extend: paged
                    ? { [store] in
                        await store.loadMoreIfNeeded()
                        return store.mediaEntries
                    }
                    : nil
            )
        }
    }

    /// `random` is an action, not a view: nothing stays selected, and closing
    /// the player puts the user back exactly where they were.
    ///
    /// The sequence is an unbounded sample stream from the backend, not a
    /// shuffle of what happens to be loaded — see docs/adr/0008.
    private func startRandom() {
        let stream = RandomStream(path: store.path, client: client)
        randomStream = stream
        Task {
            guard await stream.start() else { return }
            presenter.present(
                items: stream.items,
                startIndex: 0,
                unbounded: true,
                extend: {
                    await stream.extendIfNeeded()
                    return stream.items
                }
            )
        }
    }
}

/// What the wall looks like before its first answer: the shapes of covers or
/// cells in a quiet grey, under a title that is already right. No spinner — the
/// layout does not jump when the pictures arrive.
private struct WallPlaceholder: View {
    let kind: FolderViewKind
    let columns: Int

    private static let coverHeights: [CGFloat] = [260, 240, 290, 260, 220, 270]
    private static let cellHeights: [CGFloat] = [186, 150, 170, 130, 160, 120, 200]

    var body: some View {
        HStack(alignment: .top, spacing: 1) {
            ForEach(0..<max(columns, 1), id: \.self) { column in
                VStack(spacing: 1) {
                    ForEach(Array(heights(for: column).enumerated()), id: \.offset) { _, height in
                        Rectangle()
                            .fill(.quaternary)
                            .frame(height: height)
                            .overlay(alignment: .bottomLeading) {
                                if kind == .album {
                                    RoundedRectangle(cornerRadius: 4)
                                        .fill(.background.opacity(0.6))
                                        .frame(width: 96, height: 12)
                                        .padding(10)
                                }
                            }
                    }
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("正在加载")
    }

    private func heights(for column: Int) -> [CGFloat] {
        let source = kind == .album ? Self.coverHeights : Self.cellHeights
        return (0..<source.count).map { source[($0 + column * 2) % source.count] }
    }
}
