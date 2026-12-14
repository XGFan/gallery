import XCTest

/// End-to-end flows against a local backend serving a fixed library.
///
/// Start it first — `scripts/e2e-backend.sh` builds the server, writes the
/// fixture library and listens on 8099 (see GalleryApp/README.md). The
/// assertions below rely on that fixture's names and counts: ten albums, 101
/// pictures and 14 videos. A change to one is a change to the other.
///
/// Not the production backend: what is on it changes daily, and it serves
/// whatever version of the API was last deployed, not the one being tested.
final class GalleryFlowUITests: XCTestCase {
    private var app: XCUIApplication!

    /// Opt-in switch for the macOS run. Pass it through xcodebuild as
    /// `TEST_RUNNER_GALLERY_MACOS_E2E=1`.
    static let macOSOptIn = "GALLERY_MACOS_E2E"
    /// Where the fixture backend listens, if not the script's default. Pass it
    /// as `TEST_RUNNER_GALLERY_E2E_BASE_URL`.
    static let baseURLKey = "GALLERY_E2E_BASE_URL"
    static let defaultBaseURL = "http://127.0.0.1:8099"

    /// Mirrors `RandomStream.batchSize`. A UI test runs out of process, so it
    /// cannot import the app to read the real one — keep the two in step.
    static let randomBatchSize = 30

    /// The fixture library (scripts/e2e-backend.sh).
    private enum Fixture {
        static let photography = "摄影"
        static let year2024 = "摄影/每日一图/2024"
        static let kyoto = "摄影/每日一图/2024/[2024-04-12] 京都岚山 [8P+1V]"
        static let fujiPictures = "摄影/每日一图/2025/[2025-11-24] 富士山 [6P+2V]/图片"
        static let travel = "旅行"
        static let nara = "旅行/2024 关西七日/[2024.04] 奈良公园 [4P]"
        static let screenshots = "截图"
        static let clips = "视频合集"
    }

    override func setUpWithError() throws {
        #if os(macOS)
        // On macOS this suite drives the real desktop: it warps the pointer to
        // each target and needs the window on the current Space, so it cannot
        // share the machine with whoever is using it. It therefore never runs
        // as a side effect of testing the scheme — only when asked for by name.
        // The check sits before launch() so a skipped run opens no window.
        try XCTSkipUnless(
            ProcessInfo.processInfo.environment[Self.macOSOptIn] == "1",
            "macOS E2E takes over the mouse and the current Space; " +
                "run it on purpose with TEST_RUNNER_\(Self.macOSOptIn)=1"
        )
        #endif
        continueAfterFailure = false
        app = XCUIApplication()
        launch(columns: 2)
    }

    /// The column count persists in UserDefaults, so without pinning it each
    /// test would inherit the previous one's. NSUserDefaults honours these as
    /// command-line overrides — no test-only code needed in the app itself. The
    /// backend is chosen the same way (AppConfig.baseURL).
    private func launch(columns: Int) {
        let base = ProcessInfo.processInfo.environment[Self.baseURLKey] ?? Self.defaultBaseURL
        app.launchArguments = ["-wall.columns", "\(columns)", "-gallery.baseURL", base]
        app.launch()
    }

    // MARK: - Finding things

    private func element(prefix: String) -> XCUIElement {
        let predicate = NSPredicate(format: "identifier BEGINSWITH %@", prefix)
        return app.descendants(matching: .any).matching(predicate).firstMatch
    }

