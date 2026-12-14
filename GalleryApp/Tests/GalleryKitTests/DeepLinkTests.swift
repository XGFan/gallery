import XCTest

@testable import GalleryApp

/// `gallery://` links: the web's address with the app's scheme, plus a path
/// straight to one picture or video.
final class DeepLinkTests: XCTestCase {
    private func link(_ string: String) -> DeepLink? {
        URL(string: string).flatMap(DeepLink.init)
    }

    /// The web address with its origin swapped: same path, same mode.
    func testTheWebAddressWithTheAppsScheme() {
        XCTAssertEqual(
            link("gallery:///%E6%91%84%E5%BD%B1/%E6%AF%8F%E6%97%A5%E4%B8%80%E5%9B%BE/2024?mode=image"),
            .folder(path: "摄影/每日一图/2024", view: .image)
        )
        XCTAssertEqual(link("gallery:///Weibo?mode=album"), .folder(path: "Weibo", view: .album))
    }

    /// No mode, or one the app does not have as a view (the web's `random`,
    /// the retired `explore`), leaves the view to the folder.
    func testAMissingOrForeignModeLeavesTheViewOpen() {
        XCTAssertEqual(link("gallery:///Weibo"), .folder(path: "Weibo", view: nil))
        XCTAssertEqual(link("gallery:///Weibo?mode=random"), .folder(path: "Weibo", view: nil))
        XCTAssertEqual(link("gallery:///Weibo?mode=explore"), .folder(path: "Weibo", view: nil))
    }

    /// Two slashes as well as three: the first folder is not taken for a host,
    /// so its case and spelling survive.
    func testTheFirstFolderIsNotAHost() {
        XCTAssertEqual(link("gallery://Beauty%20Video/Models"), .folder(path: "Beauty Video/Models", view: nil))
        XCTAssertEqual(link("gallery:///Beauty%20Video/Models/"), .folder(path: "Beauty Video/Models", view: nil))
    }

    func testTheLibraryItself() {
        XCTAssertEqual(link("gallery://"), .folder(path: "", view: nil))
        XCTAssertEqual(link("gallery:///?mode=album"), .folder(path: "", view: .album))
    }

    /// Percent-escapes come off: brackets, spaces and full-width characters are
    /// everyday in album names.
    func testEscapesAreDecoded() {
        let raw = "旅行/2024 关西七日/[2024.04] 奈良公园 [4P]"
        let escaped = raw.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed)!
        XCTAssertEqual(link("gallery:///" + escaped), .folder(path: raw, view: nil))
    }

    /// A path ending in a picture or a video is that item, whatever case its
    /// extension is in; an album name with a dot in it is still an album.
    func testAPathToAFileIsThatItem() {
        XCTAssertEqual(link("gallery:///Pussy/S/111%20(357).avi"), .media(path: "Pussy/S/111 (357).avi"))
        XCTAssertEqual(link("gallery:///a/clip.WEBM"), .media(path: "a/clip.WEBM"))
        XCTAssertEqual(link("gallery:///a/b/IMG_0001.JPG"), .media(path: "a/b/IMG_0001.JPG"))
        XCTAssertEqual(
            link("gallery:///%5B2024.04%5D%20%E5%A5%88%E8%89%AF"),
            .folder(path: "[2024.04] 奈良", view: nil)
        )
    }

    func testOtherSchemesAreNotLinks() {
        XCTAssertNil(link("https://gallery.test4x.com/Weibo?mode=image"))
        XCTAssertNil(link("tinyviewer://Weibo"))
    }
}

@MainActor
final class NavigatorLinkTests: XCTestCase {
    private func trail(_ nav: Navigator) -> [String] {
        nav.routes.map { "\($0.path):\($0.view.rawValue)" }
    }

    /// A link that names the view gets it, even where the panel would pick the
    /// other one.
    func testALinkToAFolderLandsInItsView() {
        let nav = Navigator()
        nav.go(to: "A/B", view: .image)
        XCTAssertEqual(trail(nav), ["A/B:image"])
        XCTAssertNil(nav.pendingItem)
    }

    /// A link to one item lands on its album's photos with the item pending,
    /// and keeps Back going up like any other landing.
    func testALinkToAnItemLandsOnItsAlbumsPhotos() {
        let nav = Navigator()
        nav.go(to: "A", view: .album)
        nav.open(item: "A/B/clip.mp4")
        XCTAssertEqual(trail(nav), ["A:album", "A/B:image"])
        XCTAssertEqual(nav.routes[1].backPath, "A")
        XCTAssertEqual(nav.pendingItem, "A/B/clip.mp4")
    }
}
