import CoreGraphics
import XCTest

@testable import GalleryApp

/// The gesture arbitration that went wrong on device: swipes dropping and the
/// picture juddering while pinching.
final class ViewerGestureTests: XCTestCase {
    /// At 1x the horizontal drag belongs to the pager. The pan gesture must not
    /// even be in the recognition chain, or it steals swipes.
    func testPanOnlyOnceZoomed() {
        XCTAssertFalse(ViewerGesture.allowsPan(scale: 1))
        XCTAssertFalse(ViewerGesture.allowsPan(scale: 1.005), "a hair above 1 still counts as fit")
        XCTAssertTrue(ViewerGesture.allowsPan(scale: 1.5))
        XCTAssertTrue(ViewerGesture.allowsPan(scale: 6))
    }

    /// The direction is decided 10pt in, by a 30° cone either side of
    /// horizontal (redesign spec, 播放器 → 手势规则).
    func testDirectionLocksTenPointsIn() {
        XCTAssertNil(ViewerGesture.lockedAxis(for: CGSize(width: 6, height: 6)), "too short to tell")
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: 10, height: 0)), .horizontal)
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: -10, height: 0)), .horizontal)
    }

    func testThirtyDegreesFromHorizontalIsTheBoundary() {
        // 25° down: still a sideways swipe — this is the swipe that used to
        // drop when it was read as a dismiss.
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: 100, height: 46)), .horizontal)
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: -100, height: 46)), .horizontal)
        // 35° down: a dismiss.
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: 100, height: 70)), .down)
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: 0, height: 12)), .down)
        XCTAssertEqual(ViewerGesture.lockedAxis(for: CGSize(width: 0, height: -12)), .up)
    }

    /// The lock is what the dismiss goes by: a drag that started sideways never
    /// closes the player, however far down it ends.
    func testOnlyADownwardLockDismisses() {
        let far = CGSize(width: 40, height: 300)
        let fast = CGSize(width: 0, height: 2000)
        XCTAssertFalse(ViewerGesture.shouldCommitDismiss(axis: .horizontal, translation: far, velocity: fast, scale: 1))
        XCTAssertFalse(ViewerGesture.shouldCommitDismiss(axis: .up, translation: far, velocity: fast, scale: 1))
        XCTAssertFalse(ViewerGesture.shouldCommitDismiss(axis: nil, translation: far, velocity: fast, scale: 1))
        XCTAssertTrue(ViewerGesture.shouldCommitDismiss(axis: .down, translation: far, velocity: fast, scale: 1))
    }

    /// While zoomed a downward drag is panning, not dismissing.
    func testZoomedDragIsNeverDismiss() {
        XCTAssertFalse(
            ViewerGesture.shouldCommitDismiss(
                axis: .down, translation: CGSize(width: 0, height: 200),
                velocity: CGSize(width: 0, height: 2000), scale: 2.5
            )
        )
    }

    func testDismissCommitsOnDistanceOrFlick() {
        let slow = CGSize(width: 0, height: 10)
        let far = CGSize(width: 0, height: 200)
        let fast = CGSize(width: 0, height: 1500)

        XCTAssertTrue(
            ViewerGesture.shouldCommitDismiss(axis: .down, translation: far, velocity: .zero, scale: 1),
            "a long drag commits"
        )
        XCTAssertTrue(
            ViewerGesture.shouldCommitDismiss(
                axis: .down, translation: CGSize(width: 0, height: 80), velocity: fast, scale: 1
            ),
            "a fast flick that actually travels commits"
        )
        XCTAssertFalse(
            ViewerGesture.shouldCommitDismiss(axis: .down, translation: slow, velocity: slow, scale: 1),
            "a small slow drag springs back"
        )
    }

    func testShortFlickDoesNotDismiss() {
        XCTAssertFalse(
            ViewerGesture.shouldCommitDismiss(
                axis: .down,
                translation: CGSize(width: 25, height: 40),
                velocity: CGSize(width: 0, height: 900),
                scale: 1
            ),
            "40pt of travel is a slip, not a dismiss"
        )
    }

    /// A single threshold made a pinch hovering near it swap the KFImage URL
    /// repeatedly, each swap flashing the placeholder — what read as "jumping".
    func testOriginalTierHasHysteresis() {
        // Rising: both assertions must pass currentlyUsingOriginal: false, or
        // they take the exit branch and never exercise originalEnterScale at all.
        XCTAssertFalse(ViewerGesture.shouldUseOriginal(scale: 1.7, currentlyUsingOriginal: false))
        XCTAssertFalse(
            ViewerGesture.shouldUseOriginal(scale: 1.5, currentlyUsingOriginal: false),
            "between the two thresholds, a *rising* pinch must not switch yet"
        )
        XCTAssertTrue(ViewerGesture.shouldUseOriginal(scale: 1.9, currentlyUsingOriginal: false))

        // Falling: already on the original, it stays there between the two
        // thresholds instead of flipping back immediately.
        XCTAssertTrue(ViewerGesture.shouldUseOriginal(scale: 1.6, currentlyUsingOriginal: true))
        XCTAssertTrue(ViewerGesture.shouldUseOriginal(scale: 1.5, currentlyUsingOriginal: true))
        XCTAssertFalse(ViewerGesture.shouldUseOriginal(scale: 1.3, currentlyUsingOriginal: true))

        XCTAssertLessThan(
            ViewerGesture.originalExitScale,
            ViewerGesture.originalEnterScale,
            "without a gap there is no hysteresis at all"
        )
    }

    func testScaleClampAndDoubleTap() {
        XCTAssertEqual(ViewerGesture.clampScale(0.2), 1, "never settles below fit")
        XCTAssertEqual(ViewerGesture.clampScale(99), ViewerGesture.maxScale)
        XCTAssertEqual(ViewerGesture.scaleAfterDoubleTap(current: 1), 2, "double tap zooms to 2x")
        XCTAssertEqual(ViewerGesture.scaleAfterDoubleTap(current: 3), 1, "double tap while zoomed fits")
    }

    /// Pinching in has give, then springs back — it never closes the player.
    func testPinchMayDipBelowFitOnlyWhileTheFingersAreDown() {
        XCTAssertEqual(ViewerGesture.liveScale(0.9), 0.9, accuracy: 0.001)
        XCTAssertEqual(ViewerGesture.liveScale(0.1), ViewerGesture.minLiveScale)
        XCTAssertEqual(ViewerGesture.clampScale(0.9), 1)
    }

    /// A 300×400 picture fitted to a 300×600 screen, at 2x: 600×800, so it can
    /// move 150pt either way across and 100pt up or down — no further.
    func testPanStopsAtTheEdge() {
        let limit = ViewerGesture.panLimit(
            fitted: CGSize(width: 300, height: 400), container: CGSize(width: 300, height: 600), scale: 2
        )
        XCTAssertEqual(limit, CGSize(width: 150, height: 100))
        XCTAssertEqual(
            ViewerGesture.clampOffset(CGSize(width: 400, height: -30), limit: limit),
            CGSize(width: 150, height: -30)
        )
        XCTAssertEqual(
            ViewerGesture.panLimit(fitted: CGSize(width: 300, height: 200), container: CGSize(width: 300, height: 600), scale: 2).height,
            0, "an axis where the magnified picture still fits does not pan"
        )
    }

    /// Double tap magnifies about the tapped spot: what was under the finger
    /// stays under it.
    func testDoubleTapKeepsTheTappedSpotUnderTheFinger() {
        let container = CGSize(width: 300, height: 600)
        let fitted = CGSize(width: 300, height: 400)
        // 50pt right of centre: at 2x that point would land 100pt right, so the
        // picture moves 50pt left to keep it put.
        XCTAssertEqual(
            ViewerGesture.offsetZooming(at: CGPoint(x: 200, y: 300), in: container, fitted: fitted, to: 2),
            CGSize(width: -50, height: 0)
        )
        // Near a corner the edges win: no black is pulled onto the screen.
        XCTAssertEqual(
            ViewerGesture.offsetZooming(at: CGPoint(x: 0, y: 0), in: container, fitted: fitted, to: 2),
            CGSize(width: 150, height: 100)
        )
    }

    /// Zoomed, a pan stops at the edge; only the next swipe, starting there,
    /// turns the page.
    func testEdgeTurnsThePageOnlyFromTheEdge() {
        let limit = CGSize(width: 150, height: 100)
        let left = CGSize(width: -60, height: 0)
        let right = CGSize(width: 60, height: 0)
        XCTAssertNil(
            ViewerGesture.edgeTurn(restingOffset: CGSize(width: 0, height: 0), limit: limit, axis: .horizontal, translation: left),
            "from the middle a swipe pans"
        )
        XCTAssertEqual(
            ViewerGesture.edgeTurn(restingOffset: CGSize(width: -150, height: 0), limit: limit, axis: .horizontal, translation: left),
            1, "showing the right edge, swiping left goes on"
        )
        XCTAssertNil(
            ViewerGesture.edgeTurn(restingOffset: CGSize(width: -150, height: 0), limit: limit, axis: .horizontal, translation: right),
            "and swiping right from there pans back"
        )
        XCTAssertEqual(
            ViewerGesture.edgeTurn(restingOffset: CGSize(width: 150, height: 0), limit: limit, axis: .horizontal, translation: right),
            -1, "showing the left edge, swiping right goes back"
        )
        XCTAssertNil(
            ViewerGesture.edgeTurn(restingOffset: CGSize(width: -150, height: 0), limit: limit, axis: .down, translation: left),
            "a vertical drag pans, even at the edge"
        )
    }

    /// The turn commits only if the finger ends far enough the way it locked.
    func testAnEdgeTurnPulledBackDoesNotCommit() {
        XCTAssertTrue(ViewerGesture.commitsEdgeTurn(step: 1, translation: CGSize(width: -45, height: 0)))
        XCTAssertFalse(
            ViewerGesture.commitsEdgeTurn(step: 1, translation: CGSize(width: 45, height: 0)),
            "locked towards the next item, then dragged back the other way"
        )
        XCTAssertTrue(ViewerGesture.commitsEdgeTurn(step: -1, translation: CGSize(width: 45, height: 0)))
        XCTAssertFalse(ViewerGesture.commitsEdgeTurn(step: -1, translation: CGSize(width: 20, height: 0)), "too short")
    }
}

