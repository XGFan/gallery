import Combine
import Foundation
import XCTest

@testable import TinyViewerCore
@testable import TinyViewerMacOS

private struct MacOSGalleryViewModelTestFailure: Error {}

private func macRequire(_ condition: @autoclosure () -> Bool, _ message: String? = nil) throws {
    if !condition() {
        if let message {
            print(message)
        }
        throw MacOSGalleryViewModelTestFailure()
    }
}

private func macRequireEqual<T: Equatable>(_ actual: T, _ expected: T, _ message: String? = nil) throws {
    try macRequire(actual == expected, message ?? "Expected \(expected), got \(actual)")
}

@MainActor
private final class MockSlideshowTimer: SlideshowTimerControlling {
    var invalidateCallCount = 0

    func invalidate() {
        invalidateCallCount += 1
    }
}

@MainActor
final class MacOSGalleryViewModelTests: XCTestCase {
    func testTogglePlaybackUsesInjectedTimerSeamAndStopsDeterministically() async throws {
        let viewModel = makeViewModel(imageCount: 2)
        let timer = MockSlideshowTimer()
        var createdIntervals: [TimeInterval] = []
        var timerTick: (@Sendable () -> Void)?

        viewModel.slideshowTimerFactory = { interval, tick in
            createdIntervals.append(interval)
            timerTick = tick
            return timer
        }

        viewModel.togglePlayback()

        try macRequire(viewModel.isPlaying)
        try macRequireEqual(createdIntervals, [3.0])
        try macRequireEqual(timer.invalidateCallCount, 0)

        timerTick?()
        await Task.yield()
        try macRequireEqual(viewModel.currentIndex, 1)

        timerTick?()
        await Task.yield()
        try macRequireEqual(viewModel.currentIndex, 0)

        viewModel.togglePlayback()

        try macRequire(!viewModel.isPlaying)
        try macRequireEqual(timer.invalidateCallCount, 1)
    }

    func testTogglePlaybackPublishesObjectWillChange() throws {
        let viewModel = makeViewModel(imageCount: 2)
        let timer = MockSlideshowTimer()
        viewModel.slideshowTimerFactory = { _, _ in timer }

        var changeCount = 0
        let cancellable = viewModel.objectWillChange.sink {
            changeCount += 1
        }
        defer { cancellable.cancel() }

        viewModel.togglePlayback()
        viewModel.togglePlayback()

        try macRequireEqual(changeCount, 2)
    }

    private func makeViewModel(imageCount: Int) -> TinyViewerMacOS.GalleryViewModel {
        let config = ImageGalleryConfig(baseURL: "https://example.com")
        let viewModel = TinyViewerMacOS.GalleryViewModel(config: config)
        viewModel.images = (0..<imageCount).map {
            ImageNode(name: "image-\($0)", path: "image-\($0).jpg")
        }
        return viewModel
    }
}
