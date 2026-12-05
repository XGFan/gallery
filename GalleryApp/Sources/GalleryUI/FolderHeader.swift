import SwiftUI

/// The title block at the top of a folder screen.
///
/// It scrolls with the wall, so once the user is looking at pictures it costs
/// them nothing — the opposite of the floating bar it replaces, which sat on the
/// first row for good.
///
/// The line above the title does what Back does — returns to the page this one
/// was opened from, always a folder above it (`Navigator`) — and names it. A
/// folder icon rather than a chevron: it reads as "the folder up there", which
/// is what it always is.
struct FolderHeader: View {
    let backName: String?
    let title: String
    let detail: String?
    /// A folder with subfolders gets the large title. An album gets the smaller
    /// one, so that three lines of a long album name still leave the wall in view.
    let prominent: Bool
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

            Text(title)
                .font(prominent ? .largeTitle.bold() : .title2.bold())
                .lineLimit(3)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("folder-title")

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
