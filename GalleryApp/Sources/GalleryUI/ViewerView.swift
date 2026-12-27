import Kingfisher
import SwiftUI

/// The one full-screen player.
///
/// Left/right swipes change media — the only way. A downward drag closes the
/// viewer. There is no vertical paging axis; see docs/adr/0006. Which drag is
/// which is decided once, 10pt in, by direction (ViewerGesture.lockedAxis);
/// the redesign spec's 播放器 section has the whole table.
struct ViewerView: View {
    let items: [MediaItem]
    let startIndex: Int
    let client: GalleryClient
    let onClose: () -> Void
    /// Called as the viewer approaches the end of the loaded sequence, so the
    /// folder can page in more rather than dead-ending mid-swipe.
    var onNearEnd: (() -> Void)?
    /// The folder offset where `items[0]` sits when opened from a target window.
    var baseOffset: Int = 0
    /// The folder's real total, when it exceeds what has been loaded so far.
    var totalCount: Int?
    /// A `random` stream has no end and no total: the counter drops its
    /// denominator rather than inventing one. See docs/adr/0008.
    var unbounded: Bool = false
    /// Where an item's cell is on the wall, if it is on screen. The player opens
    /// out of the tapped cell and closes back into the current item's, the way
    /// Photos does; without one it falls back to the plain cover.
    var cellFrame: ((MediaItem) -> CGRect?)?
    /// Told which item is on screen as the user pages, so the wall underneath
    /// can follow along.
    var onFocus: ((MediaItem) -> Void)?

    /// The player pages by **position**, not by media identity.
    ///
    /// A `random` stream samples with replacement (docs/adr/0008), so the same
    /// path legitimately shows up more than once — measured at roughly a third
    /// of 30-item batches against the real library. `MediaItem.id` is the path,
    /// so identity-based paging put duplicate ids into `ForEach`, made
    /// `firstIndex(of:)` answer with the *earlier* occurrence, and through that
    /// silently broke the near-the-end check that fetches the next batch.
    /// Positions are unique by construction.
    @State private var currentPosition: Int?
    @State private var showsChrome = true
    /// Reported up by the page in view; decides whether a drag pans or dismisses.
    @State private var currentScale: CGFloat = 1
    @State private var dismissTranslation: CGSize = .zero
    /// What the current one-finger drag turned out to be, from the moment its
    /// direction locked until it ends. The chrome leaves for a dismiss: buttons
    /// that stay put while the picture slides out from under them read as a
    /// broken screen.
    @State private var dragLock: DragLock?
    /// True for the life of a drag, and reset by SwiftUI on cancellation too —
    /// a second finger landing mid-drag cancels the gesture without ever
    /// calling `onEnded`, and without this the lock would outlive it.
    @GestureState private var dragActive = false
    /// A finger is on a video's progress strip. The pager and the dismiss keep
    /// out of it until it lifts.
    @State private var scrubbing = false
    /// The video on screen was paused, or is being scrubbed, by hand. Auto-
    /// advance waits: a timer that ran on regardless would take the clip away
    /// from the user who just stopped it.
    @State private var videoHeld = false
    /// The safe area, measured once: the pages run edge to edge, so a video's
    /// controls have to keep clear of the home indicator by hand.
    @State private var safeInsets = EdgeInsets()
    /// Set once a dismiss is committed. The picture finishes the trajectory the
    /// finger started — smaller and gone — before the cover is torn down.
    @State private var isClosing = false
    /// The picture flying between the wall and the player, opening or closing.
    @State private var flight: ViewerFlight?
    /// The player's own bounds in window coordinates: a cell is only worth
    /// flying back to while it is actually on screen.
    @State private var screen: CGRect = .zero
    @State private var autoAdvance: Bool = AutoAdvance.loadEnabled()
    @State private var interval: TimeInterval = AutoAdvance.loadInterval()

    /// 0 at rest, 1 when fully dismissed. Tracks the finger during the drag and
    /// runs to the end on commit.
    private var collapse: CGFloat {
        isClosing ? 1 : ViewerGesture.dismissProgress(translation: dismissTranslation)
    }

    /// Fades out along with the picture leaving, and in as it arrives.
    private var backdropOpacity: CGFloat {
        guard let flight else { return 1 - collapse }
        return flight.atCell ? 0 : 1 - ViewerGesture.dismissProgress(translation: dismissTranslation)
    }

    private enum DragLock {
        case dismiss
        /// A sideways swipe: the pager's.
        case swipe
        /// Anything else — an upward drag, a downward one that may not close
        /// (zoomed), a pinch. Nothing moves, the pager included.
        case still
    }

    private var isDismissing: Bool { dragLock == .dismiss }

    /// Counter, file name and a video's controls: shown on a tap, gone for a
    /// dismiss and while a picture is in flight.
    private var showsInfo: Bool {
        showsChrome && !isDismissing && !isClosing && flight == nil
    }

    private var wraps: Bool {
        ViewerLoop.wraps(count: items.count, totalCount: totalCount, unbounded: unbounded, baseOffset: baseOffset)
    }

