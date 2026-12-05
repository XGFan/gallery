import Kingfisher
import SwiftUI

/// Where am I, and how do I get somewhere else.
///
/// The folders above the current one run down the top, one per line, so a long
/// name or a deep path never has to fit across the screen — which is what sank
/// every breadcrumb design. Each level has two targets: its name lists that
/// level's subfolders below without going anywhere; “进入” opens the level's
/// album wall. The list scrolls on its own under levels that stay put, so the
/// way up is in reach however long a level is. See docs/adr/0011, which
/// replaces the drill-down sidebar of docs/adr/0010.
///
/// A sheet on iOS (half height, pull up for full), the sidebar on macOS.
struct LocationPanel: View {
    let currentPath: String
    let client: GalleryClient
    /// Navigate. The only way out of the panel.
    let onGo: (_ path: String, _ hasSubfolders: Bool) -> Void

    @Environment(FolderListStore.self) private var folderLists
    @Environment(\.displayScale) private var displayScale
    /// Which level's subfolders the list shows.
    @State private var level: String

    init(
        currentPath: String,
        client: GalleryClient,
        onGo: @escaping (_ path: String, _ hasSubfolders: Bool) -> Void
    ) {
        self.currentPath = currentPath
        self.client = client
        self.onGo = onGo
        _level = State(initialValue: LocationModel.initialLevel(for: currentPath))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            #if os(iOS)
            Text("位置")
                .font(.headline)
                .frame(maxWidth: .infinity)
                .padding(.top, 20)
                .padding(.bottom, 8)
            #endif
            levels
            listTitle
            list
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .task(id: level) { await folderLists.load(level) }
        // On macOS the panel stays up as the sidebar, so it follows the user:
        // after every move it shows the level that holds the new folder.
        .onChange(of: currentPath) { _, path in
            level = LocationModel.initialLevel(for: path)
        }
    }

    // MARK: - Levels

    private var ancestors: [LocationModel.Level] {
        LocationModel.ancestors(of: currentPath)
    }

    private var levels: some View {
        VStack(spacing: 0) {
            ForEach(Array(ancestors.enumerated()), id: \.element.path) { index, item in
                levelRow(item, isFirst: index == 0, isLast: index == ancestors.count - 1)
            }
        }
        .padding(.horizontal, 16)
    }

    private func levelRow(_ item: LocationModel.Level, isFirst: Bool, isLast: Bool) -> some View {
        let isSelected = item.path == level
        return HStack(spacing: 4) {
            Button { level = item.path } label: {
                HStack(spacing: 10) {
                    rail(isFirst: isFirst, isLast: isLast, isSelected: isSelected)
                    Text(item.name)
                        .font(isSelected ? .headline : .body)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                        .padding(.vertical, 9)
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("列出\(item.name)里的文件夹")
            .accessibilityAddTraits(isSelected ? .isSelected : [])
            .accessibilityIdentifier("location-level:\(item.path)")

            Button("进入") { onGo(item.path, true) }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .controlSize(.small)
                .accessibilityLabel("进入\(item.name)")
                .accessibilityIdentifier("location-enter:\(item.path)")
        }
        // As tall as the name, no more. The rail is drawn with rectangles,
        // which take any height offered, and the panel offers the levels
        // whatever the list below leaves: with two levels on a half-height
        // sheet each row stretched to over twice its size.
        .fixedSize(horizontal: false, vertical: true)
        .padding(.leading, 12)
        .padding(.trailing, 6)
        .background {
            if isSelected {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(.background.secondary)
            }
        }
    }

    /// The line the levels hang on, and the dot marking the selected one.
    private func rail(isFirst: Bool, isLast: Bool, isSelected: Bool) -> some View {
        ZStack {
            VStack(spacing: 0) {
                Rectangle()
                    .fill(isFirst ? Color.clear : Color.secondary.opacity(0.4))
                    .frame(width: 2)
                Rectangle()
                    .fill(isLast ? Color.clear : Color.secondary.opacity(0.4))
                    .frame(width: 2)
            }
            Circle()
                .fill(isSelected ? Color.accentColor : Color.clear)
                .strokeBorder(isSelected ? Color.accentColor : Color.secondary, lineWidth: 2)
                .frame(width: 10, height: 10)
        }
        .frame(width: 16)
        .accessibilityHidden(true)
    }

    // MARK: - One level's subfolders

    private var listing: FolderListing? { folderLists.listing(for: level) }

    private var listTitle: some View {
        Group {
            if let listing {
                Text("\(LocationModel.name(of: level)) · \(CountText.folders(listing.folders.count))")
            } else {
                Text(LocationModel.name(of: level))
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
        .monospacedDigit()
        .padding(.horizontal, 32)
        .padding(.top, 14)
        .padding(.bottom, 6)
        .accessibilityIdentifier("location-list-title")
    }

    @ViewBuilder
    private var list: some View {
        if let listing {
            let marked = LocationModel.markedChild(in: level, current: currentPath)
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(listing.folders.enumerated()), id: \.element.path) { index, folder in
                            row(folder, isMarked: folder.path == marked, isFirst: index == 0)
                                .id(folder.path)
                        }
                    }
                    .background(.background.secondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .padding(.horizontal, 16)
                    .padding(.bottom, 16)
                }
                .accessibilityIdentifier("location-list")
                // Opens on where the user is: a level can hold hundreds of
                // folders, and the current one is the one they want next to.
                // The marked row too: on the desktop the panel stays up while
                // Back moves the current folder to a sibling far down the list.
                .task(id: "\(level)|\(listing.folders.count)|\(marked ?? "")") {
                    guard let marked else { return }
                    proxy.scrollTo(marked, anchor: .center)
                }
            }
        } else if let error = folderLists.error(for: level) {
            VStack(spacing: 8) {
                Text(error.localizedDescription)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                Button("重试") {
                    Task { await folderLists.load(level, refresh: true) }
                }
            }
            .frame(maxWidth: .infinity)
            .padding(24)
        } else {
            ProgressView()
                .frame(maxWidth: .infinity)
                .padding(24)
        }
    }

    private func row(_ folder: FolderNode, isMarked: Bool, isFirst: Bool) -> some View {
        Button {
            onGo(folder.path, (folder.counts?.albums ?? 0) > 0)
        } label: {
            HStack(spacing: 12) {
                KFImage(client.wallImageURL(for: .folder(folder)))
                    .setProcessor(DownsamplingImageProcessor(
                        size: CGSize(width: 44 * displayScale, height: 44 * displayScale)
                    ))
                    .placeholder { Rectangle().fill(.quaternary) }
                    .resizable()
                    .scaledToFill()
                    .frame(width: 44, height: 44)
                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))

                VStack(alignment: .leading, spacing: 1) {
                    Text(folder.name)
                        .font(isMarked ? .body.weight(.semibold) : .body)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    if let detail = folder.counts.flatMap(CountText.row) {
                        Text(detail)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .monospacedDigit()
                    }
                }
                Spacer(minLength: 0)
                Image(systemName: isMarked ? "checkmark" : "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(isMarked ? Color.accentColor : Color.secondary)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(isMarked ? Color.accentColor.opacity(0.12) : Color.clear)
            .overlay(alignment: .top) {
                if !isFirst { Divider().padding(.leading, 70) }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isMarked ? .isSelected : [])
        .accessibilityIdentifier("location-row:\(folder.path)")
    }
}
