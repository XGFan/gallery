import SwiftUI

struct RootView: View {
    private let client: GalleryClient

    @State private var navigator = Navigator()
    @State private var folderLists: FolderListStore
    @State private var presenter = ViewerPresenter()
    /// One flag, two meanings, both "is the location panel showing": a sheet on
    /// iOS, the split view's sidebar column on macOS. The desktop starts with it
    /// open — a permanent sidebar is the point there.
    #if os(macOS)
    @State private var locationOpen = true
    #else
    @State private var locationOpen = false
    #endif

    init() {
        let client = GalleryClient(baseURL: AppConfig.baseURL)
        self.client = client
        _folderLists = State(initialValue: FolderListStore(client: client))
    }

    var body: some View {
        ZStack {
            shell

            #if os(macOS)
            // The player covers the *whole window*, sidebar included. It cannot
            // live inside the folder screen: that screen is the split view's
            // detail column, so an overlay it puts up would leave the panel
            // showing beside the picture.
            if let context = presenter.context {
                viewer(context)
                    .transition(.opacity)
                    .zIndex(10)
            }
            #endif
        }
        .environment(navigator)
        .environment(folderLists)
        .environment(presenter)
        .onOpenURL { url in
            guard let link = DeepLink(url) else { return }
            Task { await follow(link) }
        }
        #if os(macOS)
        .animation(.easeOut(duration: 0.18), value: presenter.context?.id)
        #else
        .fullScreenCover(item: viewerBinding) { context in
            viewer(context)
                // The player paints its own black. Clearing the cover's is what
                // lets the wall show through as a drag-to-dismiss fades it.
                .presentationBackground(.clear)
        }
        .sheet(isPresented: $locationOpen) {
            locationPanel
                .presentationDetents([.medium, .large])
                .presentationDragIndicator(.visible)
        }
        // A zero-sized background purely to reach the window: what counts the
        // fingers is a recogniser installed there, so it sees every touch in
        // the app rather than only the ones a particular view is handed.
        .background { MultiTouchInstaller().frame(width: 0, height: 0) }
        #endif
    }

    // MARK: - Platform shell

    @ViewBuilder
    private var shell: some View {
        #if os(macOS)
        // The panel is a permanent sidebar on the desktop, so it needs no button
        // to reveal it — the bottom bar's capsule brings it back if hidden.
        NavigationSplitView(columnVisibility: splitVisibility) {
            locationPanel
                .navigationSplitViewColumnWidth(min: 240, ideal: 300)
        } detail: {
            stack
        }
        // Process-level, not per-window: see WallColumns.installScrollZoom.
        .onAppear { WallColumns.installScrollZoom() }
        #else
        stack
        #endif
    }

    private var stack: some View {
        // Bound to an array rather than a NavigationPath because the panel
        // needs to know where the user is, and a NavigationPath will not say.
        NavigationStack(path: navigatorRoutes) {
            // Launch lands on the library's album wall (docs/adr/0011).
            FolderView(path: "", view: .album, client: client, locationOpen: $locationOpen)
                .navigationDestination(for: Route.self) { route in
                    FolderView(path: route.path, view: route.view, client: client, locationOpen: $locationOpen)
                        // One screen per visit (see Route.id).
                        .id(route)
                }
        }
    }

    // MARK: - Location

    private var locationPanel: some View {
        LocationPanel(currentPath: navigator.currentPath, client: client) { path, hasSubfolders in
            navigator.go(to: path, hasSubfolders: hasSubfolders)
            #if os(iOS)
            // The sheet covers the wall, so it gets out of the way once used.
            // macOS's sidebar is permanent — closing it there would collapse
            // the column on every click.
            locationOpen = false
            #endif
        }
        // Handed in explicitly: a sheet's content does not inherit environment
        // set below the point where the sheet is attached.
        .environment(folderLists)
    }

    // MARK: - Links

    /// A `gallery://` link (`DeepLink`): whatever covers the folders gets out
    /// of the way, then the app goes where the link says.
    private func follow(_ link: DeepLink) async {
        #if os(iOS)
        let covered = presenter.context != nil || locationOpen
        #else
        let covered = presenter.context != nil
        #endif
        if covered {
            presenter.dismiss()
            #if os(iOS)
            locationOpen = false
            #endif
            // A cover or sheet still animating away refuses the next one.
            try? await Task.sleep(for: .milliseconds(450))
        }
        switch link {
        case .folder(let path, let view?):
            navigator.go(to: path, view: view)
        case .folder(let path, nil):
            // Unknown (a failed listing) opens the album wall, which falls back
            // to the photos on its own once it sees the folder has none.
            await folderLists.load(path)
            navigator.go(to: path, hasSubfolders: folderLists.hasSubfolders(path) ?? true)
        case .media(let path):
            navigator.open(item: path)
        }
    }

    // MARK: - Viewer

    private func viewer(_ context: ViewerContext) -> some View {
        ViewerView(
            items: context.items,
            startIndex: context.startIndex,
            client: client,
            onClose: { presenter.dismiss() },
            onNearEnd: { Task { await presenter.requestMore() } },
            baseOffset: context.baseOffset,
            totalCount: context.totalCount,
            unbounded: context.unbounded,
            // iOS only, and never for `random`: a random sample has no cell
            // it was opened from, and closing must put the user back exactly
            // where they were rather than wherever the stream wandered.
            cellFrame: zoomsWithWall(context) ? { presenter.cellFrame(of: $0) } : nil,
            onFocus: zoomsWithWall(context) ? { presenter.focus($0) } : nil
        )
    }

    private func zoomsWithWall(_ context: ViewerContext) -> Bool {
        #if os(iOS)
        !context.unbounded
        #else
        false
        #endif
    }

    private var viewerBinding: Binding<ViewerContext?> {
        Binding(
            get: { presenter.context },
            set: { if $0 == nil { presenter.dismiss() } }
        )
    }

    #if os(macOS)
    private var splitVisibility: Binding<NavigationSplitViewVisibility> {
        Binding(
            get: { locationOpen ? .all : .detailOnly },
            set: { locationOpen = $0 != .detailOnly }
        )
    }
    #endif

    private var navigatorRoutes: Binding<[Route]> {
        Binding(
            get: { navigator.routes },
            set: { navigator.routes = $0 }
        )
    }
}

struct ErrorStateView: View {
    let error: GalleryError
    let retry: () -> Void

    var body: some View {
        ContentUnavailableView {
            Label("打不开图库", systemImage: "wifi.exclamationmark")
        } description: {
            Text(error.localizedDescription)
        } actions: {
            Button("重试", action: retry)
        }
    }
}
