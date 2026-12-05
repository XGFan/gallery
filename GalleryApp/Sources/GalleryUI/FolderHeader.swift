import SwiftUI

/// The title block at the top of a folder screen.
///
/// It scrolls with the wall, so once the user is looking at pictures it costs
/// them nothing — the opposite of the floating bar it replaces, which sat on the
/// first row for good.
///
/// The parent line is the structural way up (`Navigator.goUp`), drawn as a
/// folder rather than as a back chevron on purpose: Back returns to wherever the
/// user came from, and after a jump from the location panel that is somewhere
/// else entirely.
struct FolderHeader: View {
    let parentName: String?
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
            if let parentName {
                Button(action: onUp) {
                    HStack(spacing: 6) {
                        Image(systemName: "folder.fill")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        Text(parentName)
                            .font(.subheadline)
                            .lineLimit(1)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("上一层：\(parentName)")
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