/// Dragging along a video's progress strip.
final class VideoScrubTests: XCTestCase {
    /// The playhead moves by as much of the clip as the finger moves along the
    /// track, from wherever it was.
    func testScrubIsRelativeToWhereTheDragStarted() {
        XCTAssertEqual(VideoScrub.time(from: 10, dragged: 50, trackWidth: 200, duration: 40), 20, accuracy: 0.001)
        XCTAssertEqual(VideoScrub.time(from: 10, dragged: -50, trackWidth: 200, duration: 40), 0, accuracy: 0.001)
    }

    func testScrubStaysWithinTheClip() {
        XCTAssertEqual(VideoScrub.time(from: 30, dragged: 500, trackWidth: 200, duration: 40), 40)
        XCTAssertEqual(VideoScrub.time(from: 5, dragged: 50, trackWidth: 200, duration: 0), 5, "no duration yet: stay")
        XCTAssertEqual(VideoScrub.progress(current: 50, duration: 40), 1)
        XCTAssertEqual(VideoScrub.progress(current: 3, duration: 0), 0)
    }
}

final class AutoAdvanceTests: XCTestCase {
    /// Wrapping means leaving a slideshow running never silently stops.
    /// An unbounded stream has no round to complete: running off the loaded end
    /// must wait for the next batch, not teleport back to sample #1.
    func testAdvanceDoesNotWrapWhenUnbounded() {
        XCTAssertNil(AutoAdvance.nextIndex(current: 29, count: 30, wraps: false))
        XCTAssertEqual(AutoAdvance.nextIndex(current: 28, count: 30, wraps: false), 29)
        XCTAssertNil(AutoAdvance.nextIndex(current: 99, count: 30, wraps: false),
                     "an out-of-range position must not restart the stream either")
    }

