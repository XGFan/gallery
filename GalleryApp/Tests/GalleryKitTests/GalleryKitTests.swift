import XCTest

@testable import GalleryApp

final class GalleryPathTests: XCTestCase {
    /// The library is full of CJK names, spaces and brackets. Slashes must stay
    /// real separators while everything else gets encoded.
    func testEncodesSegmentsButKeepsSlashes() {
        XCTAssertEqual(GalleryPath.encode("Weibo/SIREN"), "Weibo/SIREN")
        XCTAssertEqual(
            GalleryPath.encode("Weibo/kyokyo不是qq啊"),
            "Weibo/kyokyo%E4%B8%8D%E6%98%AFqq%E5%95%8A"
        )

        let bracketed = GalleryPath.encode("Bunny/ [小倉ちよ]サン・ルイ/01.jpg")
        XCTAssertEqual(bracketed.components(separatedBy: "/").count, 3, "slashes must survive")
        XCTAssertTrue(bracketed.hasSuffix("/01.jpg"))
        XCTAssertFalse(bracketed.contains(" "), "spaces must be encoded")
        XCTAssertTrue(bracketed.contains("%5B"), "brackets must be encoded")
    }

    func testEmptyPath() {
        XCTAssertEqual(GalleryPath.encode(""), "")
    }
}

final class MasonryLayoutTests: XCTestCase {
    private struct Item: Identifiable, Hashable {
        let id: Int
        let ratio: Double
    }

    func testAssignsEachItemToShortestColumn() {
        // Square items in 3 columns should round-robin.
        let items = (0..<6).map { Item(id: $0, ratio: 1.0) }
        let columns = MasonryLayout.distribute(
            items, columnCount: 3, columnWidth: 100, aspectRatio: { $0.ratio }
        )

        XCTAssertEqual(columns.count, 3)
        XCTAssertEqual(columns.map(\.count), [2, 2, 2])
        XCTAssertEqual(columns[0].map(\.id), [0, 3])
        XCTAssertEqual(columns[1].map(\.id), [1, 4])
        XCTAssertEqual(columns[2].map(\.id), [2, 5])
    }

    /// A very tall item should push later items into the other columns, which is
    /// the entire reason for masonry over a fixed grid.
    func testTallItemDivertsFollowingItems() {
        let items = [
            Item(id: 0, ratio: 0.25),  // very tall
            Item(id: 1, ratio: 1.0),
            Item(id: 2, ratio: 1.0),
        ]
        let columns = MasonryLayout.distribute(
            items, columnCount: 2, columnWidth: 100, aspectRatio: { $0.ratio }
        )

        XCTAssertEqual(columns[0].map(\.id), [0])
        XCTAssertEqual(columns[1].map(\.id), [1, 2])
    }

    /// A zero or garbage ratio must not produce an infinite cell that starves
    /// every other column.
    func testClampsDegenerateRatios() {
        let items = [Item(id: 0, ratio: 0), Item(id: 1, ratio: 1), Item(id: 2, ratio: 1)]
        let columns = MasonryLayout.distribute(
            items, columnCount: 2, columnWidth: 100, aspectRatio: { $0.ratio }
        )
        XCTAssertEqual(columns.flatMap(\.self).count, 3, "no item may be dropped")

        let height = MasonryLayout.cellHeight(columnWidth: 100, aspectRatio: 0)
        XCTAssertTrue(height.isFinite && height > 0, "got \(height)")
        XCTAssertEqual(height, 500, accuracy: 0.001, "clamped to the 0.2 floor")
    }

    func testZeroColumnsYieldsNothingRatherThanCrashing() {
        let columns = MasonryLayout.distribute(
            [Item(id: 0, ratio: 1)], columnCount: 0, columnWidth: 100, aspectRatio: { $0.ratio }
        )
        XCTAssertTrue(columns.isEmpty)
    }
}

final class MasonryLayoutCacheTests: XCTestCase {
    private struct Item: Identifiable, Hashable {
        let id: Int
        let ratio: Double
    }

    private func makeItems(range: Range<Int>, seed: Int = 0) -> [Item] {
        let ratios: [Double] = [0.5, 0.75, 1.0, 1.33, 1.77, 0.2, 5.0, 0.0, 9.0, 0.67]
        return range.map { index in
            Item(id: index, ratio: ratios[(index + seed) % ratios.count])
        }
    }

