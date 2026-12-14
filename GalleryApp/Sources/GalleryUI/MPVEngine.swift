import Foundation
import Libmpv
import QuartzCore

/// The Metal layer mpv draws into. MoltenVK sets the drawable to 1×1 to force a
/// presentation through; ignoring that keeps the picture from flickering or
/// staying 1×1 (mpv PR 13651, the same workaround as MPVKit's demo).
final class MPVMetalLayer: CAMetalLayer {
    override var drawableSize: CGSize {
        get { super.drawableSize }
        set {
            if Int(newValue.width) > 1, Int(newValue.height) > 1 {
                super.drawableSize = newValue
            }
        }
    }
}

/// One libmpv instance playing one clip into its own Metal layer.
///
/// FFmpeg demuxes and decodes, so every container and codec the library holds
/// plays — AVPlayer refused hev1, Xvid, WebM, WMV, FLV and TS. H.264, HEVC and,
/// where the chip has it, AV1 still decode on VideoToolbox. See docs/adr/0012.
///
/// Every call into mpv happens on one serial queue, and only through its
/// asynchronous API, so the main thread never waits on mpv (a synchronous
/// property write waits for the core, with no upper bound) and the handle needs
/// no lock: it is only ever touched there.
final class MPVEngine: @unchecked Sendable {
    enum Event: Sendable {
        case time(Double)
        case duration(Double)
        case paused(Bool)
        case ended(Bool)
        case failed
    }

    let layer = MPVMetalLayer()

    /// Fixed at creation: delivered on the queue, so it must never change while
    /// the queue might be reading it.
    private let onEvent: @Sendable (Event) -> Void
    private let queue = DispatchQueue(label: "gallery.mpv", qos: .userInitiated)
    /// Only touched on `queue`.
    private var mpv: OpaquePointer?
    private var lastTime: Double = -1
    /// Set by `replay()` until its seek lands.
    private var playsAfterSeek = false
    /// Tags the reply to `loadfile`, whose failure is the clip's failure.
    private static let loadReply: UInt64 = 1

    init(onEvent: @escaping @Sendable (Event) -> Void) {
        self.onEvent = onEvent
        layer.framebufferOnly = true
        layer.backgroundColor = CGColor(gray: 0, alpha: 1)
    }

    func load(_ url: URL) {
        queue.async { [self] in open(url) }
    }

    func setPaused(_ paused: Bool) {
        queue.async { [self] in command(["set", "pause", paused ? "yes" : "no"]) }
    }

    /// Plays the clip again from the start. The unpause waits for the seek to
    /// land: one handled first, still at the end, would only be paused again
    /// by keep-open.
    func replay() {
        queue.async { [self] in
            playsAfterSeek = true
            command(["seek", "0", "absolute+exact"])
        }
    }

    /// Draws the current frame again, as after the app was in the background.
    /// Turning the video track off there instead (MPVKit's demo) ends a clip
    /// that has no sound: it has nothing left to play.
    func redraw() {
        queue.async { [self] in command(["seek", "0", "relative+exact"]) }
    }

    func seek(to seconds: Double, exact: Bool) {
        queue.async { [self] in
            command(["seek", String(format: "%.3f", seconds), exact ? "absolute+exact" : "absolute+keyframes"])
        }
    }

    /// Ends playback and frees mpv. Terminate waits for the decoder and render
    /// threads to stop; the closure holds the engine — and so the layer the
    /// render thread draws into, and the object the wakeup callback points at —
    /// until it has.
    func shutdown() {
        queue.async { [self] in
            guard let mpv else { return }
            self.mpv = nil
            mpv_set_wakeup_callback(mpv, nil, nil)
            mpv_terminate_destroy(mpv)
        }
    }

    // MARK: - On the queue