    func testAdvanceWraps() {
        XCTAssertEqual(AutoAdvance.nextIndex(current: 0, count: 3), 1)
        XCTAssertEqual(AutoAdvance.nextIndex(current: 2, count: 3), 0)
        XCTAssertEqual(AutoAdvance.nextIndex(current: 0, count: 1), 0)
    }

    func testAdvanceHandlesDegenerateInput() {
        XCTAssertNil(AutoAdvance.nextIndex(current: 0, count: 0))
        XCTAssertEqual(AutoAdvance.nextIndex(current: -1, count: 3), 0)
        XCTAssertEqual(AutoAdvance.nextIndex(current: 99, count: 3), 0)
    }
}

extension AutoAdvanceTests {
    private func item(video: Bool, duration: Double?) -> MediaItem {
        MediaItem(
            type: video ? .video : .image,
            name: "x",
            path: "x",
            width: 1,
            height: 1,
            durationSec: duration
        )
    }

    /// A 3s timer would tear a five-minute clip down three seconds in.
    func testVideoDwellsForItsDuration() {
        XCTAssertEqual(AutoAdvance.dwellTime(for: item(video: false, duration: nil), interval: 3), 3)
        XCTAssertEqual(AutoAdvance.dwellTime(for: item(video: true, duration: 300), interval: 3), 300)
        XCTAssertEqual(
            AutoAdvance.dwellTime(for: item(video: true, duration: nil), interval: 3), 3,
            "unknown duration falls back to the interval"
        )
        XCTAssertEqual(
            AutoAdvance.dwellTime(for: item(video: true, duration: 1), interval: 3), 3,
            "a clip shorter than the interval still gets the full interval"
        )
    }
}

final class ViewerLoopTests: XCTestCase {
    /// Only a sequence that is all there wraps: past the loaded end of a paged
    /// folder lies its next page, and a random stream has no end at all.
    func testOnlyACompleteSequenceWraps() {
        XCTAssertTrue(ViewerLoop.wraps(count: 30, totalCount: nil, unbounded: false))
        XCTAssertTrue(ViewerLoop.wraps(count: 30, totalCount: 30, unbounded: false))
        XCTAssertFalse(
            ViewerLoop.wraps(count: 30, totalCount: 120, unbounded: false),
            "a paged folder still loading must page in more, not jump to the start"
        )
        XCTAssertFalse(ViewerLoop.wraps(count: 30, totalCount: nil, unbounded: true))
        XCTAssertFalse(ViewerLoop.wraps(count: 1, totalCount: nil, unbounded: false),
                       "a single item has nowhere to wrap to")
        XCTAssertFalse(
            ViewerLoop.wraps(count: 150, totalCount: 150, unbounded: false, baseOffset: 100),
            "a target window starting at a non-zero offset is missing earlier items and must not wrap"
        )
    }

    /// The extra page after the last shows the first item, the one before the
    /// first shows the last; every other page maps to itself.
    func testTheExtraPagesShowTheOtherEnd() {
        XCTAssertEqual(ViewerLoop.pages(count: 3, wraps: true), -1..<4)
        XCTAssertEqual(ViewerLoop.itemIndex(page: 3, count: 3, wraps: true), 0)
        XCTAssertEqual(ViewerLoop.itemIndex(page: -1, count: 3, wraps: true), 2)
        XCTAssertEqual(ViewerLoop.itemIndex(page: 1, count: 3, wraps: true), 1)
    }

    /// Coming to rest on an extra page jumps to the real page it copies, and
    /// only then — a real page stays put.
    func testSettlingLeavesOnlyTheExtraPages() {
        XCTAssertEqual(ViewerLoop.settledPage(page: 3, count: 3, wraps: true), 0)
        XCTAssertEqual(ViewerLoop.settledPage(page: -1, count: 3, wraps: true), 2)
        XCTAssertNil(ViewerLoop.settledPage(page: 0, count: 3, wraps: true))
        XCTAssertNil(ViewerLoop.settledPage(page: 2, count: 3, wraps: true))
    }

    func testWithoutWrappingThereAreNoExtraPages() {
        XCTAssertEqual(ViewerLoop.pages(count: 3, wraps: false), 0..<3)
        XCTAssertNil(ViewerLoop.itemIndex(page: 3, count: 3, wraps: false))
        XCTAssertNil(ViewerLoop.itemIndex(page: -1, count: 3, wraps: false))
        XCTAssertNil(ViewerLoop.settledPage(page: 3, count: 3, wraps: false))
    }
}

/// The two ends of the flight between a wall cell and the player.
final class ViewerZoomTests: XCTestCase {
    func testFitShowsTheWholePictureAndFillCoversTheCell() {
        let screen = CGRect(x: 0, y: 0, width: 400, height: 800)
        // A landscape picture on a portrait screen: full width, centred.
        XCTAssertEqual(
            ViewerZoom.fit(aspect: 2, in: screen),
            CGRect(x: 0, y: 300, width: 400, height: 200)
        )
        // The same picture filling a square cell overhangs it sideways.
        let cell = CGRect(x: 10, y: 20, width: 100, height: 100)
        XCTAssertEqual(
            ViewerZoom.fill(aspect: 2, in: cell),
            CGRect(x: -40, y: 20, width: 200, height: 100)
        )
    }
}

