import XCTest

@testable import GalleryApp

/// Serves canned HTTP responses so the client and the paging state machine can
/// be driven without a backend.
final class StubURLProtocol: URLProtocol, @unchecked Sendable {
    struct Response {
        var status: Int = 200
        var contentType: String = "application/json; charset=utf-8"
        var body: Data = Data()
        var delay: TimeInterval = 0
    }

    nonisolated(unsafe) static var handler: (@Sendable (URLRequest) -> Response)?

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let response = Self.handler?(request) ?? Response()
        let deliver = { [weak self] in
            guard let self, let url = self.request.url else { return }
            let http = HTTPURLResponse(
                url: url,
                statusCode: response.status,
                httpVersion: "HTTP/1.1",
                headerFields: ["Content-Type": response.contentType]
            )!
            self.client?.urlProtocol(self, didReceive: http, cacheStoragePolicy: .notAllowed)
            self.client?.urlProtocol(self, didLoad: response.body)
            self.client?.urlProtocolDidFinishLoading(self)
        }
        if response.delay > 0 {
            DispatchQueue.global().asyncAfter(deadline: .now() + response.delay, execute: deliver)
        } else {
            deliver()
        }
    }

    override func stopLoading() {}
}

private func stubbedClient() -> GalleryClient {
    let config = URLSessionConfiguration.ephemeral
    config.protocolClasses = [StubURLProtocol.self]
    return GalleryClient(
        baseURL: URL(string: "https://gallery.example.com")!,
        session: URLSession(configuration: config)
    )
}

final class GalleryClientDecodingTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.handler = nil
        super.tearDown()
    }

    /// The backend declares `cover` as a non-pointer struct with `omitempty`,
    /// which does nothing for a struct — so a folder whose subtree holds no
    /// media serialises as `"cover": {}`. A required `path` made that fail to
    /// decode, and because the failure is top-level it took the entire listing
    /// with it: one media-less subfolder blanked out its parent.
    func testEmptyCoverObjectDoesNotPoisonTheWholeListing() async throws {
        let json = """
        {"counts":{"albums":2,"images":5,"videos":1},"folders":[
          {"name":"empty","path":"a/empty","cover":{},"counts":{"albums":0,"images":0,"videos":1}},
          {"name":"real","path":"a/real","cover":{"name":"c.jpg","path":"a/real/c.jpg","width":100,"height":200},
           "counts":{"albums":0,"images":5,"videos":0}}
        ]}
        """
        StubURLProtocol.handler = { _ in .init(body: Data(json.utf8)) }

        let listing = try await stubbedClient().folders(path: "a")

        XCTAssertEqual(listing.folders.count, 2, "the empty cover must not drop either folder")
        let empty = listing.folders[0]
        XCTAssertNil(empty.cover?.path, "empty cover has no path")
        XCTAssertEqual(empty.aspectRatioFallbackCheck, 2.0 / 3.0, accuracy: 0.001)
        XCTAssertEqual(empty.counts?.isVideoOnly, true, "video-only is told from the counts, not the cover")
        XCTAssertEqual(listing.counts, FolderCounts(albums: 2, images: 5, videos: 1))
    }

    /// `/api/album` entries carry counts too; a backend that has not been
    /// updated yet sends none, and that must not fail the decode.
    func testAlbumEntriesDecodeWithAndWithoutCounts() async throws {
        let json = """
        [{"name":"a","path":"x/a","cover":{},"counts":{"albums":0,"images":3,"videos":0}},
         {"name":"b","path":"x/b","cover":{}}]
        """
        StubURLProtocol.handler = { _ in .init(body: Data(json.utf8)) }

        let entries = try await stubbedClient().album(path: "x")

        guard case .folder(let a) = entries[0], case .folder(let b) = entries[1] else {
            return XCTFail("expected albums")
        }
        XCTAssertEqual(a.counts?.images, 3)
        XCTAssertNil(b.counts)
    }

    /// The backend tags `Size` with `omitempty`, which applies to `int` too: a
    /// medium whose size probe has not run yet arrives with no width/height at
    /// all. Required fields would fail the decode at the top level and take the
    /// entire page down over one un-probed file.
    func testMediaPageSurvivesItemsWithoutSize() async throws {
        let json = """
        {"items":[
          {"type":"image","name":"probed.jpg","path":"p/probed.jpg","width":100,"height":200},
          {"type":"image","name":"unprobed.jpg","path":"p/unprobed.jpg"},
          {"type":"video","name":"noprobe.mp4","path":"p/noprobe.mp4"}
        ],"total":3,"offset":0,"limit":3}
        """
        StubURLProtocol.handler = { _ in .init(body: Data(json.utf8)) }

        let page = try await stubbedClient().mediaPage(path: "p", offset: 0, limit: 3)

        XCTAssertEqual(page.items.count, 3, "one un-probed item must not drop the whole page")
        XCTAssertEqual(page.items[1].width, 0)
        XCTAssertEqual(page.items[1].aspectRatio, 2.0 / 3.0, accuracy: 0.001, "falls back to portrait")
        XCTAssertTrue(page.items[2].isVideo)
    }

    func testMediaPageWithTargetSendsTargetQueryWithoutOffset() async throws {
        let seen = QueryRecorder()
        StubURLProtocol.handler = { request in
            seen.record(request.url?.query ?? "")
            return .init(body: mediaPageJSON(offset: 14925, limit: 150, total: 20000))
        }

        let page = try await stubbedClient().mediaPage(path: "p", limit: 150, target: "p/15000.jpg")

        XCTAssertEqual(page.offset, 14925)
        XCTAssertEqual(page.total, 20000)
        XCTAssertTrue(seen.last.contains("limit=150"), "got \(seen.last)")
        XCTAssertTrue(seen.last.contains("target=p/15000.jpg") || seen.last.contains("target=p%2F15000.jpg"), "got \(seen.last)")
        XCTAssertFalse(seen.last.contains("offset="), "target lookup must not send offset: \(seen.last)")
    }

    /// A proxy's 502 error page is HTML too. Reporting it as "you're on the
    /// wrong network" sends the user to debug their Wi-Fi while the backend is
    /// merely restarting.
    func testServerErrorIsNotReportedAsNetworkProblem() async {
        StubURLProtocol.handler = { _ in
            .init(status: 502, contentType: "text/html", body: Data("<html>bad gateway</html>".utf8))
        }

        do {
            _ = try await stubbedClient().folders(path: "a")
            XCTFail("expected a failure")
        } catch let error as GalleryError {
            XCTAssertEqual(error, .http(502), "got \(error) — a 502 is a server error, not a network one")
        } catch {
            XCTFail("unexpected error \(error)")
        }
    }

    /// The genuine tinyauth signature: URLSession follows the 302 and lands on
    /// a 200 HTML login page.
    func testTwoHundredHtmlIsReportedAsNeedingTrustedNetwork() async {
        StubURLProtocol.handler = { _ in
            .init(status: 200, contentType: "text/html", body: Data("<html>login</html>".utf8))
        }

        do {
            _ = try await stubbedClient().folders(path: "a")
            XCTFail("expected a failure")
        } catch let error as GalleryError {
            XCTAssertEqual(error, .needsTrustedNetwork)
        } catch {
            XCTFail("unexpected error \(error)")
        }
    }
}