    func testCacheMatchesDistributeAcrossHitsAppendsResizesAndReloads() {
        let cache = MasonryLayoutCache<Item>()

        // Initial 150-item page
        let page1 = makeItems(range: 0..<150)
        let cached1 = cache.columns(for: page1, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        let expected1 = MasonryLayout.distribute(page1, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        XCTAssertEqual(cached1, expected1)

        // Cache hit with identical inputs
        let cached1Hit = cache.columns(for: page1, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        XCTAssertEqual(cached1Hit, expected1)

        // 150-item page 2 append
        let page2 = page1 + makeItems(range: 150..<300)
        let cached2 = cache.columns(for: page2, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        let expected2 = MasonryLayout.distribute(page2, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        XCTAssertEqual(cached2, expected2)

        // 150-item page 3 append
        let page3 = page2 + makeItems(range: 300..<450)
        let cached3 = cache.columns(for: page3, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        let expected3 = MasonryLayout.distribute(page3, columnCount: 3, columnWidth: 120, aspectRatio: { $0.ratio })
        XCTAssertEqual(cached3, expected3)

        // Column-count change
        let cached5Cols = cache.columns(for: page3, columnCount: 5, columnWidth: 120, aspectRatio: { $0.ratio })
        let expected5Cols = MasonryLayout.distribute(page3, columnCount: 5, columnWidth: 120, aspectRatio: { $0.ratio })
        XCTAssertEqual(cached5Cols, expected5Cols)

        // Column-width change
        let cachedWide = cache.columns(for: page3, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio })
        let expectedWide = MasonryLayout.distribute(page3, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio })
        XCTAssertEqual(cachedWide, expectedWide)

        // Reload with the same item count (e.g. FolderStore.reload or .album -> .image)
        let reloadedSameCount = makeItems(range: 1000..<1450, seed: 3)
        let cachedReloadSame = cache.columns(
            for: reloadedSameCount, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        let expectedReloadSame = MasonryLayout.distribute(
            reloadedSameCount, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        XCTAssertEqual(cachedReloadSame, expectedReloadSame)

        // Reload with larger count but modified prefix (must NOT incrementally append)
        let reloadedLarger = makeItems(range: 2000..<2600, seed: 5)
        let cachedReloadLarger = cache.columns(
            for: reloadedLarger, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        let expectedReloadLarger = MasonryLayout.distribute(
            reloadedLarger, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        XCTAssertEqual(cachedReloadLarger, expectedReloadLarger)

        // Reload with smaller count
        let reloadedSmaller = makeItems(range: 0..<100, seed: 1)
        let cachedReloadSmaller = cache.columns(
            for: reloadedSmaller, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        let expectedReloadSmaller = MasonryLayout.distribute(
            reloadedSmaller, columnCount: 5, columnWidth: 160, aspectRatio: { $0.ratio }
        )
        XCTAssertEqual(cachedReloadSmaller, expectedReloadSmaller)

        // Zero columns
        let cachedZero = cache.columns(for: reloadedSmaller, columnCount: 0, columnWidth: 160, aspectRatio: { $0.ratio })
        XCTAssertTrue(cachedZero.isEmpty)
    }

    func testRepeatedLookupsPerformZeroRepartitionsAndAppendsOnlyDistributeNewItems() {
        let cache = MasonryLayoutCache<Item>()
        var aspectRatioCalls = 0
        let ratio: (Item) -> Double = { item in
            aspectRatioCalls += 1
            return item.ratio
        }

        let page1 = makeItems(range: 0..<150)
        _ = cache.columns(for: page1, columnCount: 4, columnWidth: 100, aspectRatio: ratio)
        XCTAssertEqual(aspectRatioCalls, 150)
        XCTAssertEqual(cache.fullRecomputeCount, 1)
        XCTAssertEqual(cache.incrementalAppendCount, 0)

        // Repeated lookups with unchanged inputs must not re-partition or touch aspectRatio.
        for _ in 0..<10 {
            _ = cache.columns(for: page1, columnCount: 4, columnWidth: 100, aspectRatio: ratio)
        }
        XCTAssertEqual(aspectRatioCalls, 150)
        XCTAssertEqual(cache.fullRecomputeCount, 1)
        XCTAssertEqual(cache.incrementalAppendCount, 0)

        // Appending a 150-item page must distribute only the 150 newly added items.
        let page2 = page1 + makeItems(range: 150..<300)
        _ = cache.columns(for: page2, columnCount: 4, columnWidth: 100, aspectRatio: ratio)
        XCTAssertEqual(aspectRatioCalls, 300)
        XCTAssertEqual(cache.fullRecomputeCount, 1)
        XCTAssertEqual(cache.incrementalAppendCount, 1)

        // Subsequent unchanged lookups stay at zero work.
        for _ in 0..<5 {
            _ = cache.columns(for: page2, columnCount: 4, columnWidth: 100, aspectRatio: ratio)
        }
        XCTAssertEqual(aspectRatioCalls, 300)
        XCTAssertEqual(cache.fullRecomputeCount, 1)
        XCTAssertEqual(cache.incrementalAppendCount, 1)

        // Column-count change forces a full recompute.
        _ = cache.columns(for: page2, columnCount: 6, columnWidth: 100, aspectRatio: ratio)
        XCTAssertEqual(aspectRatioCalls, 600)
        XCTAssertEqual(cache.fullRecomputeCount, 2)
        XCTAssertEqual(cache.incrementalAppendCount, 1)

        // Reload with identical count but different items forces a full recompute.
        let reloaded = makeItems(range: 500..<800)
        _ = cache.columns(for: reloaded, columnCount: 6, columnWidth: 100, aspectRatio: ratio)
        XCTAssertEqual(aspectRatioCalls, 900)
        XCTAssertEqual(cache.fullRecomputeCount, 3)
        XCTAssertEqual(cache.incrementalAppendCount, 1)
    }

    func testPerformanceDistributeBaselineOver2400Items() {
        let items = makeItems(range: 0..<2400)
        measure {
            for columnCount in 3...8 {
                let columns = MasonryLayout.distribute(
                    items,
                    columnCount: columnCount,
                    columnWidth: 120,
                    aspectRatio: { $0.ratio }
                )
                XCTAssertEqual(columns.count, columnCount)
            }
        }
    }

    func testPerformanceLayoutCacheHitsAndIncrementalAppendsOver2400Items() {
        let allItems = makeItems(range: 0..<2400)
        let pageSize = 150
        measure {
            for columnCount in 3...8 {
                let cache = MasonryLayoutCache<Item>()
                var loaded = Array(allItems.prefix(pageSize))
                _ = cache.columns(
                    for: loaded,
                    columnCount: columnCount,
                    columnWidth: 120,
                    aspectRatio: { $0.ratio }
                )
                var offset = pageSize
                while offset < allItems.count {
                    // Simulate repeated lookups between page loads.
                    _ = cache.columns(
                        for: loaded,
                        columnCount: columnCount,
                        columnWidth: 120,
                        aspectRatio: { $0.ratio }
                    )
                    let nextEnd = min(offset + pageSize, allItems.count)
                    loaded.append(contentsOf: allItems[offset..<nextEnd])
                    let columns = cache.columns(
                        for: loaded,
                        columnCount: columnCount,
                        columnWidth: 120,
                        aspectRatio: { $0.ratio }
                    )
                    XCTAssertEqual(columns.count, columnCount)
                    offset = nextEnd
                }
            }
        }
    }
}

@MainActor
final class MasonryWallBookkeepingTests: XCTestCase {
    private struct Item: Identifiable, Hashable {
        let id: Int
        let ratio: Double
    }

    func testSyncItemsUpdatesIndexAndTrailingIDsAndPreservesDuplicateIDs() {
        let bookkeeping = MasonryWallBookkeeping<Item>()
        let page1 = [
            Item(id: 0, ratio: 1),
            Item(id: 1, ratio: 1),
            Item(id: 1, ratio: 1),  // rescan duplicate must not trap
            Item(id: 2, ratio: 1),
        ]
        bookkeeping.syncItems(page1, trailingWindow: 2)

        XCTAssertEqual(bookkeeping.indexByID[0], 0)
        XCTAssertEqual(bookkeeping.indexByID[1], 1, "first occurrence wins for duplicate IDs")
        XCTAssertEqual(bookkeeping.indexByID[2], 3)
        XCTAssertEqual(bookkeeping.trailingIDs, [1, 2])

        bookkeeping.visibleIDs = [0, 1]
        bookkeeping.pinchAnchor = 1

        // Suffix append keeps visibleIDs and pinchAnchor intact while updating tail.
        let page2 = page1 + [Item(id: 3, ratio: 1), Item(id: 1, ratio: 1), Item(id: 4, ratio: 1)]
        bookkeeping.syncItems(page2, trailingWindow: 2)

        XCTAssertEqual(bookkeeping.indexByID[1], 1, "duplicate in later page keeps original index")
        XCTAssertEqual(bookkeeping.indexByID[3], 4)
        XCTAssertEqual(bookkeeping.indexByID[4], 6)
        XCTAssertEqual(bookkeeping.trailingIDs, [1, 4])
        XCTAssertEqual(bookkeeping.visibleIDs, [0, 1])
        XCTAssertEqual(bookkeeping.pinchAnchor, 1)
    }

    func testReloadWithSameCountClearsStaleVisibilityAndPinchAnchor() {
        let bookkeeping = MasonryWallBookkeeping<Item>()
        let first = (0..<4).map { Item(id: $0, ratio: 1) }
        bookkeeping.syncItems(first, trailingWindow: 2)
        bookkeeping.visibleIDs = [0, 1]
        bookkeeping.pinchAnchor = 0

        // Same count, completely replaced items (e.g. reload or .album -> .image).
        let replaced = (10..<14).map { Item(id: $0, ratio: 1) }
        bookkeeping.syncItems(replaced, trailingWindow: 2)

        XCTAssertTrue(bookkeeping.visibleIDs.isEmpty)
        XCTAssertNil(bookkeeping.pinchAnchor)
        XCTAssertEqual(bookkeeping.indexByID[10], 0)
        XCTAssertEqual(bookkeeping.trailingIDs, [12, 13])

        bookkeeping.visibleIDs = [10, 11]
        bookkeeping.pinchAnchor = 10
        bookkeeping.resetVisibility()
        XCTAssertTrue(bookkeeping.visibleIDs.isEmpty)
        XCTAssertNil(bookkeeping.pinchAnchor)
    }
}

final class MediaItemTests: XCTestCase {
    func testDecodesPagedResponseIncludingSnakeCaseDuration() throws {
        let json = """
        {"items":[
          {"type":"image","name":"a.jpg","path":"d/a.jpg","width":100,"height":200},
          {"type":"video","name":"b.mp4","path":"d/b.mp4","width":1920,"height":1080,"duration_sec":12.5}
        ],"total":8,"offset":0,"limit":2}
        """.data(using: .utf8)!

        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let page = try decoder.decode(MediaPage.self, from: json)

        XCTAssertEqual(page.total, 8)
        XCTAssertEqual(page.items.count, 2)
        XCTAssertFalse(page.items[0].isVideo)
        XCTAssertTrue(page.items[1].isVideo)
        XCTAssertEqual(page.items[1].durationSec, 12.5)
        XCTAssertEqual(page.items[0].aspectRatio, 0.5, accuracy: 0.001)
    }

    /// The backend omits width/height until the size probe has run.
    func testMissingSizeFallsBackToPortraitRatio() {
        let item = MediaItem(
            type: .image,
            name: "x.jpg",
            path: "x.jpg"
        )
        XCTAssertEqual(item.aspectRatio, 2.0 / 3.0, accuracy: 0.001)
    }

    func testFolderCoverDetectsVideoByExtension() {
        XCTAssertTrue(CoverNode(name: nil, path: "a/b.MP4", width: 1, height: 1).isVideo)
        XCTAssertFalse(CoverNode(name: nil, path: "a/b.jpg", width: 1, height: 1).isVideo)
    }
}

final class DurationFormatTests: XCTestCase {
    func testFormat() {
        XCTAssertEqual(WallCell.formatDuration(0), "0:00")
        XCTAssertEqual(WallCell.formatDuration(65), "1:05")
        XCTAssertEqual(WallCell.formatDuration(3661), "1:01:01")
    }
}