/// Where each way of moving lands, and where Back goes from there — the table
/// in the redesign spec and docs/adr/0011. Easy to get subtly wrong, and wrong
/// is invisible until someone notices Back keeps taking them somewhere odd.
@MainActor
final class NavigatorTests: XCTestCase {
    private func trail(_ nav: Navigator) -> [String] {
        nav.routes.map { "\($0.path):\($0.view.rawValue)" }
    }

    /// A cover *is* an album; the only reason to open one is to look inside.
    /// Back returns to the wall it was tapped on, however deep the album is.
    func testOpeningACoverLandsOnItsPhotosAndBackIsTheWall() {
        let nav = Navigator()
        nav.open(album: "A/B/C")
        XCTAssertEqual(trail(nav), ["A/B/C:image"])
        XCTAssertEqual(nav.routes[0].backPath, "")
    }

    func testThePanelOpensFoldersWithSubfoldersOnTheirAlbumWall() {
        let nav = Navigator()
        nav.go(to: "X/Y", hasSubfolders: true)
        nav.go(to: "X/Y/Z", hasSubfolders: false)
        XCTAssertEqual(trail(nav), ["X/Y:album", "X/Y/Z:image"])
        XCTAssertEqual(nav.routes[1].backPath, "X/Y")
    }

    /// The panel into another branch drops what is not above the destination,
    /// so Back from there goes up rather than sideways into the branch left.
    func testThePanelIntoAnotherBranchKeepsOnlyTheLevelsAbove() {
        let nav = Navigator()
        nav.go(to: "A", hasSubfolders: true)
        nav.open(album: "A/B/C")
        nav.go(to: "A/D", hasSubfolders: false)
        XCTAssertEqual(trail(nav), ["A:album", "A/D:image"])
        nav.go(to: "X", hasSubfolders: true)
        XCTAssertEqual(trail(nav), ["X:album"])
        XCTAssertEqual(nav.routes[0].backPath, "")
    }

    /// “进入” on a level already in the chain returns to that very screen, so it
    /// keeps its place and the view it was left in.
    func testEnteringALevelAlreadyBelowPopsBackToIt() {
        let nav = Navigator()
        nav.go(to: "A", hasSubfolders: true)
        let a = nav.routes[0]
        nav.open(album: "A/B/C")
        nav.go(to: "A", hasSubfolders: true)
        XCTAssertEqual(nav.routes, [a])
    }

    func testEnteringTheLibraryEmptiesTheChain() {
        let nav = Navigator()
        nav.go(to: "A", hasSubfolders: true)
        nav.open(album: "A/B")
        nav.go(to: "", hasSubfolders: true)
        XCTAssertTrue(nav.routes.isEmpty, "the root is the stack's root, not an entry in it")
    }

    /// A level above that the user never passed through goes on top of the
    /// levels above it — here, straight on the root.
    func testEnteringAnUnvisitedLevelAboveSitsOnWhatIsAboveIt() {
        let nav = Navigator()
        nav.open(album: "A/B/C")
        nav.go(to: "A/B", hasSubfolders: true)
        XCTAssertEqual(trail(nav), ["A/B:album"])
        XCTAssertEqual(nav.routes[0].backPath, "")
    }

    func testChoosingTheFolderAlreadyOnScreenDoesNothing() {
        let nav = Navigator()
        nav.go(to: "A", hasSubfolders: true)
        let a = nav.routes[0]
        nav.go(to: "A", hasSubfolders: true)
        XCTAssertEqual(nav.routes, [a])
    }

    /// The header's line is Back: a pop to the screen below, never a push.
    func testTheHeadersLineGoesBack() {
        let nav = Navigator()
        nav.go(to: "A", hasSubfolders: true)
        nav.open(album: "A/B/C")
        nav.goBack()
        XCTAssertEqual(trail(nav), ["A:album"])
        nav.goBack()
        XCTAssertTrue(nav.routes.isEmpty)
        nav.goBack()
        XCTAssertTrue(nav.routes.isEmpty, "the root has nothing above it")
    }

    /// Whatever the user does, every screen sits inside the folder of the one
    /// below it and names that one as where Back goes — the whole promise:
    /// Back only ever goes up.
    func testBackOnlyEverGoesUp() {
        let folders = ["", "A", "A/B", "A/B/C", "A/D", "X", "X/Y", "X/Y/Z"]
        var seed: UInt64 = 0x9E37_79B9_7F4A_7C15
        func pick(_ count: Int) -> Int {
            seed = seed &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
            return Int((seed >> 33) % UInt64(count))
        }
        func isInside(_ path: String, _ folder: String) -> Bool {
            folder.isEmpty ? !path.isEmpty : path.hasPrefix(folder + "/")
        }
        let nav = Navigator()
        for step in 0..<2000 {
            switch pick(3) {
            case 0:
                // A cover is always inside the folder on screen.
                let covers = folders.filter { isInside($0, nav.currentPath) }
                if !covers.isEmpty { nav.open(album: covers[pick(covers.count)]) }
            case 1:
                nav.go(to: folders[pick(folders.count)], hasSubfolders: pick(2) == 0)
            default:
                nav.goBack()
            }
            var below = ""
            for route in nav.routes {
                guard isInside(route.path, below), route.backPath == below else {
                    return XCTFail("step \(step): \(trail(nav)) — \(route.path) does not sit on \(below)")
                }
                below = route.path
            }
        }
    }