// File scope on purpose: the stub's handler is `@Sendable`, so it cannot capture
// `self` of a `@MainActor` XCTestCase.
private func mediaPageJSON(offset: Int, limit: Int, total: Int) -> Data {
    let end = min(offset + limit, total)
    let items = (offset..<max(offset, end)).map { index in
        """
        {"type":"image","name":"\(index).jpg","path":"p/\(index).jpg","width":100,"height":200}
        """
    }
    return Data("""
    {"items":[\(items.joined(separator: ","))],"total":\(total),"offset":\(offset),"limit":\(limit)}
    """.utf8)
}

private func intValue(in query: String, key: String) -> Int? {
    for pair in query.split(separator: "&") {
        let parts = pair.split(separator: "=", maxSplits: 1)
        if parts.count == 2, parts[0] == key { return Int(parts[1]) }
    }
    return nil
}

@MainActor
final class FolderStorePagingTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.handler = nil
        super.tearDown()
    }

    /// A superseded load's `defer` used to clear the in-flight flag while its
    /// replacement was still running. That re-opened the paging guard, letting
    /// the wall fetch the same offset again and append every item twice.
    ///
    /// Asserted directly on the flag rather than through a duplicate-entry
    /// count: the duplicate only appears if the wall happens to ask for more
    /// inside that window, which makes an entry-count assertion timing-dependent
    /// and prone to passing while the bug is present.
    func testSupersededLoadMustNotClearTheInFlightFlag() async {
        // The superseded (album) load returns *before* its replacement.
        StubURLProtocol.handler = { request in
            if request.url?.path.contains("/api/album/") == true {
                return .init(body: Data("[]".utf8), delay: 0.25)
            }
            let query = request.url?.query ?? ""
            let offset = intValue(in: query, key: "offset") ?? 0
            return .init(body: mediaPageJSON(offset: offset, limit: 150, total: 400), delay: 1.2)
        }

        let store = FolderStore(path: "p", view: .album, client: stubbedClient())
        let load = Task { await store.loadInitial() }
        try? await Task.sleep(nanoseconds: 50_000_000)

        store.view = .image      // supersedes the album load already in flight

        // By now the album load has returned (0.25s) and been discarded, while
        // the recursive one (1.2s) is still running.
        try? await Task.sleep(nanoseconds: 600_000_000)

        XCTAssertTrue(
            store.isLoading,
            "the superseded load cleared the in-flight flag while its replacement was still running"
        )

        _ = await load.result
        try? await Task.sleep(nanoseconds: 900_000_000)
    }

    /// A page failure must not permanently end paging with no way back.
    func testPageErrorIsRecoverableViaRetry() async {
        let failFirstMore = Mutex(false)
        StubURLProtocol.handler = { request in
            let query = request.url?.query ?? ""
            let offset = intValue(in: query, key: "offset") ?? 0
            if offset > 0 && !failFirstMore.exchangeTrue() {
                return .init(status: 500, body: Data("{}".utf8))
            }
            return .init(body: mediaPageJSON(offset: offset, limit: 150, total: 400))
        }

        let store = FolderStore(path: "p", view: .image, client: stubbedClient())
        await store.loadInitial()
        XCTAssertEqual(store.entries.count, 150)

        await store.loadMoreIfNeeded()
        XCTAssertNotNil(store.error, "the failed page should surface an error")
        XCTAssertEqual(store.entries.count, 150, "a failed page must not append anything")

        await store.retry()
        XCTAssertNil(store.error, "retry should clear the error")
        XCTAssertEqual(store.entries.count, 300, "retry should actually fetch the page")
    }

}