    private func open(_ url: URL) {
        guard let handle = mpv_create() else {
            onEvent(.failed)
            return
        }
        mpv_set_option_string(handle, "vo", "gpu-next")
        mpv_set_option_string(handle, "gpu-api", "vulkan")
        mpv_set_option_string(handle, "gpu-context", "moltenvk")
        #if targetEnvironment(simulator)
        // No VideoToolbox in the simulator.
        mpv_set_option_string(handle, "hwdec", "no")
        #else
        mpv_set_option_string(handle, "hwdec", "videotoolbox")
        #endif
        // Stop, paused, on the last frame instead of unloading: the strip can
        // still be dragged there, and play starts the clip over (`replay()`).
        mpv_set_option_string(handle, "keep-open", "yes")
        mpv_set_option_string(handle, "input-default-bindings", "no")
        mpv_set_option_string(handle, "input-vo-keyboard", "no")
        // mpv reads the layer's address out of this.
        var wid = layer
        mpv_set_option(handle, "wid", MPV_FORMAT_INT64, &wid)
        guard mpv_initialize(handle) >= 0 else {
            mpv_terminate_destroy(handle)
            onEvent(.failed)
            return
        }
        mpv_observe_property(handle, 0, "time-pos", MPV_FORMAT_DOUBLE)
        mpv_observe_property(handle, 0, "duration", MPV_FORMAT_DOUBLE)
        mpv_observe_property(handle, 0, "pause", MPV_FORMAT_FLAG)
        mpv_observe_property(handle, 0, "eof-reached", MPV_FORMAT_FLAG)
        mpv_set_wakeup_callback(handle, { context in
            guard let context else { return }
            Unmanaged<MPVEngine>.fromOpaque(context).takeUnretainedValue().drainEvents()
        }, Unmanaged.passUnretained(self).toOpaque())
        mpv = handle
        if command(["loadfile", url.absoluteString, "replace"], reply: Self.loadReply) < 0 {
            onEvent(.failed)
        }
    }

    @discardableResult
    private func command(_ args: [String], reply: UInt64 = 0) -> Int32 {
        guard let mpv else { return -1 }
        var cargs: [UnsafePointer<CChar>?] = args.map { UnsafePointer(strdup($0)) }
        cargs.append(nil)
        defer { cargs.forEach { free(UnsafeMutablePointer(mutating: $0)) } }
        return mpv_command_async(mpv, reply, &cargs)
    }

    /// The wakeup callback, on one of mpv's threads.
    private func drainEvents() {
        queue.async { [self] in
            while let mpv, let event = mpv_wait_event(mpv, 0)?.pointee, event.event_id != MPV_EVENT_NONE {
                handle(event)
            }
        }
    }

    private func handle(_ event: mpv_event) {
        switch event.event_id {
        case MPV_EVENT_PROPERTY_CHANGE:
            guard let property = event.data?.assumingMemoryBound(to: mpv_event_property.self).pointee,
                  let data = property.data else { return }
            switch String(cString: property.name) {
            case "time-pos":
                let time = data.assumingMemoryBound(to: Double.self).pointee
                // Four reports a second are enough for the strip; mpv reports
                // every frame.
                if abs(time - lastTime) >= 0.25 {
                    lastTime = time
                    onEvent(.time(time))
                }
            case "duration":
                onEvent(.duration(data.assumingMemoryBound(to: Double.self).pointee))
            case "pause":
                onEvent(.paused(data.assumingMemoryBound(to: Int32.self).pointee != 0))
            case "eof-reached":
                onEvent(.ended(data.assumingMemoryBound(to: Int32.self).pointee != 0))
            default:
                break
            }
        case MPV_EVENT_PLAYBACK_RESTART:
            // After a seek the next time report goes out however close it is.
            lastTime = -1
            if playsAfterSeek {
                playsAfterSeek = false
                command(["set", "pause", "no"])
            }
        case MPV_EVENT_COMMAND_REPLY:
            if event.reply_userdata == Self.loadReply, event.error < 0 {
                onEvent(.failed)
            }
        case MPV_EVENT_END_FILE:
            if let end = event.data?.assumingMemoryBound(to: mpv_event_end_file.self).pointee,
               end.reason == MPV_END_FILE_REASON_ERROR {
                onEvent(.failed)
            }
        default:
            break
        }
    }
}
