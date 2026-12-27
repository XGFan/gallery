import CoreGraphics
import Foundation

/// Gesture arbitration for the full-screen viewer.
///
/// Pure on purpose: these are the decisions that went wrong on device (swipes
/// dropping, zoom juddering) and they are impossible to test through the UI.
enum ViewerGesture {
    /// Below this the image is considered "not zoomed". Not exactly 1.0 because
    /// a pinch that ends a hair above 1 should still behave as un-zoomed.
    static let zoomEpsilon: CGFloat = 1.01

    static func isZoomed(_ scale: CGFloat) -> Bool { scale > zoomEpsilon }

    /// Panning is only meaningful once the image is larger than the screen.
    /// While un-zoomed the horizontal drag belongs to the pager and the vertical
    /// drag belongs to dismiss — so the pan gesture must not be attached at all.
    static func allowsPan(scale: CGFloat) -> Bool { isZoomed(scale) }

    // MARK: - Direction lock

    /// Which way a one-finger drag is going. Decided once per drag.
    enum DragAxis: Equatable, Sendable {
        case horizontal
        case down
        case up
    }

    /// How far the finger travels before the drag's direction is decided.
    static let directionLockDistance: CGFloat = 10
    /// Within this many degrees of horizontal a drag is a sideways swipe;
    /// anything steeper is a vertical one.
    static let horizontalConeDegrees: Double = 30

    /// The direction a drag commits to, or nil while it is still too short to
    /// tell.
    ///
    /// The caller keeps the first answer for the rest of the drag. A swipe that
    /// starts sideways and hooks downward is still a swipe: deciding sample by
    /// sample is what let a curved swipe both page *and* close the player.
    static func lockedAxis(for translation: CGSize) -> DragAxis? {
        let dx = abs(Double(translation.width))
        let dy = Double(translation.height)
        guard (dx * dx + dy * dy).squareRoot() >= Double(directionLockDistance) else { return nil }
        let degrees = atan2(abs(dy), dx) * 180 / .pi
        if degrees <= horizontalConeDegrees { return .horizontal }
        return dy > 0 ? .down : .up
    }

    static let dismissDistanceThreshold: CGFloat = 120
    static let dismissVelocityThreshold: CGFloat = 800
    /// Even a fast flick must travel this far. Without it a short flick that
    /// locked downward closes the player on what the user experienced as a tap
    /// that slipped.
    static let dismissMinimumTravel: CGFloat = 60

    /// Commit the dismiss on either a long enough drag or a fast enough flick —
    /// only for a drag that locked downward, and never while zoomed: there a
    /// drag pans.
    static func shouldCommitDismiss(axis: DragAxis?, translation: CGSize, velocity: CGSize, scale: CGFloat) -> Bool {
        guard axis == .down, !isZoomed(scale) else { return false }
        if translation.height > dismissDistanceThreshold { return true }
        return velocity.height > dismissVelocityThreshold
            && translation.height > dismissMinimumTravel
    }

    /// Visual feedback while dragging to dismiss: 1 → 0 as the drag progresses.
    static func dismissProgress(translation: CGSize) -> CGFloat {
        guard translation.height > 0 else { return 0 }
        return min(translation.height / (dismissDistanceThreshold * 2), 1)
    }

    // MARK: - Image tier

    /// Enter the original above this magnification…
    static let originalEnterScale: CGFloat = 1.8
    /// …and fall back to the cheaper tier only below this one.
    ///
    /// The gap is deliberate. With a single threshold, a pinch that hovers around
    /// it swaps the KFImage's URL repeatedly — each swap tears the view down and
    /// re-enters the placeholder, which is what reads as the picture "jumping".
    static let originalExitScale: CGFloat = 1.4

    static func shouldUseOriginal(scale: CGFloat, currentlyUsingOriginal: Bool) -> Bool {
        currentlyUsingOriginal ? scale > originalExitScale : scale > originalEnterScale
    }

    // MARK: - Zoom

    static let maxScale: CGFloat = 6
    static let doubleTapScale: CGFloat = 2
    /// How far a pinch may go below fit while the fingers are down. It springs
    /// back on release: pinching in never closes the player.
    static let minLiveScale: CGFloat = 0.75

    /// Where a pinch settles once the fingers lift.
    static func clampScale(_ scale: CGFloat) -> CGFloat {
        min(max(scale, 1), maxScale)
    }

    /// Where a pinch may be while the fingers are still down.
    static func liveScale(_ scale: CGFloat) -> CGFloat {
        min(max(scale, minLiveScale), maxScale)
    }