    func testCurrentPathFollowsTheTopOfTheChain() {
        let nav = Navigator()
        XCTAssertEqual(nav.currentPath, "")
        nav.open(album: "A")
        XCTAssertEqual(nav.currentPath, "A")
    }
}

/// A folder without subfolders is an album: its album wall would be empty, so it
/// has photos only and no switch.
final class FolderViewKindTests: XCTestCase {
    func testAFolderWithSubfoldersOffersBoth() {
        XCTAssertEqual(FolderViewKind.available(hasSubfolders: true), [.album, .image])
    }

    func testAnAlbumOnlyOffersPhotos() {
        XCTAssertEqual(FolderViewKind.available(hasSubfolders: false), [.image])
    }
}

/// What the location panel opens on and which row it marks. Easy to get subtly
/// wrong at the root and one level below it.
final class LocationModelTests: XCTestCase {
    func testAncestorsRunFromTheLibraryDownAndLeaveOutTheCurrentFolder() {
        XCTAssertEqual(
            LocationModel.ancestors(of: "摄影/每日一图/2024/[2024-04-12] 京都").map(\.path),
            ["", "摄影", "摄影/每日一图", "摄影/每日一图/2024"]
        )
        XCTAssertEqual(LocationModel.ancestors(of: "摄影").map(\.name), ["图库"])
        XCTAssertTrue(LocationModel.ancestors(of: "").isEmpty, "the library has nothing above it")
    }

    /// The panel opens on the level holding the current folder, so the folder
    /// shows among its siblings.
    func testThePanelOpensOnTheParent() {
        XCTAssertEqual(LocationModel.initialLevel(for: "A/B/C"), "A/B")
        XCTAssertEqual(LocationModel.initialLevel(for: "A"), "")
        XCTAssertEqual(LocationModel.initialLevel(for: ""), "")
    }

    func testTheMarkedRowIsTheCurrentFolderOrTheBranchLeadingToIt() {
        XCTAssertEqual(LocationModel.markedChild(in: "A/B", current: "A/B/C"), "A/B/C")
        XCTAssertEqual(LocationModel.markedChild(in: "A", current: "A/B/C"), "A/B")
        XCTAssertEqual(LocationModel.markedChild(in: "", current: "A/B/C"), "A")
        XCTAssertNil(LocationModel.markedChild(in: "", current: ""), "nothing to mark at the root")
        XCTAssertNil(LocationModel.markedChild(in: "A/B/C", current: "A/B/C"))
        XCTAssertNil(LocationModel.markedChild(in: "A", current: "AB/C"), "a prefix of a name is not a parent")
    }

    func testNames() {
        XCTAssertEqual(LocationModel.name(of: ""), "图库")
        XCTAssertEqual(LocationModel.name(of: "A/B C"), "B C")
        XCTAssertEqual(LocationModel.parentPath(of: "A/B/C"), "A/B")
        XCTAssertEqual(LocationModel.parentPath(of: "A"), "")
    }
}

/// The one line on an album's cover.
final class CoverTitleTests: XCTestCase {
    func testLeadingDatesAndSourceTagsAreDropped() {
        XCTAssertEqual(CoverTitle.text(for: "x/[2025-11-30] 初雪 · 奥多摩湖 [24P]"), "初雪 · 奥多摩湖 [24P]")
        XCTAssertEqual(CoverTitle.text(for: "x/[XiuRen] 2022.02.16 No.4589"), "2022.02.16 No.4589")
        XCTAssertEqual(CoverTitle.text(for: "x/[fuliba.net]meitun"), "meitun")
        XCTAssertEqual(CoverTitle.text(for: "x/【预告】[2024] 春"), "春", "several groups, either bracket")
    }

    /// Separators left behind by the tags go too — a nested bracket once left
    /// a name starting with "_".
    func testSeparatorsAfterTheTagsAreDropped() {
        XCTAssertEqual(CoverTitle.text(for: "x/[site][[a]_No.1"), "No.1")
        XCTAssertEqual(CoverTitle.text(for: "x/[2024] - 樱花"), "樱花")
    }

    /// Separators go only when tags were removed in front of them.
    func testANameThatOnlyStartsWithASeparatorKeepsIt() {
        XCTAssertEqual(CoverTitle.text(for: "x/_花絮合集"), "_花絮合集")
        XCTAssertEqual(CoverTitle.text(for: "x/- 2024 春"), "- 2024 春")
    }

    func testANameThatIsOnlyTagsIsKeptWhole() {
        XCTAssertEqual(CoverTitle.text(for: "x/[2024-04-12]"), "[2024-04-12]")
    }

    func testTrailingTagsStay() {
        XCTAssertEqual(CoverTitle.text(for: "x/东京塔 夜景 [19P]"), "东京塔 夜景 [19P]")
    }

    /// "图片" on two covers side by side says nothing; the parent's name does.
    func testGenericNamesTakeTheParentsName() {
        XCTAssertEqual(CoverTitle.text(for: "旅行/[2025-11-24] 富士山 [6P+2V]/图片"), "富士山 [6P+2V]")
        XCTAssertEqual(CoverTitle.text(for: "a/冰岛黑沙滩【12P】/V"), "冰岛黑沙滩【12P】")
        XCTAssertEqual(CoverTitle.text(for: "a/Set/pic"), "Set", "compared case-insensitively")
    }

    /// At the top of the library there is no parent to borrow from.
    func testAGenericNameAtTheTopStays() {
        XCTAssertEqual(CoverTitle.text(for: "壁纸"), "壁纸")
    }