    var body: some View {
        ZStack {
            // Fades all the way out so the wall shows through — on iOS the
            // cover's own background is cleared for the same reason.
            Color.black
                .opacity(backdropOpacity)
                .ignoresSafeArea()
                .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: {
                    screen = $0
                }
                // Reports the insets even though it ignores them.
                .onGeometryChange(for: EdgeInsets.self) { $0.safeAreaInsets } action: {
                    safeInsets = $0
                }

            pager
                .scaleEffect(1 - collapse * 0.25)
                // Laid out but unseen during a flight, so the page under the
                // picture has already loaded by the time it lands.
                .opacity(isClosing || flight != nil ? 0 : 1)
                .offset(y: max(dismissTranslation.height, 0))

            if let flight {
                ViewerFlightLayer(flight: flight, url: flightURL(for: flight.item))
            }

            if showsInfo {
                chrome
            }
        }
        // Attached here rather than inside the image page so a video page can be
        // dismissed the same way.
        .simultaneousGesture(dismissGesture)
        .onAppear {
            guard items.indices.contains(startIndex) else { return }
            currentPosition = startIndex
            autoAdvance = AutoAdvance.loadEnabled()
            // Hides the cell only now that the player is up to cover it.
            onFocus?(items[startIndex])
            flyOut(items[startIndex])
        }
        .onChange(of: currentPosition) { _, _ in
            currentScale = 1
            scrubbing = false
            videoHeld = false
            requestMoreIfNearEnd()
            if let index = currentIndex { onFocus?(items[index]) }
            // Without scroll phases the page is taken as settled on arrival.
            if #unavailable(iOS 18, macOS 15) { settleLoop() }
        }
        .task(id: autoAdvanceTaskID) { await runAutoAdvance() }
        // The gesture-state reset is the only signal a *cancelled* drag gives.
        // Without this the picture would stay shrunken and offset after one,
        // and the lock would carry over into the next drag.
        .onChange(of: dragActive) { _, active in
            guard !active else { return }
            if !isClosing, dismissTranslation != .zero {
                withAnimation(.spring(duration: 0.25)) { dismissTranslation = .zero }
            }
            withAnimation(.easeOut(duration: 0.15)) { dragLock = nil }
        }
        #if os(iOS)
        .statusBarHidden()
        #endif
    }

    private var pager: some View {
        ScrollViewReader { proxy in
        ScrollView(.horizontal) {
            LazyHStack(spacing: 0) {
                ForEach(ViewerLoop.pages(count: items.count, wraps: wraps), id: \.self) { index in
                    page(for: items[ViewerLoop.itemIndex(page: index, count: items.count, wraps: wraps) ?? 0], at: index)
                        .containerRelativeFrame(.horizontal)
                        .id(index)
                }
            }
            .scrollTargetLayout()
        }
        .scrollTargetBehavior(.paging)
        .scrollPosition(id: $currentPosition)
        // A zoomed picture pans instead (and turns the page itself, from its
        // edge); a dismiss slides straight down; a scrub moves the playhead.
        // None of them may drag the pager sideways as well.
        .scrollDisabled(isDismissing || dragLock == .still || ViewerGesture.isZoomed(currentScale) || scrubbing)
        .scrollIndicators(.hidden)
        .ignoresSafeArea()
        // On the ScrollView itself, which is a real accessibility element — the
        // same shape as the wall's `masonry-wall`, and unlike a bare container
        // it does not overwrite the identifiers of the pages inside it.
        .accessibilityIdentifier("viewer-pager")
        .modifier(OnScrollIdle(action: settleLoop))
        // Wrapping turns on when a paged folder's last page lands, which puts
        // a new page in front of everything. Pinning the current page back in
        // place keeps the picture from sliding over to its neighbour.
        .onChange(of: wraps) { _, _ in
            guard let currentPosition else { return }
            var transaction = Transaction()
            transaction.disablesAnimations = true
            withTransaction(transaction) { proxy.scrollTo(currentPosition) }
        }
        }
    }

    @ViewBuilder
    private func page(for item: MediaItem, at index: Int) -> some View {
        if item.isVideo {
            // Never on an extra page: settling onto the real one would
            // start the same clip over in a second player.
            VideoPage(
                url: client.videoURL(item.path),
                isActive: currentPosition == index && items.indices.contains(index),
                knownDuration: item.durationSec,
                // Only on the page in view. The pager keeps its neighbours —
                // and, when it wraps, a copy of the last item before the first —
                // laid out off screen, and controls there are controls nobody
                // can see that still answer to accessibility.
                showsControls: showsInfo && currentPosition == index,
                bottomInset: safeInsets.bottom,
                scrubbing: $scrubbing,
                held: $videoHeld,
                onSingleTap: { showsChrome.toggle() }
            )
        } else {
            ZoomableImage(
                displayURL: client.thumbnailURL(item.path),
                originalURL: client.originalURL(item.path),
                aspect: item.aspectRatio,
                scale: currentPosition == index ? $currentScale : .constant(1),
                onSingleTap: { showsChrome.toggle() },
                onEdgeTurn: turnPage
            )
        }
    }