    /// Double tap toggles between fit and a fixed magnification.
    static func scaleAfterDoubleTap(current: CGFloat) -> CGFloat {
        isZoomed(current) ? 1 : doubleTapScale
    }

    // MARK: - Panning a zoomed picture

    /// How far a picture at `scale` can move off centre before an edge of it
    /// comes away from the side of the screen. Zero on an axis where the
    /// magnified picture still fits.
    static func panLimit(fitted: CGSize, container: CGSize, scale: CGFloat) -> CGSize {
        CGSize(
            width: max(0, (fitted.width * scale - container.width) / 2),
            height: max(0, (fitted.height * scale - container.height) / 2)
        )
    }

    /// Panning stops at the edge rather than dragging black onto the screen.
    static func clampOffset(_ offset: CGSize, limit: CGSize) -> CGSize {
        CGSize(
            width: min(max(offset.width, -limit.width), limit.width),
            height: min(max(offset.height, -limit.height), limit.height)
        )
    }

    /// Where a double tap at `point` leaves the picture: magnified about the
    /// tapped spot, so what was under the finger stays under it — as far as the
    /// edges allow.
    static func offsetZooming(at point: CGPoint, in container: CGSize, fitted: CGSize, to scale: CGFloat) -> CGSize {
        let fromCentre = CGSize(width: point.x - container.width / 2, height: point.y - container.height / 2)
        let raw = CGSize(width: fromCentre.width * (1 - scale), height: fromCentre.height * (1 - scale))
        return clampOffset(raw, limit: panLimit(fitted: fitted, container: container, scale: scale))
    }

    /// Slack in deciding that a picture rests against an edge.
    static let edgeTolerance: CGFloat = 0.5
    /// How far the swipe from the edge must travel to turn the page.
    static let edgeTurnDistance: CGFloat = 40

    /// Whether a drag that locked onto turning the page ends far enough *that
    /// way*. Signed: a swipe that set off towards the next item and was pulled
    /// back past where it started does not turn at all.
    static func commitsEdgeTurn(step: Int, translation: CGSize) -> Bool {
        step > 0 ? translation.width <= -edgeTurnDistance : translation.width >= edgeTurnDistance
    }

    /// Which way a drag on a zoomed picture turns the page, if it does: +1 the
    /// next item, −1 the previous.
    ///
    /// Only a sideways drag that *starts* with the picture already against the
    /// edge does. The drag that brings it there stops at the edge, and the user
    /// lifts and swipes again to move on — so a pan never turns the page by
    /// overshooting.
    static func edgeTurn(restingOffset offset: CGSize, limit: CGSize, axis: DragAxis?, translation: CGSize) -> Int? {
        guard axis == .horizontal else { return nil }
        // Offset +limit shows the picture's left edge; swiping right from there
        // goes back. −limit shows its right edge; swiping left goes on.
        if translation.width < 0, offset.width <= -limit.width + edgeTolerance { return 1 }
        if translation.width > 0, offset.width >= limit.width - edgeTolerance { return -1 }
        return nil
    }
}

/// Dragging along a video's progress bar.
enum VideoScrub {
    /// The strip at the bottom of a video page where a sideways drag moves the
    /// playhead instead of the page.
    static let zoneHeight: CGFloat = 88

    /// Relative, not absolute: the playhead moves by as much of the clip as the
    /// finger moves along the track, wherever the drag started. Grabbing the
    /// strip anywhere does not first jump the playhead under the finger.
    static func time(from origin: Double, dragged dx: CGFloat, trackWidth: CGFloat, duration: Double) -> Double {
        guard trackWidth > 0, duration > 0 else { return origin }
        return min(max(origin + Double(dx / trackWidth) * duration, 0), duration)
    }

    static func progress(current: Double, duration: Double) -> Double {
        guard duration > 0 else { return 0 }
        return min(max(current / duration, 0), 1)
    }
}

/// The player's one adjustable dimension (GLOSSARY.md). The swipe axis is
/// deliberately not an option — it is a fixed convention, see docs/adr/0006 —
/// and neither is the order: since docs/adr/0008 the player simply plays the
/// sequence it is handed and does not know or care where it came from.
enum AutoAdvance {
    static let defaultInterval: TimeInterval = 3
    static let intervalChoices: [TimeInterval] = [2, 3, 5, 8, 15]

    private static let intervalKey = "viewer.autoAdvanceInterval"
    private static let enabledKey = "viewer.autoAdvance"

    static func loadInterval() -> TimeInterval {
        let stored = UserDefaults.standard.double(forKey: intervalKey)
        return intervalChoices.contains(stored) ? stored : defaultInterval
    }