    func testVideoOnlyIsDecidedByTheCounts() {
        XCTAssertTrue(FolderCounts(albums: 0, images: 0, videos: 3).isVideoOnly)
        XCTAssertFalse(FolderCounts(albums: 0, images: 1, videos: 3).isVideoOnly)
        XCTAssertFalse(FolderCounts(albums: 0, images: 0, videos: 0).isVideoOnly)
    }
}

final class CountTextTests: XCTestCase {
    func testAlbumsAndFoldersAreGrouped() {
        XCTAssertEqual(CountText.albums(3272), "3,272 个相册")
        XCTAssertEqual(CountText.folders(366), "366 个文件夹")
    }

    func testMediaLeavesOutWhatThereIsNoneOf() {
        XCTAssertEqual(CountText.media(images: 86, videos: 3), "86 张 · 3 个视频")
        XCTAssertEqual(CountText.media(images: 68412, videos: 0), "68,412 张")
        XCTAssertEqual(CountText.media(images: 0, videos: 3), "3 个视频")
        XCTAssertNil(CountText.media(images: 0, videos: 0), "no line rather than zeros")
    }

    /// A row says what it opens on: albums below it, or its own pictures.
    func testARowCountsWhatItOpensOn() {
        XCTAssertEqual(CountText.row(FolderCounts(albums: 365, images: 9000, videos: 4)), "365 个相册")
        XCTAssertEqual(CountText.row(FolderCounts(albums: 0, images: 86, videos: 3)), "86 张 · 3 个视频")
    }
}

@MainActor
final class WallColumnsTests: XCTestCase {
    func testCountIsClampedToTheRange() {
        let columns = WallColumns()
        columns.count = 0
        XCTAssertEqual(columns.count, WallColumns.minColumns)
        columns.count = 999
        XCTAssertEqual(columns.count, WallColumns.maxColumns)
    }

    /// Positive means "bigger pictures", which is fewer columns — the same
    /// direction a pinch means it.
    func testZoomingInReducesTheColumnCount() {
        let columns = WallColumns()
        columns.count = 3
        columns.zoom(1)
        XCTAssertEqual(columns.count, 2)
        columns.zoom(-1)
        XCTAssertEqual(columns.count, 3)
    }

    func testZoomingPastTheEndsIsANoOpRatherThanAnError() {
        let columns = WallColumns()
        columns.count = WallColumns.minColumns
        columns.zoom(5)
        XCTAssertEqual(columns.count, WallColumns.minColumns)
    }
}

/// What decides whether the bottom bar is whole or folded. It is fed by which
/// cells are visible rather than by a scroll offset — see ScrollIntent for why
/// the offset version had to go.
@MainActor
final class ScrollIntentTests: XCTestCase {
    func testChromeFoldsOnlyWhileScrollingDown() {
        let scroll = ScrollIntent()
        XCTAssertTrue(scroll.chromeVisible, "a folder that never scrolls must still show its chrome")

        scroll.report(firstVisibleIndex: 40)
        XCTAssertFalse(scroll.chromeVisible, "scrolling down gives the wall the screen")

        scroll.report(firstVisibleIndex: 30)
        XCTAssertTrue(scroll.chromeVisible, "scrolling up brings it back")
    }

    /// A bar that stayed folded once the user stopped would leave the switch
    /// and random out of reach.
    func testChromeComesBackAtRest() async throws {
        let scroll = ScrollIntent()
        scroll.report(firstVisibleIndex: 40)
        XCTAssertFalse(scroll.chromeVisible)

        try await Task.sleep(for: ScrollIntent.idleDelay + .milliseconds(300))
        XCTAssertTrue(scroll.chromeVisible, "at rest, away from the top, the bar is whole again")
    }

    /// The same item reappearing must not read as movement — a lazy container
    /// fires onAppear/onDisappear in bursts around the render window's edge.
    func testRepeatingTheSameIndexIsNotMovement() {
        let scroll = ScrollIntent()
        scroll.report(firstVisibleIndex: 40)
        scroll.report(firstVisibleIndex: 30)
        XCTAssertTrue(scroll.chromeVisible)

        scroll.report(firstVisibleIndex: 30)
        XCTAssertTrue(scroll.chromeVisible, "a repeat is not a scroll down")
    }

    func testBackAtTheFirstItemCountsAsAtTop() {
        let scroll = ScrollIntent()
        scroll.report(firstVisibleIndex: 40)
        XCTAssertFalse(scroll.atTop)

        scroll.report(firstVisibleIndex: 0)
        XCTAssertTrue(scroll.atTop)
        XCTAssertTrue(scroll.chromeVisible)
    }

    func testResetBringsTheChromeBack() {
        let scroll = ScrollIntent()
        scroll.report(firstVisibleIndex: 40)
        XCTAssertFalse(scroll.chromeVisible)

        scroll.reset()
        XCTAssertTrue(scroll.chromeVisible, "the next screen must not inherit a hidden chrome")
    }
}

@MainActor
final class ViewerPresenterTests: XCTestCase {
    private func media(_ n: Int) -> [MediaItem] {
        (0..<n).map {
            MediaItem(
                type: .image,
                name: "\($0)",
                path: "p/\($0)",
                width: 100,
                height: 200
            )
        }
    }

    /// Growing the sequence must not look like a different presentation, or the
    /// player is torn down and rebuilt mid-swipe.
    func testGrowingTheSequenceKeepsTheSameIdentity() async {
        let presenter = ViewerPresenter()
        var pool = media(10)
        presenter.present(items: pool, startIndex: 3, extend: { pool })

        let before = presenter.context?.id
        pool = media(40)
        await presenter.requestMore()

        XCTAssertEqual(presenter.context?.items.count, 40)
        XCTAssertEqual(presenter.context?.id, before)
        XCTAssertEqual(presenter.context?.startIndex, 3)
    }

