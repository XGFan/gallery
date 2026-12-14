# App 用 mpv 播放视频，不再用 AVPlayer

2026-12-14。只涉及 GalleryApp；Web 不变。

线上图库 6476 个视频里，约 1060 个 AVPlayer 放不了：

| 内容 | 数量 |
|---|---|
| HEVC 标 hev1（Apple 只认 hvc1） | 321 |
| Xvid / DivX（MPEG-4 Part 2），大多装在 AVI 里 | 583 |
| VP9 / AV1 的 WebM，85 个 4K | 132 |
| FLV、TS、AVI 里的 H.264，或音频是 PCM / MP3 | 28 |
| WMV | 2 |

## 决定

播放器换成 [MPVKit](https://github.com/mpvkit/MPVKit)（libmpv + FFmpeg，LGPL-3.0），所有视频都走它，
包括 AVPlayer 本来能放的那 84%。解码优先 VideoToolbox：H.264、HEVC 和芯片支持的 AV1 照样硬解；其余由
FFmpeg 软解。画面经 MoltenVK 画进 `CAMetalLayer`。实现见 `MPVEngine.swift`，播放器界面与手势不变。

真机（iPhone 18 Pro Max）实测 175 次播放：0 失败、0 丢帧。hev1、FLV、TS 硬解；Xvid、VP9 1080p、WMV 软解；
AV1 4K 硬解。

## 没选的

- **AVPlayer 能放的仍走 AVPlayer，其余走 mpv**：hev1 和普通 mp4 扩展名一样，客户端分不出来，得后端先探测编码；
  两套播放器还要各自维护状态。一路 mpv，H.264 / HEVC 一样硬解，省下这些。
- **后端转码成通用格式**：Web 也能受益，但要存副本（约 75–85 GB）、要转码机器。Rock 5B 的 RK3588
  硬转码够快（4K VP9 → 1080p H.264 约 11 倍速），以后 Web 也要支持时再走这条路。
- **KSPlayer**：免费的 GPL 版核心是二进制，没有 iOS 真机架构，上真机得买 LGPL 版。
- **VLCKit**：只有 Objective-C 接口，接进现有播放器最笨重。

## 后果

- App 包从 3.6 MB 涨到 36 MB（27 个 FFmpeg / mpv 动态框架）。
- iOS 模拟器测不了 AV1 和 4K VP9：MoltenVK 在模拟器的 Metal 驱动上上传软解大画面时崩溃（`MTLSimDevice`
  分配 buffer 时 `_xpc_api_misuse`）。E2E 夹具因此只放 640×360 的各格式小样，这两类在真机上验。
- 退到后台只暂停，不再往 GPU 提交画面；回到前台原地 seek 一次重画当前帧，原来在播就接着播。MPVKit 示例
  的做法是后台关掉视频轨（`vid=no`），但没有音轨的视频会因此无轨可播、直接走到结尾，E2E 测出后弃用。
- Web 仍然放不了上面那些格式。
