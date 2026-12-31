import SwiftUI
import Kingfisher
import TinyViewerCore

public struct GalleryContentView: View {
    @ObservedObject var viewModel: GalleryViewModel
    let onImageSizeChanged: @MainActor @Sendable (CGSize) -> Void
    
    public init(viewModel: GalleryViewModel, onImageSizeChanged: @escaping @MainActor @Sendable (CGSize) -> Void) {
        self.viewModel = viewModel
        self.onImageSizeChanged = onImageSizeChanged
    }
    
    public var body: some View {
        ZStack(alignment: .bottomTrailing) {
            Group {
                if let currentImage = viewModel.currentImage,
                   let imageURL = viewModel.config.imageURL(for: currentImage) {
                    KFImage(imageURL)
                        .onSuccess { result in
                            Task { @MainActor in
                                onImageSizeChanged(result.image.size)
                            }
                        }
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                } else if viewModel.isLoading {
                    ProgressView()
                        .scaleEffect(2)
                        .frame(width: 100, height: 100)
                } else {
                    Text("No images")
                        .foregroundColor(.white)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            
            if viewModel.isPlaying {
                Image(systemName: "play.fill")
                    .font(.system(size: 12))
                    .foregroundColor(.white.opacity(0.5))
                    .padding(8)
            }
        }
        .background(Color.black)
        .onChangeCompat(of: viewModel.currentIndex) {
            viewModel.prefetchNearbyImages()
        }
    }
}

@MainActor
protocol SlideshowTimerControlling {
    func invalidate()
}

@MainActor
struct FoundationSlideshowTimer: SlideshowTimerControlling {
    let timer: Timer

    func invalidate() {
        timer.invalidate()
    }
}

@MainActor
public final class GalleryViewModel: TinyViewerCore.GalleryViewModel {
    @Published public var isPlaying: Bool = false

    private var slideshowTimer: (any SlideshowTimerControlling)?
    private let slideshowInterval: TimeInterval = 3.0

    var slideshowTimerFactory: (TimeInterval, @escaping @Sendable () -> Void) -> any SlideshowTimerControlling = { interval, handler in
        let timer = Timer.scheduledTimer(withTimeInterval: interval, repeats: true) { _ in
            handler()
        }
        return FoundationSlideshowTimer(timer: timer)
    }

    public override init(config: ImageGalleryConfig) {
        super.init(config: config)
    }

    public func togglePlayback() {
        isPlaying.toggle()
        if isPlaying {
            startSlideshow()
        } else {
            stopSlideshow()
        }
    }

    private func startSlideshow() {
        stopSlideshow()
        slideshowTimer = slideshowTimerFactory(slideshowInterval) { [weak self] in
            Task { @MainActor in
                self?.nextImage()
            }
        }
    }

    private func stopSlideshow() {
        slideshowTimer?.invalidate()
        slideshowTimer = nil
    }
}