    /// Controls do not keep the same element type across platforms, so match on
    /// the identifier alone rather than on `app.buttons`.
    private func control(_ identifier: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: identifier).firstMatch
    }

    private func cover(_ path: String) -> XCUIElement { control("folder-cell:\(path)") }

    /// The folder the screen on top is on. iOS names it only in the bottom bar's
    /// capsule, whose label reads "位置：<name>".
    private var shownName: String {
        let label = text(of: control("location-capsule"))
        return label.hasPrefix("位置：") ? String(label.dropFirst(3)) : label
    }
    /// The counts of the folder on top. iOS does not draw them; the capsule
    /// carries them as its accessibility value.
    private var shownCount: String { (control("location-capsule").value as? String) ?? "" }

    /// Back, the way a user goes back: the left-edge swipe on iOS, which draws
    /// no back control, and the title bar's back button on macOS.
    private func goBack() {
        #if os(macOS)
        let back = control("chevron.backward")
        require(back, "the screen has no way back", timeout: 15)
        back.press()
        #else
        edgeSwipeBack()
        #endif
    }

    #if os(macOS)
    /// macOS names the folder in the window's title bar, with the count line as
    /// its subtitle, and accessibility reads the two as one title: "name – count".
    private var windowTitle: String { app.windows.firstMatch.title }
    #endif

    /// What a swipe is sent to.
    ///
    /// Not `app` on macOS: the application element has no frame there, so a
    /// swipe aimed at it fails with "unable to find hit point". The window has
    /// one.
    private var swipeTarget: XCUIElement {
        #if os(macOS)
        app.windows.firstMatch
        #else
        app
        #endif
    }

    /// Scrolls the wall. `swipeUp`/`swipeDown` synthesise touch-style gestures
    /// that an AppKit scroll view ignores — the same trap as `tap()` vs
    /// `click()` below.
    private func scrollWall(towardsEnd: Bool) {
        #if os(macOS)
        // Aimed at the wall, not the window: a scroll delivered to the window
        // does not reach the scroll view inside it.
        control("masonry-wall").scroll(byDeltaX: 0, deltaY: towardsEnd ? -1200 : 1200)
        #else
        if towardsEnd { swipeTarget.swipeUp() } else { swipeTarget.swipeDown() }
        #endif
    }

    /// Moves the full-screen player one page along. `swipeLeft` is a touch-style
    /// gesture that the AppKit-backed pager ignores.
    private func pageForward() {
        #if os(macOS)
        control("viewer-pager").scroll(byDeltaX: -700, deltaY: 0)
        #else
        swipeTarget.swipeLeft()
        #endif
    }

    /// One page back. iOS only, like everything that pages the player.
    private func pageBack() {
        swipeTarget.swipeRight()
    }

    /// Closes the full-screen player the way a user would: a downward swipe on
    /// iOS, which has no close button, and the button on macOS, which has no
    /// swipe.
    private func closeViewer() {
        #if os(macOS)
        control("viewer-close").press()
        #else
        swipeTarget.swipeDown()
        #endif
    }

    /// A drag from the very left edge — the interactive pop gesture, not a
    /// content swipe. `swipeRight()` starts in the middle of the screen and
    /// never reaches the edge recogniser.
    private func edgeSwipeBack() {
        let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.002, dy: 0.5))
        let end = app.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: end)
    }

    /// The visible text of an element. macOS leaves `label` empty for a SwiftUI
    /// `Text` and puts the string in `value` instead.
    private func text(of element: XCUIElement) -> String {
        if !element.label.isEmpty { return element.label }
        return (element.value as? String) ?? ""
    }

    /// Polls a condition rather than asserting on the spot: navigation and the
    /// bottom bar both animate.
    private func waitUntil(
        _ what: @autoclosure () -> String,
        timeout: TimeInterval = 10,
        _ condition: () -> Bool
    ) {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return }
            Thread.sleep(forTimeInterval: 0.1)
        }
        XCTFail(what())
    }

    private func require(_ element: XCUIElement, _ what: String, timeout: TimeInterval = 30) {
        if !element.waitForExistence(timeout: timeout) {
            XCTFail("\(what). Hierarchy:\n\(app.debugDescription)")
        }
    }

    private func firstFolderCell(timeout: TimeInterval = 30) -> XCUIElement {
        let cell = element(prefix: "folder-cell:")
        require(
            cell,
            "no album appeared — is scripts/e2e-backend.sh running on \(Self.defaultBaseURL)?",
            timeout: timeout
        )
        return cell
    }

    private func firstMediaCell(timeout: TimeInterval = 30) -> XCUIElement {
        let cell = element(prefix: "media-cell:")
        require(cell, "no picture appeared", timeout: timeout)
        return cell
    }

    /// Waits until the folder screen on top says it is `name`, and, if given,
    /// that its count line reads `count`.
    private func waitForFolder(_ name: String, count: String? = nil, timeout: TimeInterval = 20) {
        #if os(macOS)
        let expected = count.map { "\(name) – \($0)" }
        waitUntil("expected the folder \(expected ?? name), the window says \(windowTitle)", timeout: timeout) {
            if let expected { return windowTitle == expected }
            return windowTitle == name || windowTitle.hasPrefix("\(name) – ")
        }
        #else
        waitUntil("expected the folder \(name), the capsule says \(shownName)", timeout: timeout) {
            shownName == name
        }
        guard let count else { return }
        waitUntil("\(name) should read \(count), reads \(shownCount)", timeout: timeout) {
            shownCount == count
        }
        #endif
    }

    /// The location panel: a sheet on iOS, opened from the capsule; a permanent
    /// sidebar on macOS.
    private func openPanel() {
        #if os(iOS)
        let capsule = control("location-capsule")
        require(capsule, "the location capsule is missing", timeout: 20)
        capsule.press()
        #endif
        require(control("location-list-title"), "the location panel did not open", timeout: 15)
    }

    /// Goes to `path` from a row of the panel's opening level.
    private func goViaPanel(to path: String) {
        openPanel()
        let row = control("location-row:\(path)")
        require(row, "the panel has no row for \(path)", timeout: 15)
        row.press()
    }

    /// The fixture's Kyoto album, reached the way a user would: the panel to
    /// 摄影, then its cover. Not straight off the root wall — the order of the
    /// root's covers is the backend's to choose, so the cover may be off screen.
    private func openKyoto() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.photography)
        waitForFolder("摄影")
        let kyoto = cover(Fixture.kyoto)
        require(kyoto, "摄影 has no Kyoto cover")
        kyoto.press()
        waitForFolder("[2024-04-12] 京都岚山 [8P+1V]")
    }

    // MARK: - The album wall

    /// The app opens on the library's album wall: every album, flattened.
    func testRootWallLoadsAlbums() {
        let cell = firstFolderCell()
        waitForFolder("图库", count: "10 个相册")

        // Existence is not enough. A regression once collapsed every column to
        // the 1pt floor; every existence assertion still passed while the wall
        // was a hairline. Assert the cell occupies a plausible share of the
        // screen. On macOS the application element has no frame — the size
        // lives on the window.
        let windowWidth = app.windows.firstMatch.frame.width
        let containerWidth = windowWidth > 0 ? windowWidth : app.frame.width
        XCTAssertGreaterThan(containerWidth, 0, "could not measure the container")
        XCTAssertGreaterThan(
            cell.frame.width,
            containerWidth / 6,
            "cell is \(cell.frame.width)pt wide in a \(containerWidth)pt container — the wall collapsed"
        )
        XCTAssertGreaterThan(cell.frame.height, 20, "cell has no height")
    }

    /// A cover carries one line: the album's name without its leading tags, or
    /// — for a generic name like 图片 — the name of the folder it sits in.
    func testCoversNameTheirAlbum() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.photography)
        waitForFolder("摄影", count: "4 个相册")

        // What the cover shows, read off its text; VoiceOver gets the full
        // original name instead (the design keeps it there).
        let kyoto = cover(Fixture.kyoto)
        require(kyoto, "摄影 has no Kyoto cover")
        XCTAssertTrue(
            kyoto.staticTexts["京都岚山 [8P+1V]"].exists,
            "the leading date tag should be gone. Cover:\n\(kyoto.debugDescription)"
        )
        XCTAssertEqual(text(of: kyoto), "[2024-04-12] 京都岚山 [8P+1V]", "VoiceOver reads the full name")

        let fuji = cover(Fixture.fujiPictures)
        require(fuji, "摄影 has no cover for Fuji's 图片")
        XCTAssertTrue(
            fuji.staticTexts["富士山 [6P+2V]"].exists,
            "a cover named 图片 should show its parent's name. Cover:\n\(fuji.debugDescription)"
        )
    }

    /// Resizing the wall must not also open what is under the fingers.
    ///
    /// The cells are `Button`s, and a SwiftUI tap does not care how many fingers
    /// are on the screen. The pinch is attached with `.simultaneousGesture` —
    /// the modifier whose entire meaning is "do not make the other gestures
    /// fail" — so nothing stopped a pinch from resizing the wall *and* opening
    /// the album the still finger happened to be resting on. See MultiTouch.
    func testPinchingTheWallDoesNotOpenACell() throws {
        #if os(macOS)
        // Pinch is a touch gesture. The desktop resizes the wall with ⌘+wheel
        // and from the menu bar, neither of which can carry a stray click along.
        throw XCTSkip("pinch is a touch gesture — the macOS wall resizes with ⌘+wheel")
        #else
        try XCTSkipUnless(
            StaggeredTouch.isAvailable,
            "the two-finger synthesiser is out of date — see StaggeredTouch"
        )
        let cell = firstFolderCell()
        waitForFolder("图库")
        let titleBefore = shownName
        let frame = cell.frame

        // One finger holds the cell while the other lands late and pulls away.
        // See StaggeredTouch for why XCTest's own `pinch` cannot show this up —
        // and note that this synthesised gesture does *not* actually re-column
        // the wall: whatever SwiftUI's `MagnifyGesture` wants out of an event
        // stream, a hand-built one does not give it. What it does reproduce is
        // the half that matters here, the stationary finger reading as a press.
        StaggeredTouch.pinch(
            holding: CGPoint(x: frame.midX, y: frame.midY),
            dragging: CGPoint(x: frame.midX, y: frame.midY + 200),
            to: CGPoint(x: frame.midX, y: frame.midY + 350)
        )
        // Navigation is animated and the wall it lands on has to load, so give
        // it time to have happened before concluding that it did not.
        Thread.sleep(forTimeInterval: 2)
        XCTAssertEqual(
            shownName, titleBefore,
            "the still finger opened a cell — the wall is now showing \(shownName)"
        )

        // One finger still opens what it lands on.
        //
        // Tapped by its own identifier rather than through `firstFolderCell()`
        // twice: an XCUIElement query re-resolves on every access, so reading
        // the name off "the first cell" and then pressing "the first cell" can
        // land on two different albums if the wall moved in between.
        let identifier = firstFolderCell().identifier
        let name = String(
            identifier.replacingOccurrences(of: "folder-cell:", with: "")
                .split(separator: "/").last ?? ""
        )
        control(identifier).press()
        waitForFolder(name)
        #endif
    }

    /// The left-edge swipe goes back.
    ///
    /// The screen hides the navigation bar to draw its own title block, and
    /// UIKit disables the interactive pop gesture along with the bar — so this
    /// was silently gone once, on the one platform where it is how people go
    /// back. See InteractivePopEnabler.
    /// A sideways swipe on the library — where there is nothing to go back to —
    /// opens nothing, even when it ends on the cover it started on: a cover
    /// opens on a tap, not on a finger that travelled.
    func testASidewaysSwipeOnTheLibraryOpensNothing() throws {
        #if os(macOS)
        throw XCTSkip("a touch gesture")
        #else
        _ = firstFolderCell()
        waitForFolder("图库")
        for (from, to) in [(0.002, 0.3), (0.1, 0.4)] {
            app.coordinate(withNormalizedOffset: CGVector(dx: from, dy: 0.55))
                .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: to, dy: 0.55)))
            Thread.sleep(forTimeInterval: 1.5)
            XCTAssertEqual(shownName, "图库", "a swipe from \(from) to \(to) opened something")
            XCTAssertFalse(control("viewer-pager").exists, "a swipe opened the player")
        }
        #endif
    }

    func testEdgeSwipeGoesBack() throws {
        #if os(macOS)
        throw XCTSkip("the edge swipe is a touch gesture — the desktop pushes inside a split view")
        #else
        _ = firstFolderCell()
        waitForFolder("图库")

        // On the root there is nothing to pop, and the gesture must decline
        // rather than run. Enabling it by clearing the recogniser's delegate —
        // the recipe found everywhere — lets it start here and leaves the
        // navigation controller wedged; the last step is what catches that.
        edgeSwipeBack()
        Thread.sleep(forTimeInterval: 1)
        XCTAssertEqual(shownName, "图库", "swiping at the root went somewhere")

        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        edgeSwipeBack()
        waitForFolder("图库")

        // And the stack still works afterwards.
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        #endif
    }

    /// A cover *is* an album, so opening one goes straight to its pictures —
    /// and an album has nothing to switch to.
    func testOpeningAnAlbumLandsOnItsPictures() {
        openKyoto()
        waitForFolder("[2024-04-12] 京都岚山 [8P+1V]", count: "8 张 · 1 个视频")
        _ = firstMediaCell()
        XCTAssertFalse(control("view-switch:image").exists, "an album has photos only — no switch")
        XCTAssertFalse(control("view-switch:album").exists, "an album has photos only — no switch")
    }

    /// A folder with subfolders switches between its album wall and every
    /// picture below it, flattened.
    func testSwitchingToPhotosShowsEveryPictureBelow() {
        _ = firstFolderCell()
        let photos = control("view-switch:image")
        require(photos, "the root has no switch to its photos", timeout: 15)
        photos.press()
        _ = firstMediaCell()
        waitForFolder("图库", count: "101 张 · 14 个视频")

        control("view-switch:album").press()
        _ = firstFolderCell()
        waitForFolder("图库", count: "10 个相册")
    }

    /// Scrolling down folds the bottom bar to its capsule, giving the wall the
    /// screen; scrolling up, or stopping, brings the rest back.
    ///
    /// The switch and random are gone from the hierarchy while folded, so their
    /// existence is the signal — unlike an offset, it does not depend on where
    /// either platform puts the origin.
    func testBottomBarFoldsWhileScrollingDown() throws {
        #if os(macOS)
        // On macOS the lazy stack's first-visible index, which ScrollIntent is
        // derived from, has not been seen to change in a UI test — a known gap,
        // not a test to re-tune until it passes.
        throw XCTSkip("bar folding is unverified on macOS")
        #else
        _ = firstFolderCell()
        control("view-switch:image").press()
        _ = firstMediaCell()
        let random = control("random-button")
        require(random, "the bar has no random button", timeout: 15)

        // Several swipes: the first only leaves the lazy container's render
        // window, where the wall still counts as being at the top.
        var folded = false
        for _ in 0..<4 where !folded {
            scrollWall(towardsEnd: true)
            folded = !random.exists
        }
        XCTAssertTrue(folded, "scrolling down never folded the bar")
        XCTAssertTrue(control("location-capsule").exists, "the capsule must stay while folded")

        scrollWall(towardsEnd: false)
        waitUntil("scrolling up did not bring the bar back", timeout: 3) { random.exists }

        // And at rest it comes back by itself, away from the top too.
        scrollWall(towardsEnd: true)
        scrollWall(towardsEnd: true)
        waitUntil("the bar stayed folded once the wall stopped", timeout: 6) { random.exists }
        #endif
    }

    // MARK: - The location panel

    /// The whole capsule opens the panel, not just its icon and name. The hit
    /// shape once sat inside the frame that stretches the capsule across the
    /// bar, leaving its empty right half dead to a tap.
    func testTheWholeCapsuleOpensThePanel() throws {
        #if os(macOS)
        throw XCTSkip("the panel is a permanent sidebar on macOS — the capsule has nothing to open")
        #else
        _ = firstFolderCell()
        let capsule = control("location-capsule")
        require(capsule, "the location capsule is missing", timeout: 20)
        capsule.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
        require(control("location-list-title"), "a tap on the capsule's right end did not open the panel", timeout: 10)
        #endif
    }

    /// A row with albums under it opens on its album wall.
    func testThePanelOpensAFolderWithAlbumsOnItsAlbumWall() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.photography)
        waitForFolder("摄影", count: "4 个相册")
        _ = firstFolderCell()
    }

    /// A row without albums under it is an album, and opens on its photos.
    func testThePanelOpensAnAlbumOnItsPhotos() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图", count: "60 张")
        _ = firstMediaCell()
    }

    /// The two hit areas of an ancestor: its name lists that level, without
    /// going anywhere; 进入 goes there.
    func testThePanelListsALevelWithoutGoingThere() {
        openKyoto()
        openPanel()
        let listTitle = control("location-list-title")
        waitUntil("the panel should open on the level holding the album, reads \(text(of: listTitle))") {
            text(of: listTitle) == "2024 · 1 个文件夹"
        }
        require(control("location-row:\(Fixture.kyoto)"), "the current album is not listed")

        control("location-level:\(Fixture.photography)").press()
        waitUntil("naming 摄影 should list it, reads \(text(of: listTitle))") {
            text(of: listTitle) == "摄影 · 1 个文件夹"
        }
        require(control("location-row:摄影/每日一图"), "the branch towards the album is not listed")

        control("location-enter:\(Fixture.photography)").press()
        waitForFolder("摄影", count: "4 个相册")
    }

    /// The levels are one line high however few there are. The rail is drawn
    /// with shapes that take any height offered, and with two levels on a
    /// half-height sheet each row once stretched to over twice its size.
    func testThePanelsLevelsStayOneLineHigh() {
        openKyoto()
        openPanel()
        control("location-level:\(Fixture.photography)").press()
        let branch = control("location-row:摄影/每日一图")
        require(branch, "the branch towards the album is not listed")
        branch.press()
        waitForFolder("每日一图")
        openPanel()
        for path in ["", Fixture.photography] {
            let level = control("location-level:\(path)")
            require(level, "the panel has no level \(path)", timeout: 10)
            XCTAssertLessThan(level.frame.height, 60, "the level \(path) is \(level.frame.height)pt high")
        }
    }

    // MARK: - Up and back

    /// Back goes to the page this one was opened from, and keeps going up from
    /// there — never back down into the album. Twice in a row climbs twice: on
    /// iOS the second swipe is made on a screen uncovered by the first, not on
    /// one just pushed, and once did nothing (InteractivePop).
    func testGoingUpFromAnAlbum() throws {
        // Opened from 摄影's wall, though the album sits two folders further
        // down: Back is that wall.
        openKyoto()
        goBack()
        waitForFolder("摄影")
        goBack()
        waitForFolder("图库")
    }

    /// Back never goes sideways: after the panel has moved to another branch,
    /// it climbs from there instead of returning to the branch that was left.
    func testBackNeverGoesSideways() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        goViaPanel(to: Fixture.photography)
        waitForFolder("摄影")
        goBack()
        waitForFolder("图库")
    }

    // MARK: - The player

    // MARK: - Video

    /// Seconds into the clip, from the progress strip's "0:03 / 0:06".
    private func playedSeconds() -> Int? {
        let progress = control("video-progress")
        guard progress.exists, let value = progress.value as? String,
              let played = value.split(separator: "/").first else { return nil }
        let parts = played.trimmingCharacters(in: .whitespaces).split(separator: ":").compactMap { Int($0) }
        guard parts.count == 2 else { return nil }
        return parts[0] * 60 + parts[1]
    }

    /// The video page names a clip it cannot play in its label.
    private var videoFailed: Bool { control("viewer-video").label == "无法播放此视频" }

    #if os(iOS)
    /// Whether the middle of the screen shows a picture rather than black. The
    /// clock runs on with the sound even when no picture comes out, so a clock
    /// alone does not prove a clip plays.
    private func showsPicture() -> Bool {
        guard let image = app.screenshot().image.cgImage else { return false }
        let band = CGRect(x: image.width / 4, y: image.height / 3, width: image.width / 2, height: image.height / 3)
        guard let middle = image.cropping(to: band) else { return false }
        let side = 16
        var pixels = [UInt8](repeating: 0, count: side * side * 4)
        let drawn = pixels.withUnsafeMutableBytes { buffer -> Bool in
            guard let context = CGContext(
                data: buffer.baseAddress, width: side, height: side, bitsPerComponent: 8, bytesPerRow: side * 4,
                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
            ) else { return false }
            context.draw(middle, in: CGRect(x: 0, y: 0, width: side, height: side))
            return true
        }
        guard drawn else { return false }
        var brightest = 0
        for offset in stride(from: 0, to: pixels.count, by: 4) {
            let red = Int(pixels[offset])
            let green = Int(pixels[offset + 1])
            let blue = Int(pixels[offset + 2])
            brightest = max(brightest, (red + green + blue) / 3)
        }
        return brightest > 40
    }
    #endif

    /// Every container and codec in the fixture plays: a picture shows, the
    /// clock runs and no clip reports it cannot be played. These are what
    /// AVPlayer refused — Xvid in AVI, HEVC tagged hev1, VP9 in WebM, FLV,
    /// MPEG-TS, WMV.
    func testEveryFormatInTheLibraryPlays() throws {
        #if os(macOS)
        throw XCTSkip("paging the macOS player is a scroll, not a swipe; the formats are the same code on both")
        #else
        _ = firstFolderCell()
        goViaPanel(to: Fixture.clips)
        waitForFolder("视频合集", count: "10 个视频")
        let first = control("media-cell:\(Fixture.clips)/fmt_1_xvid.avi")
        require(first, "the Xvid clip is not on the wall")
        first.press()

        let names = ["fmt_1_xvid.avi", "fmt_2_hev1.mp4", "fmt_3_vp9.webm", "fmt_4_h264.flv", "fmt_5_h264.ts", "fmt_6_wmv.wmv"]
        for (index, name) in names.enumerated() {
            if index > 0 { pageForward() }
            waitUntil("the player is on '\(text(of: control("viewer-filename")))', not \(name)", timeout: 15) {
                text(of: control("viewer-filename")) == name
            }
            waitUntil("\(name) did not play: the clock reads \(String(describing: playedSeconds()))", timeout: 15) {
                videoFailed || (playedSeconds() ?? 0) >= 2
            }
            XCTAssertFalse(videoFailed, "\(name) reports it cannot be played")
            XCTAssertTrue(showsPicture(), "\(name) plays without a picture")
        }
        #endif
    }

    /// A clip stops on its last frame; play there starts it over rather than
    /// doing nothing.
    func testPlayAtTheEndStartsTheClipOver() throws {
        #if os(macOS)
        throw XCTSkip("the same code on both; opening a clip by its cell is a touch gesture here")
        #else
        _ = firstFolderCell()
        goViaPanel(to: Fixture.clips)
        waitForFolder("视频合集")
        let clip = control("media-cell:\(Fixture.clips)/fmt_1_xvid.avi")
        require(clip, "the Xvid clip is not on the wall")
        clip.press()
        let button = control("video-playpause")
        require(button, "the video has no play/pause button", timeout: 10)
        waitUntil("the clip did not reach its end (clock at \(String(describing: playedSeconds())))", timeout: 20) {
            (playedSeconds() ?? 0) >= 6 && button.label == "播放"
        }
        button.press()
        waitUntil("play at the end did not start over (clock at \(String(describing: playedSeconds())))", timeout: 10) {
            if let seconds = playedSeconds() { return seconds >= 1 && seconds < 6 }
            return false
        }
        waitUntil("the clip started over but does not play", timeout: 5) { button.label == "暂停" }
        #endif
    }

    /// Leaving the app pauses the clip and takes its picture off the GPU; coming
    /// back plays on from where it was — not black, not from the start, and not
    /// failed for a silent clip whose only track was switched off.
    func testAVideoPlaysOnAfterTheAppComesBack() throws {
        #if os(macOS)
        throw XCTSkip("there is no home button to background the app with")
        #else
        _ = firstFolderCell()
        goViaPanel(to: Fixture.clips)
        waitForFolder("视频合集")
        let clip = control("media-cell:\(Fixture.clips)/fmt_7_silent.mp4")
        require(clip, "the silent clip is not on the wall")
        clip.press()
        waitUntil("the clip did not start", timeout: 15) { (playedSeconds() ?? 0) >= 2 }
        let left = playedSeconds() ?? 0

        XCUIDevice.shared.press(.home)
        Thread.sleep(forTimeInterval: 2)
        app.activate()
        XCTAssertTrue(app.wait(for: .runningForeground, timeout: 10), "the app did not come back")
        let back = playedSeconds() ?? 0
        XCTAssertGreaterThanOrEqual(back, left, "the clip started over instead of playing on")
        waitUntil("the clip did not play on after coming back (clock at \(back)s)", timeout: 10) {
            videoFailed || (playedSeconds() ?? 0) > back
        }
        XCTAssertFalse(videoFailed, "coming back failed the clip")
        XCTAssertTrue(showsPicture(), "the clip came back without a picture")
        #endif
    }

    // MARK: - Links

    /// A gallery:// link: the web's path under the app's scheme.
    private func link(_ path: String, mode: String? = nil) -> URL {
        var components = URLComponents()
        components.scheme = "gallery"
        components.host = ""
        components.path = "/" + path
        if let mode { components.queryItems = [URLQueryItem(name: "mode", value: mode)] }
        return components.url!
    }

    /// A link is the web's address with the app's scheme: it opens the folder it
    /// names, in the view it names.
    func testALinkOpensTheFolderItNames() {
        _ = firstFolderCell()
        app.open(link(Fixture.photography, mode: "image"))
        waitForFolder("摄影")
        _ = firstMediaCell()
    }

    /// A link to one video opens its album with the player on that video, even
    /// from inside the player on something else.
    func testALinkToAVideoOpensThePlayerOnIt() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        firstMediaCell().press()
        require(control("viewer-pager"), "the player did not open", timeout: 20)

        app.open(link(Fixture.kyoto + "/arashiyama_v_01.mp4"))
        require(control("viewer-video"), "the link did not open the player on the video", timeout: 20)
        waitUntil("the player is on '\(text(of: control("viewer-filename")))'") {
            text(of: control("viewer-filename")) == "arashiyama_v_01.mp4"
        }
        closeViewer()
        waitForFolder("[2024-04-12] 京都岚山 [8P+1V]")
    }

    /// Tapping a picture opens the one horizontal-swipe player (docs/adr/0001),
    /// which says where in the album it is and what the file is called; closing
    /// it returns to the wall.
    func testOpeningAndClosingViewer() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        firstMediaCell().press()

        require(control("viewer-pager"), "the player did not open", timeout: 20)
        let counter = control("viewer-counter")
        require(counter, "the player has no counter", timeout: 10)
        XCTAssertTrue(text(of: counter).hasSuffix(" / 60"), "counter read '\(text(of: counter))'")
        require(control("viewer-filename"), "the player does not name the file", timeout: 5)

        closeViewer()
        waitUntil("closing the player should return to the wall") { !control("viewer-pager").exists }
        _ = firstMediaCell(timeout: 10)
    }

    /// Swiping past the last item of an album lands on the first and back past
    /// the first lands on the last, and the player is then really on that page —
    /// one more swipe moves on, rather than sticking on the copy the wrap passes
    /// through.
    func testSwipingPastEitherEndWraps() throws {
        #if os(macOS)
        throw XCTSkip("no way found to page the macOS viewer from a UI test")
        #else
        _ = firstFolderCell()
        goViaPanel(to: Fixture.travel)
        waitForFolder("旅行", count: "2 个相册")
        let nara = cover(Fixture.nara)
        require(nara, "旅行 has no Nara cover")
        nara.press()
        waitForFolder("[2024.04] 奈良公园 [4P]", count: "4 张")
        firstMediaCell().press()

        let counter = control("viewer-counter")
        require(counter, "the player did not open", timeout: 20)
        let parts = text(of: counter).split(separator: "/").compactMap {
            Int($0.trimmingCharacters(in: .whitespaces))
        }
        guard parts.count == 2, parts[1] == 4 else { return XCTFail("counter read '\(text(of: counter))'") }
        let start = parts[0]

        for _ in start...4 { pageForward() }
        waitUntil("swiping past 4 / 4 did not wrap to 1, read '\(text(of: counter))'") {
            text(of: counter) == "1 / 4"
        }
        pageForward()
        waitUntil("the wrap left the player stuck, read '\(text(of: counter))'") {
            text(of: counter) == "2 / 4"
        }

        pageBack()
        pageBack()
        waitUntil("swiping back past 1 / 4 did not wrap to the last, read '\(text(of: counter))'") {
            text(of: counter) == "4 / 4"
        }
        pageBack()
        waitUntil("the backward wrap left the player stuck, read '\(text(of: counter))'") {
            text(of: counter) == "3 / 4"
        }
        #endif
    }

    /// Zoomed in, a swipe pans and stops at the picture's edge; only a fresh
    /// swipe from that edge turns the page (redesign spec, 播放器 → 手势规则).
    func testZoomedPictureTurnsThePageOnlyFromItsEdge() throws {
        #if os(macOS)
        throw XCTSkip("double tap and swipe are touch gestures — no way found to page the macOS viewer")
        #else
        _ = firstFolderCell()
        goViaPanel(to: Fixture.screenshots)
        waitForFolder("截图")
        firstMediaCell().press()
        let counter = control("viewer-counter")
        require(counter, "the player did not open", timeout: 20)
        let start = text(of: counter)

        control("viewer-pager").coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: 0.45)).doubleTap()
        Thread.sleep(forTimeInterval: 1)
        swipeTarget.swipeLeft()
        Thread.sleep(forTimeInterval: 1)
        XCTAssertEqual(text(of: counter), start, "the swipe that pans to the edge must stop there")

        swipeTarget.swipeLeft()
        waitUntil("a fresh swipe from the edge did not turn the page, still '\(text(of: counter))'") {
            text(of: counter) != start
        }
        #endif
    }

    /// A video page plays with its own controls, and a sideways drag on its
    /// progress strip moves the playhead, not the page. Opening a video is also
    /// a different view path from a picture — when it fails it takes the
    /// process down — so the app has to survive both arriving and leaving.
    func testVideoControlsScrubWithoutTurningThePage() {
        _ = firstFolderCell()
        goViaPanel(to: Fixture.clips)
        waitForFolder("视频合集", count: "10 个视频")
        firstMediaCell().press()

        require(control("viewer-video"), "a video did not open as a video", timeout: 20)
        let counter = control("viewer-counter")
        require(counter, "the player has no counter", timeout: 10)
        let start = text(of: counter)
        let progress = control("video-progress")
        require(progress, "the video has no progress bar", timeout: 10)
        require(control("video-playpause"), "the video has no play/pause button", timeout: 5)

        #if os(iOS)
        // Played on from the start first — a drag that moved nothing would
        // still read 0:00 — and the fixture clips run two seconds, so it stops
        // at its end: dragging most of the strip's width back lands on the start.
        let time = control("video-time")
        waitUntil("the video never played") { text(of: time) != "0:00" }
        Thread.sleep(forTimeInterval: 1)
        progress.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5))
            .press(forDuration: 0.1, thenDragTo: progress.coordinate(withNormalizedOffset: CGVector(dx: 0.05, dy: 0.5)))
        XCTAssertEqual(text(of: control("video-time")), "0:00", "the drag did not move the playhead")
        XCTAssertEqual(text(of: counter), start, "a drag on the progress strip turned the page")
        XCTAssertTrue(counter.exists, "a drag on the progress strip hid the controls")
        #endif

        Thread.sleep(forTimeInterval: 2)
        XCTAssertEqual(app.state, .runningForeground, "the app died while playing a video")
        #if os(iOS)
        // The strip lets go once the scrub ends: the next swipe pages.
        pageForward()
        waitUntil("the first swipe after a scrub did not turn the page") { text(of: counter) != start }
        Thread.sleep(forTimeInterval: 1)
        XCTAssertEqual(app.state, .runningForeground, "the app died leaving a video")
        #endif
    }

    /// `random` is an action, not a view: it goes straight into the player,
    /// and closing it puts the user back on the wall they left. See
    /// docs/adr/0008.
    func testRandomOpensThePlayerAndComesBack() {
        _ = firstFolderCell()

        let randomButton = control("random-button")
        require(randomButton, "the random button is missing", timeout: 15)
        randomButton.press()

        require(control("viewer-pager"), "random did not open the player", timeout: 45)
        closeViewer()

        require(control("random-button"), "closing the player should return to the wall")
        _ = firstFolderCell(timeout: 20)
    }

    /// The stream has no end: swiping past the opening batch must fetch another
    /// one rather than dead-ending. The two halves are unit-tested separately
    /// (RandomStream appends, ViewerPresenter re-publishes); this covers the
    /// wiring between them, which nothing else does.
    func testRandomStreamKeepsGoingPastTheFirstBatch() throws {
        #if os(macOS)
        throw XCTSkip("no way found to page the macOS viewer from a UI test")
        #else
        _ = firstFolderCell()

        let randomButton = control("random-button")
        require(randomButton, "the random button is missing", timeout: 15)
        randomButton.press()
        require(control("viewer-pager"), "random did not open the player", timeout: 45)

        // Comfortably past RandomStream.batchSize (30). A sequence that never
        // grew would simply stop moving at its end.
        for _ in 0..<40 {
            pageForward()
        }

        XCTAssertEqual(app.state, .runningForeground, "the app died swiping the stream")
        // The counter is the position with no denominator (docs/adr/0008), and
        // it must have moved well past the first batch. Swiping past the end of
        // a ScrollView does not close the player, so this is the assertion that
        // can fail when the stream quietly stops.
        let counter = control("viewer-counter")
        require(counter, "the position counter never appeared", timeout: 10)
        let reading = text(of: counter)
        guard let position = Int(reading) else {
            return XCTFail("counter read '\(reading)', expected a bare position")
        }
        XCTAssertGreaterThan(
            position, Self.randomBatchSize,
            "position \(position) never left the opening batch — the stream stopped growing"
        )
        #endif
    }
}

private extension XCUIElement {
    /// `tap()` compiles for macOS, but the event it synthesises there is a
    /// touch-style tap that an AppKit window never receives: the element stays
    /// exactly as it was and the test just times out waiting for a result
    /// (verified on macOS 27 / Xcode 27 — the toggle kept `value: 0`, the folder
    /// never pushed). `click()` is the mouse event a Mac app actually handles.
    func press() {
        #if os(macOS)
        click()
        #else
        tap()
        #endif
    }
}