    static func storeInterval(_ value: TimeInterval) {
        UserDefaults.standard.set(value, forKey: intervalKey)
    }

    static func loadEnabled() -> Bool { UserDefaults.standard.bool(forKey: enabledKey) }
    static func storeEnabled(_ value: Bool) { UserDefaults.standard.set(value, forKey: enabledKey) }

    /// How long to dwell on an item before advancing.
    ///
    /// A video is given its full duration: a 3-second timer would tear down a
    /// five-minute clip three seconds in, killing playback and the connection.
    /// The chosen rule is "photos use the interval, videos play to the end",
    /// falling back to the interval when the duration is unknown.
    static func dwellTime(for item: MediaItem, interval: TimeInterval) -> TimeInterval {
        guard item.isVideo else { return interval }
        guard let duration = item.durationSec, duration > 0 else { return interval }
        return Swift.max(interval, duration)
    }

    /// Advancing wraps in a bounded sequence: reaching the end continues from
    /// the start, so leaving a slideshow running never silently stops.
    ///
    /// An unbounded one must not wrap. A `random` stream has no "round" to
    /// complete (docs/adr/0008) — wrapping there would teleport back to sample
    /// #1 whenever the next batch had not landed yet, inventing exactly the
    /// cycle that ADR says does not exist. Waiting in place is right: the batch
    /// is already on its way.
    static func nextIndex(current: Int, count: Int, wraps: Bool = true) -> Int? {
        guard count > 0 else { return nil }
        guard current >= 0, current < count else { return wraps ? 0 : nil }
        guard current + 1 < count else { return wraps ? 0 : nil }
        return current + 1
    }
}

/// Swiping past the last item lands on the first, and back past the first
/// lands on the last.
///
/// The pager carries an extra page at each end — after the last, a copy of the
/// first; before the first, a copy of the last — and jumps onto the real page
/// once the swipe settles. The swipe itself is an ordinary one-page move
/// instead of a sweep across the whole sequence.
enum ViewerLoop {
    /// Only a sequence that is all there wraps. Past the loaded end of a paged
    /// folder lies its next page, not its first item; a target window starting
    /// at a non-zero `baseOffset` is missing the items before it; and a `random`
    /// stream has no end to wrap at (docs/adr/0008).
    static func wraps(count: Int, totalCount: Int?, unbounded: Bool, baseOffset: Int = 0) -> Bool {
        guard !unbounded, baseOffset == 0, count > 1 else { return false }
        return count >= (totalCount ?? count)
    }

    /// The pager's pages. Item `i` is page `i`; the extra pages are `-1` and
    /// `count`.
    static func pages(count: Int, wraps: Bool) -> Range<Int> {
        wraps ? -1..<(count + 1) : 0..<count
    }

    /// The item a page shows.
    static func itemIndex(page: Int, count: Int, wraps: Bool) -> Int? {
        if wraps, page == count { return 0 }
        if wraps, page == -1 { return count - 1 }
        return (0..<count).contains(page) ? page : nil
    }

    /// The real page to jump to once the pager comes to rest on an extra one;
    /// nil when it is already on a real page.
    static func settledPage(page: Int, count: Int, wraps: Bool) -> Int? {
        guard wraps, page == -1 || page == count else { return nil }
        return itemIndex(page: page, count: count, wraps: wraps)
    }
}

/// Geometry of the picture flying between its cell on the wall and the player.
enum ViewerZoom {
    /// Where a picture sits when fitted whole inside `bounds` — the player.
    static func fit(aspect: Double, in bounds: CGRect) -> CGRect {
        place(aspect: aspect, in: bounds, fill: false)
    }

    /// Where a picture sits when cropped to fill `bounds` — a wall cell.
    static func fill(aspect: Double, in bounds: CGRect) -> CGRect {
        place(aspect: aspect, in: bounds, fill: true)
    }

    private static func place(aspect: Double, in bounds: CGRect, fill: Bool) -> CGRect {
        guard aspect > 0, bounds.width > 0, bounds.height > 0 else { return bounds }
        let ratio = CGFloat(aspect)
        let widthLimited = (bounds.width / bounds.height < ratio) != fill
        let size = widthLimited
            ? CGSize(width: bounds.width, height: bounds.width / ratio)
            : CGSize(width: bounds.height * ratio, height: bounds.height)
        return CGRect(
            x: bounds.midX - size.width / 2,
            y: bounds.midY - size.height / 2,
            width: size.width,
            height: size.height
        )
    }
}
