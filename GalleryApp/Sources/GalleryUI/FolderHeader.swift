import SwiftUI

/// The block at the top of a folder screen: the way back, and what the screen
/// holds ("12 个相册", "86 张 · 3 个视频").
///
/// It does not name the folder. The bottom bar's capsule does, and stays on
/// screen once this block has scrolled away; a title here only repeated it.
///
/// It scrolls with the wall, so once the user is looking at pictures it costs
/// them nothing — the opposite of the floating bar it replaces, which sat on the
/// first row for good.
///
/// The top line does what Back does — returns to the page this one was opened
/// from, always a folder above it (`Navigator`) — and names it. A folder icon
/// rather than a chevron: it reads as "the folder up there", which is what it
/// always is.
struct FolderHeader: View {
    let backName: String?
    let detail: String?
    /// The status-bar inset: the wall runs under it, so the block steps down.
    let topInset: CGFloat
    let onUp: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let backName {
                Button(action: onUp) {
                    HStack(spacing: 6) {
                        Image(systemName: "folder.fill")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        Text(backName)
                            .font(.subheadline)
                            .lineLimit(1)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("上一层：\(backName)")
                .accessibilityIdentifier("folder-up")
            }

            if let detail {
                Text(detail)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                    .accessibilityIdentifier("folder-detail")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.top, topInset + 8)
        .padding(.bottom, 12)
    }
}
