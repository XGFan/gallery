import Foundation
import XCTest

@testable import TinyViewerCore

private struct GalleryViewModelTestFailure: Error {}
private enum GalleryViewModelTestError: Error {
    case fetchFailed
}

private func vmRequire(_ condition: @autoclosure () -> Bool, _ message: String? = nil) throws {
    if !condition() {
        if let message {
            print(message)
        }
        throw GalleryViewModelTestFailure()
    }
}

private func vmRequireEqual<T: Equatable>(_ actual: T, _ expected: T, _ message: String? = nil) throws {
    try vmRequire(actual == expected, message ?? "Expected \(expected), got \(actual)")
}

@MainActor
final class GalleryViewModelTests: XCTestCase {
    func testNextImageWrapsAroundFromLastToFirst() throws {
        let viewModel = makeViewModel(imageCount: 4)
        viewModel.currentIndex = 3

        viewModel.nextImage()

        try vmRequireEqual(viewModel.currentIndex, 0)
    }

    func testPreviousImageWrapsAroundFromFirstToLast() throws {
        let viewModel = makeViewModel(imageCount: 4)
        viewModel.currentIndex = 0

        viewModel.previousImage()

        try vmRequireEqual(viewModel.currentIndex, 3)
    }

    func testNearbyPrefetchURLsExcludeCurrentAndWrapAround() throws {
        let viewModel = makeViewModel(imageCount: 8)
        viewModel.currentIndex = 0

        let urlsFromStart = viewModel.nearbyImageURLsForPrefetch().map(\.absoluteString)

        try vmRequireEqual(
            urlsFromStart,
            [
                "https://example.com/file/image-5.jpg",
                "https://example.com/file/image-6.jpg",
                "https://example.com/file/image-7.jpg",
                "https://example.com/file/image-1.jpg",
                "https://example.com/file/image-2.jpg",
                "https://example.com/file/image-3.jpg"
            ]
        )
        try vmRequire(!urlsFromStart.contains("https://example.com/file/image-0.jpg"))

        viewModel.currentIndex = 7

        let urlsFromEnd = viewModel.nearbyImageURLsForPrefetch().map(\.absoluteString)

        try vmRequireEqual(
            urlsFromEnd,
            [
                "https://example.com/file/image-4.jpg",
                "https://example.com/file/image-5.jpg",
                "https://example.com/file/image-6.jpg",
                "https://example.com/file/image-0.jpg",
                "https://example.com/file/image-1.jpg",
                "https://example.com/file/image-2.jpg"
            ]
        )
        try vmRequire(!urlsFromEnd.contains("https://example.com/file/image-7.jpg"))
    }

    func testLoadImagesSetsErrorAndStopsLoadingWhenFetchFails() async throws {
        let viewModel = makeViewModel(imageCount: 0)

        viewModel.imageFetcher = { _ in
            throw GalleryViewModelTestError.fetchFailed
        }

        await viewModel.loadImages()

        try vmRequire(viewModel.error is GalleryViewModelTestError)
        try vmRequire(!viewModel.isLoading)
    }

    func testLoadImagesSuccessClearsErrorAndResetsIndex() async throws {
        let viewModel = makeViewModel(imageCount: 2)
        viewModel.error = GalleryViewModelTestError.fetchFailed
        viewModel.currentIndex = 1

        viewModel.imageFetcher = { _ in
            [ImageNode(name: "loaded", path: "loaded.jpg")]
        }

        await viewModel.loadImages()

        try vmRequireEqual(viewModel.images.count, 1)
        try vmRequireEqual(viewModel.images.first?.path, "loaded.jpg")
        try vmRequireEqual(viewModel.currentIndex, 0)
        try vmRequire(viewModel.error == nil)
        try vmRequire(!viewModel.isLoading)
    }

    private func makeViewModel(imageCount: Int) -> GalleryViewModel {
        let config = ImageGalleryConfig(baseURL: "https://example.com")
        let viewModel = GalleryViewModel(config: config)
        viewModel.images = (0..<imageCount).map {
            ImageNode(name: "image-\($0)", path: "image-\($0).jpg")
        }
        return viewModel
    }
}