    func testRequestingMoreWithNothingNewLeavesTheContextAlone() async {
        let presenter = ViewerPresenter()
        let pool = media(10)
        presenter.present(items: pool, startIndex: 0, extend: { pool })

        await presenter.requestMore()
        XCTAssertEqual(presenter.context?.items.count, 10)
    }

    /// Clearing from the outside — the iOS cover's binding, a swipe-down — must
    /// not leave the old sequence's grow-closure for the next one to inherit.
    func testDismissingDropsTheGrowClosure() async {
        let presenter = ViewerPresenter()
        presenter.present(items: media(5), startIndex: 0, extend: { self.media(50) })
        presenter.context = nil

        presenter.present(items: media(5), startIndex: 0)
        await presenter.requestMore()
        XCTAssertEqual(presenter.context?.items.count, 5)
    }

    /// A batch can land after the user has already swiped the player away.
    /// Writing the grown sequence unconditionally there does not merely leak —
    /// it puts the player back on screen.
    func testABatchLandingAfterDismissDoesNotReopenThePlayer() async {
        let presenter = ViewerPresenter()
        let pool = media(40)
        presenter.present(items: media(5), startIndex: 0, unbounded: true, extend: { pool })

        // Dismiss while the batch is "in flight", then let it land.
        presenter.dismiss()
        await presenter.requestMore()

        XCTAssertNil(presenter.context, "the player came back from the dead")
    }

    /// And a batch belonging to a sequence the user has since navigated away
    /// from must not overwrite the one now on screen.
    func testAStaleBatchDoesNotOverwriteADifferentSequence() async {
        let presenter = ViewerPresenter()
        let firstPool = media(40)
        presenter.present(items: media(5), startIndex: 0, extend: { firstPool })

        let second = [
            MediaItem(
                type: .image,
                name: "x",
                path: "other/x",
                width: 1,
                height: 1
            )
        ]
        presenter.present(items: second, startIndex: 0)
        await presenter.requestMore()

        XCTAssertEqual(presenter.context?.items.count, 1)
        XCTAssertEqual(presenter.context?.items.first?.path, "other/x")
    }

    /// The focused item's cell is hidden while the player shows it. Leaving
    /// the focus behind after closing would leave a hole in the wall.
    func testFocusFollowsThePlayerAndEndsWithIt() {
        let presenter = ViewerPresenter()
        let items = media(3)
        presenter.present(items: items, startIndex: 1)
        presenter.focus(items[1])
        XCTAssertTrue(presenter.isShowing(items[1]))

        presenter.focus(items[2])
        XCTAssertFalse(presenter.isShowing(items[1]))
        XCTAssertTrue(presenter.isShowing(items[2]))

        presenter.dismiss()
        XCTAssertFalse(presenter.isShowing(items[2]))
        XCTAssertNil(presenter.focused)
    }

    func testPresentingNothingDoesNotOpenThePlayer() {
        let presenter = ViewerPresenter()
        presenter.present(items: [], startIndex: 0)
        XCTAssertNil(presenter.context)
    }

    func testGrowingSequencePreservesBaseOffsetAndIdentity() async {
        let presenter = ViewerPresenter()
        var pool = media(10)
        presenter.present(items: pool, startIndex: 3, baseOffset: 14925, totalCount: 20000, extend: { pool })

        let beforeID = presenter.context?.id
        pool = media(20)
        await presenter.requestMore()

        XCTAssertEqual(presenter.context?.baseOffset, 14925)
        XCTAssertEqual(presenter.context?.startIndex, 3)
        XCTAssertEqual(presenter.context?.totalCount, 20000)
        XCTAssertEqual(presenter.context?.items.count, 20)
        XCTAssertEqual(presenter.context?.id, beforeID)
    }
}

final class MasonryAnchorTests: XCTestCase {
    private struct Item: Identifiable, Hashable {
        let id: Int
    }

    /// Changing the column count re-partitions everything, so the scroll offset
    /// is meaningless afterwards. The anchor is what keeps the wall still.
    func testAnchorIsTheEarliestVisibleItem() {
        let items = (0..<20).map(Item.init)
        // Visibility arrives in column order, not item order.
        let visible: Set<Int> = [11, 7, 9, 8]
        XCTAssertEqual(MasonryLayout.anchorID(items: items, visible: visible), 7)
    }

    func testAnchorIsNilWhenNothingVisible() {
        let items = (0..<5).map(Item.init)
        XCTAssertNil(MasonryLayout.anchorID(items: items, visible: []))
    }

    /// Spreading the fingers means bigger images, which is fewer columns.
    func testPinchMapsToColumnCount() {
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 4, magnification: 2, current: 4, min: 1, max: 8), 2
        )
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 4, magnification: 0.5, current: 4, min: 1, max: 8), 8
        )
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 4, magnification: 1, current: 4, min: 1, max: 8), 4,
            "no magnification, no change"
        )
    }

    func testPinchRespectsRangeAndDegenerateInput() {
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 4, magnification: 100, current: 4, min: 2, max: 8), 2
        )
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 4, magnification: 0.001, current: 4, min: 1, max: 5), 5
        )
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 3, magnification: 0, current: 3, min: 1, max: 8), 3,
            "a zero magnification must not divide by zero"
        )
    }

    /// Without hysteresis a finger hovering near the boundary flips the count
    /// back and forth, each flip re-partitioning the whole wall.
    func testColumnCountHasHysteresis() {
        // base 2 flips at magnification 1.333; jitter around it must not flip.
        for magnification in [1.30, 1.333, 1.36] {
            XCTAssertEqual(
                MasonryLayout.columnCount(
                    base: 2, magnification: magnification, current: 2, min: 1, max: 5
                ),
                2,
                "magnification \(magnification) is inside the dead zone"
            )
        }
        // A decisive spread still changes it.
        XCTAssertEqual(
            MasonryLayout.columnCount(base: 2, magnification: 2.0, current: 2, min: 1, max: 5), 1
        )
    }
}

