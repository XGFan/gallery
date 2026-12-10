import SwiftUI

/// The bar along the bottom of a folder screen: where you are, how you are
/// looking at it, and `random`.
///
/// - The location capsule names the folder and its parent and opens the
///   location panel — the way across and up (docs/adr/0011).
/// - The album / 照片 switch appears only where there is something to switch:
///   a folder without subfolders is an album, and has photos only.
/// - `random` is an action, not a view: it samples and enters the player, and
///   nothing stays selected (docs/adr/0008).
///
/// While the user scrolls down it folds to the capsule alone, on one line, and
/// unfolds at rest — the wall is the product. Without the capsule (macOS, where
/// the panel is the sidebar) the rest keeps to the trailing corner.
struct BottomBar: View {
    let name: String
    let parentName: String?
    /// The folder's counts, read out with the capsule; not drawn.
    let detail: String?
    let showsLocation: Bool
    let views: [FolderViewKind]
    let current: FolderViewKind
    let isExpanded: Bool
    let onLocation: () -> Void
    let onSelect: (FolderViewKind) -> Void
    let onRandom: () -> Void

    var body: some View {
        GlassEffectContainer(spacing: 8) {
            HStack(spacing: 8) {
                if showsLocation {
                    capsule
                } else {
                    Spacer(minLength: 0)
                }
                if isExpanded {
                    if views.count > 1 {
                        viewSwitch
                            .transition(.scale(scale: 0.8).combined(with: .opacity))
                    }
                    randomButton
                        .transition(.scale(scale: 0.8).combined(with: .opacity))
                }
            }
        }
        .padding(.horizontal, 16)
        .animation(.smooth(duration: 0.3), value: isExpanded)
    }

    // MARK: - Location capsule

    private var capsule: some View {
        Button(action: onLocation) {
            Group {
                if isExpanded {
                    capsuleLabel
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    // Hugs the name, capped, so the folded bar covers as little
                    // of the wall as it can.
                    capsuleLabel
                        .frame(maxWidth: 300, alignment: .leading)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            // After the frame, not inside it: a plain button answers only
            // where its label has content, and the stretched capsule's empty
            // right half was dead to a tap.
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: .capsule)
        .accessibilityLabel("位置：\(name)")
        .accessibilityValue(detail ?? "")
        .accessibilityIdentifier("location-capsule")
    }

    private var capsuleLabel: some View {
        HStack(spacing: 8) {
            Image(systemName: "folder.fill")
                .font(.subheadline)
            VStack(alignment: .leading, spacing: 0) {
                Text(name)
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(1)
                if isExpanded, let parentName {
                    Text(parentName)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, 18)
        .frame(height: 48)
    }

    // MARK: - album / 照片

    private var viewSwitch: some View {
        HStack(spacing: 2) {
            ForEach(views, id: \.self) { kind in
                Button { onSelect(kind) } label: {
                    Image(systemName: Self.icon(for: kind))
                        .font(.system(size: 17, weight: .medium))
                        .frame(width: 44, height: 40)
                        .background {
                            if kind == current {
                                Capsule().fill(.primary.opacity(0.12))
                            }
                        }
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                // On the button, not inside its label: a Button absorbs the
                // accessibility of its content and would hide an inner identifier.
                .accessibilityLabel(Self.label(for: kind))
                .accessibilityAddTraits(kind == current ? .isSelected : [])
                .accessibilityIdentifier("view-switch:\(kind.rawValue)")
            }
        }
        .padding(4)
        .glassEffect(.regular, in: .capsule)
    }

    /// The labels keep the web frontend's own words where it has them
    /// (GLOSSARY.md); “照片” is how the design names `image` in this switch.
    static func label(for kind: FolderViewKind) -> String {
        switch kind {
        case .album: "album"
        case .image: "照片"
        }
    }

    static func icon(for kind: FolderViewKind) -> String {
        switch kind {
        case .album: "rectangle.stack"
        case .image: "photo.on.rectangle"
        }
    }

    // MARK: - random

    private var randomButton: some View {
        Button(action: onRandom) {
            Image(systemName: "shuffle")
                .font(.system(size: 17, weight: .semibold))
                .frame(width: 48, height: 48)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: .circle)
        .accessibilityLabel("random")
        .accessibilityIdentifier("random-button")
    }
}