    /// A dismiss is a one-finger drag that locked downward on a picture at fit.
    /// The lock is taken on the first sample — the gesture's minimum distance is
    /// the lock distance — and kept, so a sideways swipe that hooks down stays
    /// a swipe.
    private var dismissGesture: some Gesture {
        DragGesture(minimumDistance: ViewerGesture.directionLockDistance)
            .updating($dragActive) { _, active, _ in active = true }
            .onChanged { value in
                // A drag that starts during the opening or closing animation
                // must not drag a picture that is on its way in or out.
                guard !isClosing, flight == nil else { return }
                if dragLock == nil, let axis = ViewerGesture.lockedAxis(for: value.translation) {
                    let lock: DragLock
                    switch axis {
                    case .horizontal:
                        lock = .swipe
                    case .up:
                        lock = .still
                    case .down:
                        // Zoomed, a drag pans; on a video's progress strip it
                        // belongs to the strip; a second finger makes it a pinch.
                        let dismisses = !ViewerGesture.isZoomed(currentScale)
                            && !scrubbing
                            && MultiTouch.shared.acceptsTap()
                        lock = dismisses ? .dismiss : .still
                    }
                    withAnimation(.easeOut(duration: 0.15)) { dragLock = lock }
                }
                guard dragLock == .dismiss else { return }
                // A second finger mid-drag makes it a pinch: hand the picture
                // back rather than shrinking it under two fingers.
                guard MultiTouch.shared.acceptsTap() else {
                    withAnimation(.spring(duration: 0.25)) {
                        dismissTranslation = .zero
                        dragLock = .still
                    }
                    return
                }
                // No implicit animation during the drag — it must track the finger.
                dismissTranslation = value.translation
            }
            .onEnded { value in
                defer { withAnimation(.easeOut(duration: 0.15)) { dragLock = nil } }
                guard !isClosing, flight == nil, dragLock == .dismiss else { return }
                let commit = ViewerGesture.shouldCommitDismiss(
                    axis: .down,
                    translation: value.translation,
                    velocity: value.velocity,
                    scale: currentScale
                )
                if commit {
                    close()
                } else {
                    withAnimation(.spring(duration: 0.25)) { dismissTranslation = .zero }
                }
            }
    }

    /// One page on, or back, from a zoomed picture's edge — the pager itself is
    /// held still while zoomed. The same one-page move a swipe makes, wrapping
    /// included.
    private func turnPage(_ step: Int) {
        guard let currentPosition else { return }
        let target = currentPosition + step
        guard ViewerLoop.pages(count: items.count, wraps: wraps).contains(target) else { return }
        withAnimation(.easeInOut(duration: 0.3)) {
            self.currentPosition = target
        } completion: {
            settleLoop()
        }
    }

    /// Closes into the current item's cell when it is on screen.
    ///
    /// Otherwise a drag is carried through to the end and the player closes
    /// without the presentation's own slide: that animation starts from a
    /// full-size, opaque player and contradicts the shrinking one the finger
    /// just left. The button, with nothing in flight, keeps the plain cover.
    private func close() {
        guard !isClosing else { return }
        let dragged = dismissTranslation != .zero
        // Not while zoomed: the flight starts from the fitted picture, and the
        // snap back to it would be the first thing the user sees.
        if !ViewerGesture.isZoomed(currentScale),
           let index = currentIndex,
           let cell = cellFrame?(items[index]),
           cell.intersects(screen)
        {
            flight = ViewerFlight(
                item: items[index],
                cell: cell,
                atCell: false,
                scale: 1 - collapse * 0.25,
                offset: max(dismissTranslation.height, 0)
            )
            isClosing = true
            fly(toCell: true) { closeWithoutAnimation() }
        } else if dragged {
            withAnimation(.easeOut(duration: 0.2)) {
                isClosing = true
            } completion: {
                closeWithoutAnimation()
            }
        } else {
            onClose()
        }
    }

    /// Opens out of the tapped cell. The presenter has already shown the cover
    /// without its slide whenever there is a cell to open out of.
    private func flyOut(_ item: MediaItem) {
        guard let cell = cellFrame?(item) else { return }
        flight = ViewerFlight(item: item, cell: cell, atCell: true)
        fly(toCell: false) { flight = nil }
    }

    /// Animates the flight to one end. Deferred a turn so the picture is first
    /// drawn at the end it starts from — set in the same update, SwiftUI would
    /// only ever see the destination.
    private func fly(toCell: Bool, completion: @escaping () -> Void) {
        DispatchQueue.main.async {
            withAnimation(.spring(duration: 0.35, bounce: 0)) {
                flight?.atCell = toCell
            } completion: {
                completion()
            }
        }
    }

