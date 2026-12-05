import Foundation
import Observation

/// `/api/folders` answers, one per folder, shared across the app.
///
/// Two places ask the same question about a folder. The folder screen needs to
/// know whether it has subfolders (which decides whether it has an album wall
/// at all) and its counts; the location panel lists a level's subfolders. One
/// cache keeps the two from disagreeing about the same folder, and keeps the
/// panel from refetching a level the screen already holds.
///
/// It replaces the whole-library tree the app used to load once at launch:
/// that tree was never refreshed, so a library rescanned under a running app
/// left the screens and the panel answering from a stale shape.
@Observable
@MainActor
final class FolderListStore {
    enum State: Sendable {
        case loading
        case loaded(FolderListing)
        case failed(GalleryError)
    }

    private(set) var states: [String: State] = [:]
    private var inFlight: [String: Task<Void, Never>] = [:]
    private let client: GalleryClient

    init(client: GalleryClient) {
        self.client = client
    }

    func listing(for path: String) -> FolderListing? {
        if case .loaded(let listing) = states[path] { return listing }
        return nil
    }

    /// Nil while unknown: not asked yet, still loading, or failed. A screen
    /// must not decide it is a leaf on that — it would lose its album wall over
    /// a slow request.
    func hasSubfolders(_ path: String) -> Bool? {
        listing(for: path).map { !$0.folders.isEmpty }
    }

    func error(for path: String) -> GalleryError? {
        if case .failed(let error) = states[path] { return error }
        return nil
    }

    /// Fetches `path` unless an answer is already held. `refresh` asks again
    /// even then, keeping the old answer in place until the new one lands.
    /// Concurrent requests for the same folder share one fetch.
    func load(_ path: String, refresh: Bool = false) async {
        if let running = inFlight[path] {
            await running.value
            return
        }
        if !refresh, listing(for: path) != nil { return }
        if listing(for: path) == nil { states[path] = .loading }
        // Owned by the store, not by the caller's task: SwiftUI cancels a
        // `.task` during view churn, and a cancelled fetch must not leave the
        // folder looking failed (see FolderStore).
        let task = Task {
            await self.fetch(path)
            // Cleared in the same main-actor turn that publishes the answer. A
            // screen reacting to that answer may ask again at once, and must
            // not find this finished fetch still marked running and take its
            // answer for the fresh one it asked for.
            self.inFlight[path] = nil
        }
        inFlight[path] = task
        await task.value
    }

    private func fetch(_ path: String) async {
        do {
            states[path] = .loaded(try await client.folders(path: path))
        } catch let galleryError as GalleryError {
            keepOrFail(path, galleryError)
        } catch is CancellationError {
            if listing(for: path) == nil { states[path] = nil }
        } catch let urlError as URLError where urlError.code == .cancelled {
            if listing(for: path) == nil { states[path] = nil }
        } catch {
            keepOrFail(path, .badResponse)
        }
    }

    /// A failed refresh keeps the answer already on screen.
    private func keepOrFail(_ path: String, _ error: GalleryError) {
        guard listing(for: path) == nil else { return }
        states[path] = .failed(error)
    }
}