private func queryValue(in url: URL?, key: String) -> String? {
    guard let url else { return nil }
    return URLComponents(url: url, resolvingAgainstBaseURL: false)?
        .queryItems?
        .first(where: { $0.name == key })?
        .value
}

@MainActor
final class PendingItemOpenerTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.handler = nil
        super.tearDown()
    }

    /// Resolving a deep-linked item at a high offset must send exactly one
    /// `/api/media/*` request with `target` (never sequential `offset=0` pages)
    /// and support forward pagination from the returned window offset.
    func testResolvesHighOffsetPendingItemInOneTargetRequestAndExtendsForward() async {
        let requests = Counter()
        let seen = QueryRecorder()
        StubURLProtocol.handler = { request in
            requests.increment()
            seen.record(request.url?.query ?? "")
            if let target = queryValue(in: request.url, key: "target") {
                if target == "p/15000.jpg" {
                    return .init(body: mediaPageJSON(offset: 14925, limit: 150, total: 20000))
                }
                return .init(body: Data(#"{"items":[],"total":20000,"offset":20000,"limit":150}"#.utf8))
            }
            let offset = intValue(in: request.url?.query ?? "", key: "offset") ?? 0
            return .init(body: mediaPageJSON(offset: offset, limit: 150, total: 20000))
        }

        let navigator = Navigator()
        let presenter = ViewerPresenter()
        navigator.open(item: "p/15000.jpg")

        await PendingItemOpener.open(
            folderPath: "p",
            client: stubbedClient(),
            navigator: navigator,
            presenter: presenter
        )

        XCTAssertEqual(requests.value, 1, "high-offset deep link must resolve in one request")
        XCTAssertTrue(seen.last.contains("target="), "must query with target, not sequential offset: \(seen.last)")
        XCTAssertFalse(seen.last.contains("offset="), "must not fall back to offset=0 pagination: \(seen.last)")
        XCTAssertNil(navigator.pendingItem, "pendingItem must be cleared once resolved")

        guard let context = presenter.context else {
            return XCTFail("expected viewer to be presented")
        }
        XCTAssertEqual(context.baseOffset, 14925)
        XCTAssertEqual(context.startIndex, 75)
        XCTAssertEqual(context.totalCount, 20000)
        XCTAssertEqual(context.items.count, 150)
        XCTAssertEqual(context.items[context.startIndex].path, "p/15000.jpg")

        let initialID = context.id
        await presenter.requestMore()

        XCTAssertEqual(requests.value, 2)
        XCTAssertTrue(seen.last.contains("offset=15075"), "forward extend must fetch after baseOffset+count: \(seen.last)")
        XCTAssertEqual(presenter.context?.items.count, 300)
        XCTAssertEqual(presenter.context?.baseOffset, 14925)
        XCTAssertEqual(presenter.context?.startIndex, 75)
        XCTAssertEqual(presenter.context?.id, initialID)
    }

    /// A missing or deleted deep-linked item gets an empty `items` array with
    /// `offset == total` and must stop after 1 request without opening the viewer.
    func testMissingPendingItemStopsAfterOneRequest() async {
        let requests = Counter()
        StubURLProtocol.handler = { _ in
            requests.increment()
            return .init(body: Data(#"{"items":[],"total":150000,"offset":150000,"limit":150}"#.utf8))
        }

        let navigator = Navigator()
        let presenter = ViewerPresenter()
        navigator.open(item: "p/deleted.jpg")

        await PendingItemOpener.open(
            folderPath: "p",
            client: stubbedClient(),
            navigator: navigator,
            presenter: presenter
        )

        XCTAssertEqual(requests.value, 1, "missing deep link must stop after one request")
        XCTAssertNil(navigator.pendingItem, "pendingItem must be cleared when absent")
        XCTAssertNil(presenter.context, "viewer must not open for a missing item")
    }
}

/// The two endpoints the client gained in docs/adr/0007 and 0008. Both are new
/// wire formats, and a wire format that decodes wrong fails at the top level —
/// one bad field blanks the whole screen.
@MainActor
final class AlbumAndRandomTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.handler = nil
        super.tearDown()
    }

    /// `album` is a flat list of folders, and it is the root's landing view — so
    /// a decode failure here is a blank first screen.
    func testAlbumDecodesToFolderEntries() async throws {
        StubURLProtocol.handler = { _ in
            .init(body: Data("""
            [{"name":"SIREN","path":"Weibo/SIREN","cover":{"name":"c.jpg","path":"Weibo/SIREN/c.jpg","width":800,"height":1200}},
             {"name":"empty","path":"Weibo/empty","cover":{}}]
            """.utf8))
        }

        let entries = try await stubbedClient().album(path: "Weibo")
        XCTAssertEqual(entries.count, 2)
        guard case .folder(let first) = entries[0] else {
            return XCTFail("album must yield folders, not media")
        }
        XCTAssertEqual(first.path, "Weibo/SIREN")
        XCTAssertEqual(first.cover?.path, "Weibo/SIREN/c.jpg")

        // A media-less subtree serialises its cover as `{}`; a required field
        // there would take the whole listing down with it.
        guard case .folder(let second) = entries[1] else {
            return XCTFail("expected a folder")
        }
        XCTAssertNil(second.cover?.path)
    }

    /// `random` returns videos too now, and the client must not lose the type or
    /// the duration.
    func testRandomDecodesBothKinds() async throws {
        StubURLProtocol.handler = { _ in
            .init(body: Data("""
            [{"type":"image","name":"a.jpg","path":"p/a.jpg","width":100,"height":200,"parent":"p"},
             {"type":"video","name":"b.mp4","path":"p/b.mp4","width":1920,"height":1080,"duration_sec":12.5,"parent":"p"}]
            """.utf8))
        }

        let items = try await stubbedClient().random(path: "p", includeVideo: true, count: 30)
        XCTAssertEqual(items.count, 2)
        XCTAssertFalse(items[0].isVideo)
        XCTAssertTrue(items[1].isVideo)
        XCTAssertEqual(items[1].durationSec, 12.5)
    }

    func testRandomAsksForTheRightTypeAndCount() async throws {
        let seen = QueryRecorder()
        StubURLProtocol.handler = { request in
            seen.record(request.url?.query ?? "")
            return .init(body: Data("[]".utf8))
        }

        _ = try await stubbedClient().random(path: "p", includeVideo: false, count: 30)
        XCTAssertTrue(seen.last.contains("type=image"), "isolated mode must exclude videos: \(seen.last)")
        XCTAssertTrue(seen.last.contains("count=30"))
        XCTAssertTrue(seen.last.contains("flat=true"))
    }

    /// The stream is unbounded: each batch is appended, never replaced.
    func testStreamAppendsEachBatch() async {
        StubURLProtocol.handler = { _ in
            .init(body: Data("""
            [{"type":"image","name":"a","path":"p/a","width":1,"height":1},
             {"type":"image","name":"b","path":"p/b","width":1,"height":1}]
            """.utf8))
        }

        let stream = RandomStream(path: "p", client: stubbedClient(), includeVideo: true)
        let started = await stream.start()
        XCTAssertTrue(started)
        XCTAssertEqual(stream.items.count, 2)

        await stream.extendIfNeeded()
        XCTAssertEqual(stream.items.count, 4, "batches accumulate — the sequence grows as you swipe")
    }

    /// An empty batch is the backend saying there is nothing here. Without this
    /// the player would keep asking forever as the user swiped.
    func testEmptyBatchStopsTheStream() async {
        StubURLProtocol.handler = { _ in .init(body: Data("[]".utf8)) }

        let stream = RandomStream(path: "p", client: stubbedClient(), includeVideo: true)
        let started = await stream.start()
        XCTAssertFalse(started, "an empty folder must not open an empty player")
        XCTAssertTrue(stream.isExhausted)

        await stream.extendIfNeeded()
        XCTAssertTrue(stream.items.isEmpty)
    }
}

/// Captures what the `@Sendable` stub handler saw, for asserting on the request.
final class QueryRecorder: @unchecked Sendable {
    private let lock = NSLock()
    private var value = ""

    func record(_ query: String) {
        lock.lock(); defer { lock.unlock() }
        value = query
    }

    var last: String {
        lock.lock(); defer { lock.unlock() }
        return value
    }
}

// File scope, like mediaPageJSON: the stub's handler is `@Sendable` and cannot
// reach a `@MainActor` test case's statics.
private let folderListingJSON = Data("""
{"counts":{"albums":1,"images":4,"videos":0},"folders":[
  {"name":"b","path":"a/b","cover":{},"counts":{"albums":0,"images":4,"videos":0}}
]}
""".utf8)

@MainActor
final class FolderListStoreTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.handler = nil
        super.tearDown()
    }

    /// Unknown is not "no subfolders": a screen deciding it is a leaf while the
    /// answer is in flight would throw away its album wall.
    func testSubfoldersAreUnknownUntilTheAnswerLands() async {
        StubURLProtocol.handler = { _ in .init(body: folderListingJSON) }
        let store = FolderListStore(client: stubbedClient())
        XCTAssertNil(store.hasSubfolders("a"))

        await store.load("a")
        XCTAssertEqual(store.hasSubfolders("a"), true)
        XCTAssertEqual(store.listing(for: "a")?.folders.map(\.path), ["a/b"])
    }

    func testAFailureIsReportedAndKeepsTheFolderUnknown() async {
        StubURLProtocol.handler = { _ in .init(status: 404, body: Data(#"{"error":"folder not found"}"#.utf8)) }
        let store = FolderListStore(client: stubbedClient())
        await store.load("nope")
        XCTAssertEqual(store.error(for: "nope"), .http(404))
        XCTAssertNil(store.hasSubfolders("nope"))
    }

    /// The screen and the panel ask for the same folder at the same time; one
    /// request answers both.
    func testConcurrentLoadsOfTheSameFolderShareOneRequest() async {
        let requests = Counter()
        StubURLProtocol.handler = { _ in
            requests.increment()
            return .init(body: folderListingJSON, delay: 0.2)
        }
        let store = FolderListStore(client: stubbedClient())
        async let first: Void = store.load("a")
        async let second: Void = store.load("a")
        _ = await (first, second)
        XCTAssertEqual(requests.value, 1)
    }

    /// A refresh that fails keeps what is already on screen.
    func testAFailedRefreshKeepsTheOldAnswer() async {
        StubURLProtocol.handler = { _ in .init(body: folderListingJSON) }
        let store = FolderListStore(client: stubbedClient())
        await store.load("a")

        StubURLProtocol.handler = { _ in .init(status: 502, contentType: "text/html", body: Data()) }
        await store.load("a", refresh: true)
        XCTAssertEqual(store.hasSubfolders("a"), true)
        XCTAssertNil(store.error(for: "a"))
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var count = 0
    func increment() { lock.lock(); count += 1; lock.unlock() }
    var value: Int { lock.lock(); defer { lock.unlock() }; return count }
}

/// Minimal one-shot flag usable from the `@Sendable` stub handler.
final class Mutex: @unchecked Sendable {
    private let lock = NSLock()
    private var value: Bool

    init(_ value: Bool) { self.value = value }

    /// Returns the previous value and sets it to true.
    func exchangeTrue() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        let old = value
        value = true
        return old
    }
}

extension FolderNode {
    /// Exercises the cover's ratio fallback without reaching into WallEntry.
    var aspectRatioFallbackCheck: Double { cover?.aspectRatio ?? 2.0 / 3.0 }
}