    private func closeWithoutAnimation() {
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) { onClose() }
    }

    /// The wall shows a video by its poster, and that is the picture in its cell.
    private func flightURL(for item: MediaItem) -> URL {
        item.isVideo ? client.posterURL(item.path) : client.thumbnailURL(item.path)
    }

    /// Off an extra page and onto the real one it copies. Without animation:
    /// both show the same picture, so the jump cannot be seen.
    private func settleLoop() {
        guard let currentPosition,
              let real = ViewerLoop.settledPage(page: currentPosition, count: items.count, wraps: wraps)
        else { return }
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) { self.currentPosition = real }
    }

    /// The top band (canvas P1/P2): which item of how many, and its file name,
    /// over a scrim so they read on any picture.
    private var chrome: some View {
        VStack(spacing: 0) {
            ZStack {
                VStack(spacing: 2) {
                    Text(counterText)
                        .font(.footnote.monospacedDigit())
                        .foregroundStyle(.white)
                        .accessibilityIdentifier("viewer-counter")
                    if let name = currentItem?.name, !name.isEmpty {
                        Text(name)
                            .font(.footnote)
                            .foregroundStyle(.white.opacity(0.7))
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .accessibilityIdentifier("viewer-filename")
                    }
                }
                // Clear of the buttons either side, so a long name truncates
                // rather than running under them.
                .padding(.horizontal, 104)

                HStack(spacing: 8) {
                    // Desktop only. On iOS a downward swipe closes the player, as
                    // in Photos, and a button for the same thing is just clutter.
                    #if os(macOS)
                    Button(action: close) {
                        Image(systemName: "xmark")
                            .font(.body.weight(.semibold))
                            .foregroundStyle(.white)
                            .frame(width: 36, height: 36)
                    }
                    .buttonStyle(.plain)
                    .glassEffect(.clear.interactive(), in: .circle)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("viewer-close")
                    #endif

                    Spacer()

                    if autoAdvance {
                        Menu {
                            ForEach(AutoAdvance.intervalChoices, id: \.self) { choice in
                                Button("\(Int(choice)) 秒") {
                                    interval = choice
                                    AutoAdvance.storeInterval(choice)
                                }
                            }
                        } label: {
                            Text("\(Int(interval))s")
                                .font(.footnote.monospacedDigit())
                                .foregroundStyle(.white)
                                .padding(.horizontal, 10)
                                .frame(height: 36)
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .glassEffect(.clear.interactive(), in: .capsule)
                        .accessibilityIdentifier("viewer-interval")
                    }

                    Button {
                        autoAdvance.toggle()
                        AutoAdvance.storeEnabled(autoAdvance)
                    } label: {
                        // Not a plain play glyph: on a video page that would
                        // read as the video's own play button.
                        Image(systemName: autoAdvance ? "pause.rectangle" : "play.rectangle.on.rectangle")
                            .font(.body)
                            .foregroundStyle(.white)
                            .frame(width: 36, height: 36)
                    }
                    .buttonStyle(.plain)
                    .glassEffect(.clear.interactive(), in: .circle)
                    .accessibilityLabel(autoAdvance ? "停止自动播放" : "自动播放")
                    .accessibilityIdentifier("viewer-autoadvance")
                }
            }
            .padding(.horizontal, 16)
            .padding(.top, 8)

            Spacer()
        }
        .background(alignment: .top) {
            LinearGradient(colors: [.black.opacity(0.55), .clear], startPoint: .top, endPoint: .bottom)
                .frame(height: 150)
                .ignoresSafeArea(edges: .top)
                // Decoration only: a tap or a swipe up there belongs to the page.
                .allowsHitTesting(false)
        }
        .transition(.opacity)
    }

    private var counterText: String {
        let position = baseOffset + (currentIndex ?? 0) + 1
        // An unbounded stream has no denominator to show. Printing the loaded
        // count there would be a lie that shrinks every time a batch lands.
        guard !unbounded else { return "\(position)" }
        // The folder's real total, not just what happens to be loaded.
        let total = max(totalCount ?? (baseOffset + items.count), baseOffset + items.count)
        return "\(position) / \(total)"
    }

    private var currentItem: MediaItem? {
        currentIndex.map { items[$0] }
    }

    private var currentIndex: Int? {
        guard let currentPosition else { return nil }
        return ViewerLoop.itemIndex(page: currentPosition, count: items.count, wraps: wraps)
    }

    /// Re-created whenever something should restart the timer.
    private var autoAdvanceTaskID: String {
        "\(autoAdvance)-\(interval)-\(currentPosition ?? -1)-\(videoHeld)"
    }

    private func runAutoAdvance() async {
        guard autoAdvance, !videoHeld, items.count > 1 else { return }
        guard let index = currentIndex else { return }
        // A video gets its full duration; a 3s timer would tear a long clip down
        // three seconds in.
        let dwell = AutoAdvance.dwellTime(for: items[index], interval: interval)
        try? await Task.sleep(nanoseconds: UInt64(dwell * 1_000_000_000))
        guard !Task.isCancelled, autoAdvance else { return }
        guard let now = currentIndex,
              // The same rule as swiping: the loaded end of a folder still
              // paging in waits for the next page instead of restarting.
              let next = AutoAdvance.nextIndex(
                  current: now, count: items.count, wraps: wraps
              )
        else { return }
        if next < now {
            // Onto the extra page that repeats the first, the same one-page
            // move a swipe makes, then off it onto the real first page.
            // Animating straight to page 0 would sweep across the whole pager.
            withAnimation(.easeInOut(duration: 0.3)) {
                currentPosition = items.count
            } completion: {
                settleLoop()
            }
        } else {
            withAnimation(.easeInOut(duration: 0.3)) { currentPosition = next }
        }
    }

    private func requestMoreIfNearEnd() {
        guard let onNearEnd, let index = currentIndex else { return }
        if index >= items.count - ViewerView.prefetchMargin { onNearEnd() }
    }

    /// How close to the loaded end triggers another page.
    static let prefetchMargin = 10
}

/// Runs `action` whenever the scroll view comes to rest, on systems that report
/// scroll phases.
private struct OnScrollIdle: ViewModifier {
    let action: () -> Void

    func body(content: Content) -> some View {
        if #available(iOS 18, macOS 15, *) {
            content.onScrollPhaseChange { _, phase in
                if phase == .idle { action() }
            }
        } else {
            content
        }
    }
}