/// The touch counting that tells a pinch from a tap. The E2E covers the gesture
/// it exists for; this covers the ordering that makes it work, which no gesture
/// can show from the outside.
@MainActor
final class MultiTouchTests: XCTestCase {
    /// The ordinary case: one finger, no reason to refuse anything.
    func testSingleTouchIsAlwaysATap() {
        let touch = MultiTouch()
        let now = Date()
        touch.report(touchCount: 1, now: now)
        XCTAssertTrue(touch.acceptsTap(now: now))
        touch.report(touchCount: 0, now: now)
        XCTAssertTrue(touch.acceptsTap(now: now))
    }

    /// The mechanism the whole thing turns on: a tap fires on touch-*up*, and
    /// the fingers of a pinch lift one at a time. The event that carries the
    /// first lift still carries both touches, which is what the guard sees —
    /// by the time SwiftUI runs the action there is only one finger left.
    func testTapIsRefusedAtTheLiftThatFiresIt() {
        let touch = MultiTouch()
        let start = Date()
        touch.report(touchCount: 1, now: start)
        touch.report(touchCount: 2, now: start)
        XCTAssertFalse(touch.acceptsTap(now: start), "two fingers are down")

        touch.report(touchCount: 2, now: start)
        XCTAssertFalse(touch.acceptsTap(now: start), "the lift that fires the tap")

        touch.report(touchCount: 1, now: start)
        XCTAssertFalse(touch.acceptsTap(now: start), "the last finger leaving")
    }

    /// And it lets go again, or the first tap after every pinch would be eaten.
    func testTapIsAcceptedOnceTheGracePeriodPasses() {
        let touch = MultiTouch()
        let start = Date()
        touch.report(touchCount: 2, now: start)

        let stillInside = start.addingTimeInterval(MultiTouch.graceAfterLift - 0.05)
        XCTAssertFalse(touch.acceptsTap(now: stillInside))

        let after = start.addingTimeInterval(MultiTouch.graceAfterLift + 0.05)
        XCTAssertTrue(touch.acceptsTap(now: after))
    }

    /// The reason this is a decaying timestamp and not a running count. Nothing
    /// says the watcher hears the end of every sequence it heard the start of —
    /// UIKit cancels touches, recognisers reset — and a count that missed one
    /// would sit at two and refuse every tap in the app from then on. That is
    /// what an intermittent "an ordinary tap no longer opens a cell" turned out
    /// to be.
    func testAMissedTouchUpCannotWedgeTapsForGood() {
        let touch = MultiTouch()
        let start = Date()
        touch.report(touchCount: 2, now: start)
        // ...and nothing ever reports the fingers leaving.
        XCTAssertTrue(
            touch.acceptsTap(now: start.addingTimeInterval(1)),
            "a lost touch-up must cost the grace period, not every tap after it"
        )
    }

    /// A long pinch must not go stale halfway through: the moves keep it fresh.
    func testALongPinchStaysRefusedThroughout() {
        let touch = MultiTouch()
        let start = Date()
        for step in 0...20 {
            let now = start.addingTimeInterval(Double(step) * 0.1)
            touch.report(touchCount: 2, now: now)
            XCTAssertFalse(touch.acceptsTap(now: now), "still pinching at \(step)")
        }
    }

    /// Where nothing reports touches — the desktop, or before the watcher
    /// reaches the window — the guard must cost nothing. A missing watcher may
    /// not eat taps.
    func testNoReportsMeansEveryTapGoesThrough() {
        XCTAssertTrue(MultiTouch().acceptsTap())
        XCTAssertTrue(MultiTouch().liftedInPlace())
    }

    /// A finger that wobbles a little is still tapping; one that swiped is not,
    /// even if it ends on the cell it began on.
    func testOnlyAFingerThatStayedPutTaps() {
        let touch = MultiTouch()
        let now = Date()
        touch.reportTouchDown(at: CGPoint(x: 100, y: 100))
        touch.reportTouchMoved(to: CGPoint(x: 103, y: 104), now: now)
        XCTAssertTrue(touch.liftedInPlace(now: now), "5pt of wobble")

        touch.reportTouchDown(at: CGPoint(x: 2, y: 400))
        touch.reportTouchMoved(to: CGPoint(x: 120, y: 402), now: now)
        XCTAssertFalse(touch.liftedInPlace(now: now), "a swipe from the edge")

        touch.reportTouchDown(at: CGPoint(x: 100, y: 100))
        touch.reportTouchMoved(to: CGPoint(x: 160, y: 100), now: now)
        touch.reportTouchMoved(to: CGPoint(x: 101, y: 100), now: now)
        XCTAssertFalse(touch.liftedInPlace(now: now), "out and back is still a swipe")

        touch.reportTouchDown(at: CGPoint(x: 100, y: 100))
        XCTAssertTrue(touch.liftedInPlace(now: now), "the next touch starts clean")
    }

    /// VoiceOver's double-tap presses a cell without any touch reaching the
    /// app: it must not be refused because of a swipe made before.
    func testATravelledFingerIsForgottenSoon() {
        let touch = MultiTouch()
        let start = Date()
        touch.reportTouchDown(at: .zero)
        touch.reportTouchMoved(to: CGPoint(x: 80, y: 0), now: start)
        XCTAssertFalse(touch.liftedInPlace(now: start))
        XCTAssertTrue(touch.liftedInPlace(now: start.addingTimeInterval(MultiTouch.travelMemory + 0.05)))
    }
}
