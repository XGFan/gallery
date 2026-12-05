import Kingfisher
import SwiftUI

/// One cell on a wall: an album's cover on the album wall, an image or a video
/// on the photo wall.
struct WallCell: View {
    let entry: WallEntry
    let size: CGSize
    let imageURL: URL?

    @Environment(\.displayScale) private var displayScale

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            thumbnail
            overlay
        }
        .contentShape(Rectangle())
    }

    /// Stable identifiers so the UI tests can find and tap specific cells.
    static func identifier(for entry: WallEntry) -> String {
        switch entry {
        case .folder(let f): "folder-cell:\(f.path)"
        case .media(let m): "media-cell:\(m.path)"
        }
    }

    private var thumbnail: some View {
        KFImage(imageURL)
            // Decoding at display size is what keeps memory bounded — the source
            // tier is 1920px on the long edge (docs/adr/0005), which would cost
            // ~10MB of bitmap per cell if decoded full-size.
            .setProcessor(
                DownsamplingImageProcessor(
                    size: CGSize(
                        width: size.width * displayScale,
                        height: size.height * displayScale
                    )
                )
            )
            .cacheOriginalImage()
            .fade(duration: 0.15)
            .placeholder {
                Rectangle().fill(.quaternary)
            }
            .resizable()
            .scaledToFill()
            .frame(width: size.width, height: size.height)
            .clipped()
    }

    @ViewBuilder
    private var overlay: some View {
        switch entry {
        case .folder(let folder):
            // A cover is about its picture: one line, on a short fade, and no
            // more. The line is cleaned up for the wall (CoverTitle); VoiceOver
            // still reads the folder's full name.
            HStack(spacing: 4) {
                if folder.counts?.isVideoOnly == true {
                    Image(systemName: "play.fill")
                        .font(.system(size: 10, weight: .bold))
                }
                Text(CoverTitle.text(for: folder.path))
                    .font(.footnote.weight(.semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(.white)
            .padding(.horizontal, 10)
            .padding(.top, 24)
            .padding(.bottom, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                LinearGradient(colors: [.clear, .black.opacity(0.6)], startPoint: .top, endPoint: .bottom)
            }
            .accessibilityElement(children: .ignore)
            // The full original name, not the shortened line on the cover: the
            // design keeps the tags and the generic names for VoiceOver.
            .accessibilityLabel(Text(folder.name))

        case .media(let media) where media.isVideo:
            ZStack {
                Image(systemName: "play.circle.fill")
                    .font(.system(size: 30))
                    .foregroundStyle(.white.opacity(0.9))
                    .shadow(radius: 4)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                if let duration = media.durationSec, duration > 0 {
                    Text(Self.formatDuration(duration))
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.white)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 2)
                        .background(.black.opacity(0.55), in: RoundedRectangle(cornerRadius: 4))
                        .padding(6)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                }
            }

        case .media:
            EmptyView()
        }
    }

    static func formatDuration(_ seconds: Double) -> String {
        let total = Int(seconds.rounded())
        let hours = total / 3600
        let minutes = (total % 3600) / 60
        let secs = total % 60
        if hours > 0 {
            return String(format: "%d:%02d:%02d", hours, minutes, secs)
        }
        return String(format: "%d:%02d", minutes, secs)
    }
}