/// Pinch/double-tap zoom over a remote image.
struct ZoomableImage: View {
    let displayURL: URL
    let originalURL: URL
    /// Width over height: where the fitted picture's edges are, so a pan can
    /// stop at them.
    let aspect: Double
    @Binding var scale: CGFloat
    let onSingleTap: () -> Void
    /// A swipe from a zoomed picture's edge: +1 the next item, −1 the previous.
    let onEdgeTurn: (Int) -> Void

    @State private var steadyScale: CGFloat = 1
    @State private var offset: CGSize = .zero
    @State private var steadyOffset: CGSize = .zero
    /// Sticky across the gesture: the tier changes only when the pinch ends, so
    /// hovering around the threshold cannot thrash the URL and flash the
    /// placeholder. See ViewerGesture.originalEnter/ExitScale.
    @State private var usesOriginal = false
    @State private var container: CGSize = .zero
    /// What the current pan turned out to be once its direction locked.
    @State private var panLock: PanLock?
    @GestureState private var panning = false
    @GestureState private var pinching = false

    private enum PanLock {
        case pan
        case turn(Int)
    }

    private var fitted: CGSize {
        ViewerZoom.fit(aspect: aspect, in: CGRect(origin: .zero, size: container)).size
    }

    private func limit(at scale: CGFloat) -> CGSize {
        ViewerGesture.panLimit(fitted: fitted, container: container, scale: scale)
    }

    var body: some View {
        KFImage(usesOriginal ? originalURL : displayURL)
            .placeholder { ProgressView().tint(.white) }
            .resizable()
            .scaledToFit()
            .scaleEffect(scale)
            .offset(offset)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            // The whole page answers, not just the picture: a tap on the black
            // beside a wide photo still toggles the chrome, and a double tap
            // there still zooms.
            .contentShape(Rectangle())
            .onGeometryChange(for: CGSize.self) { $0.size } action: { container = $0 }
            .gesture(magnification)
            // Masked off while un-zoomed. Leaving it live at 1x let it claim
            // horizontal drags and the pager would miss swipes — `.subviews`
            // removes it from recognition entirely rather than letting it
            // recognise and then bail out in the callback (which is too late).
            .simultaneousGesture(pan, including: ViewerGesture.allowsPan(scale: scale) ? .all : .subviews)
            .onTapGesture(count: 2) { location in toggleZoom(at: location) }
            .onTapGesture { onSingleTap() }
            // The pager keeps adjacent pages alive, so a page revisited after
            // paging away still holds its old steadyScale/offset/usesOriginal.
            // Only `scale` is externalised; syncing the rest off it is what stops
            // the next pinch from jumping straight back to the old magnification.
            // Not mid-pinch: a pinch passing below fit would reset the scale it
            // is still multiplying.
            .onChange(of: scale) { _, new in
                guard !ViewerGesture.isZoomed(new), !pinching else { return }
                steadyScale = 1
                usesOriginal = false
                resetPan()
            }
            // A pinch cancelled mid-way (a call coming in, say) never reaches
            // onEnded either, and would leave the picture below fit.
            .onChange(of: pinching) { _, active in
                guard !active else { return }
                settlePinch()
            }
            // A pan cancelled by a second finger never reaches onEnded.
            .onChange(of: panning) { _, active in
                guard !active else { return }
                steadyOffset = offset
                panLock = nil
            }
    }

    private var magnification: some Gesture {
        MagnifyGesture()
            .updating($pinching) { _, active, _ in active = true }
            .onChanged { value in
                // No implicit animation here: animating a continuously updated
                // value is what made the picture judder. Below fit is allowed
                // while the fingers are down, as give.
                scale = ViewerGesture.liveScale(steadyScale * value.magnification)
            }
            .onEnded { _ in settlePinch() }
    }

    /// Where a pinch comes to rest: springs back from below fit — it never
    /// closes the player — and keeps a magnified picture inside its edges.
    private func settlePinch() {
        let settled = ViewerGesture.clampScale(scale)
        guard settled != scale || steadyScale != settled else { return }
        steadyScale = settled
        usesOriginal = ViewerGesture.shouldUseOriginal(
            scale: settled, currentlyUsingOriginal: usesOriginal
        )
        withAnimation(.spring(duration: 0.25)) {
            scale = settled
            if ViewerGesture.isZoomed(settled) {
                offset = ViewerGesture.clampOffset(offset, limit: limit(at: settled))
            } else {
                offset = .zero
            }
        }
        steadyOffset = offset
    }

    /// Pans within the picture's edges. A sideways swipe that starts at an edge
    /// turns the page instead (ViewerGesture.edgeTurn).
    private var pan: some Gesture {
        DragGesture()
            .updating($panning) { _, active, _ in active = true }
            .onChanged { value in
                if panLock == nil, let axis = ViewerGesture.lockedAxis(for: value.translation) {
                    let turn = ViewerGesture.edgeTurn(
                        restingOffset: steadyOffset, limit: limit(at: scale),
                        axis: axis, translation: value.translation
                    )
                    panLock = turn.map { .turn($0) } ?? .pan
                }
                if case .turn = panLock { return }
                let raw = CGSize(
                    width: steadyOffset.width + value.translation.width,
                    height: steadyOffset.height + value.translation.height
                )
                offset = ViewerGesture.clampOffset(raw, limit: limit(at: scale))
            }
            .onEnded { value in
                defer { panLock = nil }
                if case .turn(let step) = panLock,
                   ViewerGesture.commitsEdgeTurn(step: step, translation: value.translation)
                {
                    onEdgeTurn(step)
                    return
                }
                steadyOffset = offset
            }
    }

    /// Double tap zooms to 2× about the tapped spot, or back to fit.
    private func toggleZoom(at point: CGPoint) {
        let target = ViewerGesture.scaleAfterDoubleTap(current: scale)
        let targetOffset = ViewerGesture.isZoomed(target)
            ? ViewerGesture.offsetZooming(at: point, in: container, fitted: fitted, to: target)
            : .zero
        withAnimation(.spring(duration: 0.28)) {
            scale = target
            offset = targetOffset
        }
        steadyScale = target
        steadyOffset = targetOffset
        usesOriginal = ViewerGesture.shouldUseOriginal(
            scale: target, currentlyUsingOriginal: usesOriginal
        )
    }

    private func resetPan() {
        offset = .zero
        steadyOffset = .zero
    }
}

/// A video page: the picture, and over its bottom edge a pause button, the
/// time and a progress bar (canvas P2). The player is only created for the page
/// actually on screen, so swiping through a wall of videos does not spin up
/// dozens of decoders.
///
/// No zoom and no double tap: a video is watched at fit.
struct VideoPage: View {
    let url: URL
    let isActive: Bool
    /// From the listing, so the total reads right before the file has said.
    let knownDuration: Double?
    let showsControls: Bool
    /// The pages run under the home indicator; the controls must not.
    let bottomInset: CGFloat
    /// Told while a finger is on the progress strip, so the player keeps the
    /// pager and the dismiss out of it.
    @Binding var scrubbing: Bool
    /// Told while the user holds the clip — paused by hand, or being scrubbed —
    /// so auto-advance waits for them.
    @Binding var held: Bool
    /// On the picture only: a press on the controls, or a scrub ending, is not
    /// a request to hide them.
    let onSingleTap: () -> Void

    @State private var playback = VideoPlayback()
    @Environment(\.scenePhase) private var scenePhase
    @State private var scrubOrigin: Double?
    /// Which way the finger on the strip went, decided once (the player's own
    /// 10pt lock): only a sideways drag scrubs.
    @State private var scrubAxis: ViewerGesture.DragAxis?
    @State private var trackWidth: CGFloat = 0
    @GestureState private var scrubActive = false

    private var duration: Double {
        playback.duration > 0 ? playback.duration : (knownDuration ?? 0)
    }

    var body: some View {
        ZStack(alignment: .bottom) {
            surface
            // A clip that cannot play has nothing to control.
            if showsControls && !playback.failed {
                controls
                    .transition(.opacity)
            }
        }
        .onChange(of: isActive, initial: true) { _, active in
            if active {
                playback.start(url)
                // A page made current while the app is in the background (a
                // link, a sequence growing) must not take the GPU there.
                if scenePhase == .background { playback.suspend() }
            } else {
                playback.release()
            }
        }
        // Correct regardless of the call site: if a caller reuses this view for
        // a different video without changing its identity, the URL change alone
        // must swap the player. Otherwise the first clip keeps playing.
        .onChange(of: url) { _, newURL in
            playback.release()
            guard isActive else { return }
            playback.start(newURL)
            if scenePhase == .background { playback.suspend() }
        }
        .onChange(of: playback.pausedByUser || scrubAxis == .horizontal) { _, holding in
            guard isActive else { return }
            held = holding
        }
        .onChange(of: scrubActive) { _, active in
            // A scrub cancelled mid-drag never reaches onEnded; a strip left
            // marked busy would freeze the pager for good.
            guard !active else { return }
            endScrub()
        }
        .onChange(of: scenePhase) { _, phase in
            guard isActive else { return }
            switch phase {
            case .background: playback.suspend()
            case .active: playback.resume()
            default: break
            }
        }
        .onDisappear { playback.release() }
    }

    @ViewBuilder
    private var surface: some View {
        Group {
            if playback.failed {
                ZStack {
                    Color.black
                    Text("无法播放此视频")
                        .font(.callout)
                        .foregroundStyle(.white.opacity(0.8))
                }
            } else if let engine = playback.player {
                PlayerSurface(engine: engine)
            } else {
                Color.black
            }
        }
        .contentShape(Rectangle())
        // A video does not zoom, so a double tap does nothing — declared, so
        // that it is not read as two single taps flicking the controls.
        .onTapGesture(count: 2) {}
        .onTapGesture { onSingleTap() }
        // Lets the E2E tell a video page from an image page without knowing
        // anything about the library's contents.
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(playback.failed ? "无法播放此视频" : "视频")
        .accessibilityIdentifier("viewer-video")
    }

    private var controls: some View {
        HStack(spacing: 12) {
            Button {
                playback.togglePlay()
            } label: {
                Image(systemName: playback.isPlaying ? "pause.fill" : "play.fill")
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(width: 44, height: 44)
            }
            .buttonStyle(.plain)
            .glassEffect(.clear.interactive(), in: .circle)
            .accessibilityLabel(playback.isPlaying ? "暂停" : "播放")
            .accessibilityIdentifier("video-playpause")

            // The rest of the strip is the scrub zone: a sideways drag anywhere
            // in it moves the playhead, not the page.
            HStack(spacing: 12) {
                Text(WallCell.formatDuration(playback.current))
                    .frame(minWidth: 36, alignment: .leading)
                    .accessibilityIdentifier("video-time")
                track
                Text(WallCell.formatDuration(duration))
                    .foregroundStyle(.white.opacity(0.7))
                    .frame(minWidth: 36, alignment: .trailing)
            }
            .font(.footnote.monospacedDigit())
            .foregroundStyle(.white)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
            .gesture(scrub)
        }
        .frame(height: VideoScrub.zoneHeight)
        .padding(.horizontal, 16)
        .padding(.bottom, max(bottomInset - 12, 8))
        .background(alignment: .bottom) {
            LinearGradient(colors: [.clear, .black.opacity(0.55)], startPoint: .top, endPoint: .bottom)
                .frame(height: VideoScrub.zoneHeight + bottomInset + 40)
                .allowsHitTesting(false)
        }
    }

    private var track: some View {
        let fraction = VideoScrub.progress(current: playback.current, duration: duration)
        return GeometryReader { geometry in
            let width = geometry.size.width
            ZStack(alignment: .leading) {
                Capsule().fill(.white.opacity(0.3))
                    .frame(height: 4)
                Capsule().fill(Color.accentColor)
                    .frame(width: width * fraction, height: 4)
                Circle().fill(.white)
                    .frame(width: 14, height: 14)
                    .offset(x: width * fraction - 7)
            }
            .frame(maxHeight: .infinity)
        }
        .frame(height: 14)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { trackWidth = $0 }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("播放进度")
        .accessibilityValue("\(WallCell.formatDuration(playback.current)) / \(WallCell.formatDuration(duration))")
        .accessibilityAdjustableAction { direction in
            let step: Double = direction == .increment ? 10 : -10
            playback.seek(to: min(max(playback.current + step, 0), duration), precise: true)
        }
        .accessibilityIdentifier("video-progress")
    }

    /// Down at once — minimum distance zero — so the pager is already held still
    /// by the time the finger has moved far enough for it to start a swipe.
    /// The playhead only moves once the drag has locked sideways; a drag that
    /// locks any other way, or a tap, leaves it where it was.
    private var scrub: some Gesture {
        DragGesture(minimumDistance: 0)
            .updating($scrubActive) { _, active, _ in active = true }
            .onChanged { value in
                if scrubOrigin == nil {
                    scrubOrigin = playback.current
                    scrubbing = true
                }
                if scrubAxis == nil, let axis = ViewerGesture.lockedAxis(for: value.translation) {
                    scrubAxis = axis
                    if axis == .horizontal {
                        playback.beginScrub()
                    } else {
                        scrubbing = false
                    }
                }
                guard scrubAxis == .horizontal, let origin = scrubOrigin else { return }
                playback.seek(
                    to: VideoScrub.time(from: origin, dragged: value.translation.width, trackWidth: trackWidth, duration: duration),
                    precise: false
                )
            }
            .onEnded { value in
                if scrubAxis == .horizontal, let origin = scrubOrigin {
                    playback.finishScrub(
                        at: VideoScrub.time(from: origin, dragged: value.translation.width, trackWidth: trackWidth, duration: duration)
                    )
                } else {
                    playback.endScrub()
                }
                resetScrub()
            }
    }

    /// A scrub cancelled mid-drag never reaches onEnded; a strip left marked
    /// busy would freeze the pager for good.
    private func endScrub() {
        guard scrubOrigin != nil || scrubbing else { return }
        playback.endScrub()
        resetScrub()
    }

    private func resetScrub() {
        scrubOrigin = nil
        scrubAxis = nil
        scrubbing = false
    }
}

/// The state of the clip on a video page: the player, and the time and play
/// state its controls show.
@Observable
@MainActor
final class VideoPlayback {
    private(set) var player: MPVEngine?
    private(set) var isPlaying = false
    private(set) var current: Double = 0
    private(set) var duration: Double = 0
    /// Paused with the button, as opposed to stopped at the end of the clip.
    private(set) var pausedByUser = false
    /// mpv could not open or decode the clip.
    private(set) var failed = false

    /// What mpv last reported. Playing is neither paused nor at the end; a
    /// tap sets `isPlaying` ahead of the reports, which then confirm it.
    @ObservationIgnored private var paused = false
    @ObservationIgnored private var atEnd = false
    /// Which engine is current. Reports already on their way from a released
    /// engine must not land on the next clip.
    @ObservationIgnored private var generation = 0
    /// While a finger drags the playhead the player's own time reports trail
    /// the seeks and would pull the knob back under the finger.
    @ObservationIgnored private var isScrubbing = false
    /// The exact seek where the finger lifted, until the clock reads near it:
    /// reports before that are from before it. The deadline lets go of a seek
    /// that never lands.
    @ObservationIgnored private var landing: (target: Double, deadline: Date)?
    /// Whether to play on when the app comes back to the foreground.
    @ObservationIgnored private var resumesInForeground = false

    func start(_ url: URL) {
        if player == nil {
            generation += 1
            let generation = generation
            let engine = MPVEngine { [weak self] event in
                DispatchQueue.main.async {
                    MainActor.assumeIsolated { self?.apply(event, from: generation) }
                }
            }
            player = engine
            engine.load(url)
        }
        guard !failed else { return }
        player?.setPaused(false)
        isPlaying = true
        pausedByUser = false
    }

    private func apply(_ event: MPVEngine.Event, from generation: Int) {
        guard generation == self.generation, player != nil else { return }
        switch event {
        case .time(let time):
            if let landing {
                guard abs(time - landing.target) < 1 || Date() > landing.deadline else { return }
                self.landing = nil
                isScrubbing = false
            }
            if !isScrubbing { current = time }
        case .duration(let length):
            if length > 0 { duration = length }
        case .paused(let value):
            paused = value
            isPlaying = !paused && !atEnd
        case .ended(let value):
            atEnd = value
            isPlaying = !paused && !atEnd
            if value, duration > 0, landing == nil, !isScrubbing { current = duration }
        case .failed:
            failed = true
            isPlaying = false
        }
    }

    func togglePlay() {
        guard let player, !failed else { return }
        if isPlaying {
            player.setPaused(true)
            isPlaying = false
            pausedByUser = true
        } else {
            // Play at the end starts the clip over.
            if atEnd || (duration > 0 && current >= duration - 0.25) {
                player.replay()
                current = 0
            } else {
                player.setPaused(false)
            }
            isPlaying = true
            pausedByUser = false
        }
    }

    func beginScrub() {
        isScrubbing = true
        landing = nil
    }

    func endScrub() {
        isScrubbing = false
        landing = nil
    }

    /// The exact seek where the finger lifts. The knob stays where the finger
    /// left it until the seek has landed.
    func finishScrub(at seconds: Double) {
        current = seconds
        guard let player else {
            endScrub()
            return
        }
        isScrubbing = true
        landing = (seconds, Date().addingTimeInterval(2))
        player.seek(to: seconds, exact: true)
    }

    /// Imprecise while the finger moves — a frame-exact seek per sample makes
    /// the drag stutter — and exact where it lifts or a step lands.
    func seek(to seconds: Double, precise: Bool) {
        current = seconds
        if precise {
            isScrubbing = true
            landing = (seconds, Date().addingTimeInterval(2))
        }
        player?.seek(to: seconds, exact: precise)
    }

    /// The app is going to the background: stop, so nothing is drawn there —
    /// iOS does not let a background app use the GPU.
    func suspend() {
        guard let player else { return }
        resumesInForeground = isPlaying
        player.setPaused(true)
    }

    /// Back in the foreground: the frame drawn again, and playing again if it
    /// was.
    func resume() {
        guard let player else { return }
        player.redraw()
        if resumesInForeground {
            player.setPaused(false)
            isPlaying = true
        }
        resumesInForeground = false
    }

    /// Frees the player, not just pauses it: a paused player on a remote URL
    /// holds its buffer and connection open.
    func release() {
        player?.shutdown()
        player = nil
        generation += 1
        isPlaying = false
        pausedByUser = false
        failed = false
        current = 0
        duration = 0
        paused = false
        atEnd = false
        isScrubbing = false
        landing = nil
        resumesInForeground = false
    }
}

/// The picture of a video with no controls of its own — the page draws them.
#if os(iOS)
private struct PlayerSurface: UIViewRepresentable {
    let engine: MPVEngine

    func makeUIView(context: Context) -> HostView {
        let view = HostView()
        view.backgroundColor = .black
        view.host(engine.layer)
        return view
    }

    func updateUIView(_ view: HostView, context: Context) {
        view.host(engine.layer)
    }

    final class HostView: UIView {
        private var hosted: CAMetalLayer?

        func host(_ metal: CAMetalLayer) {
            guard metal.superlayer !== layer else { return }
            // Only take down what is still ours: a layer since moved to another
            // host belongs to that one now.
            if let hosted, hosted.superlayer === layer { hosted.removeFromSuperlayer() }
            layer.addSublayer(metal)
            hosted = metal
            setNeedsLayout()
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            guard let hosted, hosted.superlayer === layer else { return }
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            let scale = traitCollection.displayScale
            hosted.contentsScale = scale
            hosted.frame = bounds
            hosted.drawableSize = CGSize(width: bounds.width * scale, height: bounds.height * scale)
            CATransaction.commit()
        }
    }
}
#else
private struct PlayerSurface: NSViewRepresentable {
    let engine: MPVEngine

    func makeNSView(context: Context) -> HostView {
        let view = HostView()
        view.host(engine.layer)
        return view
    }

    func updateNSView(_ view: HostView, context: Context) {
        view.host(engine.layer)
    }

    final class HostView: NSView {
        private var hosted: CAMetalLayer?

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
            layer?.backgroundColor = NSColor.black.cgColor
        }

        required init?(coder: NSCoder) { nil }

        func host(_ metal: CAMetalLayer) {
            guard let layer, metal.superlayer !== layer else { return }
            if let hosted, hosted.superlayer === layer { hosted.removeFromSuperlayer() }
            layer.addSublayer(metal)
            hosted = metal
            needsLayout = true
        }

        /// Moving between a Retina and a non-Retina screen changes the scale
        /// without changing the layout.
        override func viewDidChangeBackingProperties() {
            super.viewDidChangeBackingProperties()
            needsLayout = true
        }

        override func layout() {
            super.layout()
            guard let hosted, hosted.superlayer === layer else { return }
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            let scale = window?.backingScaleFactor ?? 2
            hosted.contentsScale = scale
            hosted.frame = bounds
            hosted.drawableSize = CGSize(width: bounds.width * scale, height: bounds.height * scale)
            CATransaction.commit()
        }
    }
}
#endif
