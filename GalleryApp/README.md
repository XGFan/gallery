# GalleryApp

Gallery 的 iOS / macOS 原生客户端。一套 SwiftUI 代码，两个平台。

设计决策见仓库根的 `GLOSSARY.md`（领域词汇表）与 `docs/adr/`。

## 工程是生成的

`GalleryApp.xcodeproj` **不入库**，由 [XcodeGen](https://github.com/yonaskolb/XcodeGen)
从 `project.yml` 生成。改工程配置请改 `project.yml`，不要在 Xcode 里改。

```shell
brew install xcodegen   # 如未安装
cd GalleryApp
xcodegen generate
```

## 构建与测试

`xcodebuild` 直接使用 `xcode-select` 选中的 `/Applications/Xcode.app`：

```shell
# macOS
xcodebuild -project GalleryApp.xcodeproj -scheme GalleryApp \
  -destination 'platform=macOS' -derivedDataPath .build build

# iOS 模拟器
xcodebuild -project GalleryApp.xcodeproj -scheme GalleryApp \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro Max' -derivedDataPath .build build

# 单元测试（纯逻辑，不联网）
xcodebuild test -project GalleryApp.xcodeproj -scheme GalleryApp \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro Max' -derivedDataPath .build \
  -only-testing:GalleryKitTests

# E2E（打本地夹具后端，见下）
../scripts/e2e-backend.sh          # 构建后端、生成夹具图库，监听 http://127.0.0.1:8099
xcodebuild test -project GalleryApp.xcodeproj -scheme GalleryApp \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro Max' -derivedDataPath .build \
  -only-testing:GalleryAppUITests/GalleryFlowUITests
../scripts/e2e-backend.sh stop
```

E2E 不打线上后端：线上内容天天在变，部署的也未必是当前分支的接口。用例断言的名字和数量
（10 个相册、101 张图、14 个视频）来自 `scripts/e2e-backend.sh` 生成的夹具，改一边要同步改另一边。
后端不在 8099 时用 `TEST_RUNNER_GALLERY_E2E_BASE_URL=http://…` 指过去。

### macOS 上的 UI 测试需要先授权

E2E target 同时支持 macOS，但 macOS 的 UI 测试要求**辅助功能授权**，会弹一次系统对话框。
在非交互环境下它会直接失败：

```
The test runner failed to initialize for UI testing.
(Underlying Error: Authentication canceled. System authentication is running.)
```

首次在 macOS 上跑 E2E 时需要人工确认那个弹窗（同样的权限也决定了 `screencapture`
能否截到窗口内容）。授权前，macOS 端只能验证到「编译通过 + 启动不崩溃 + API 请求成功」。

macOS 的 UI 测试是在**真实桌面**上合成鼠标事件：会把指针挪到目标上、要求 App 窗口在
当前 Space 里可见。跑的期间不要动鼠标、不要切 Space，否则 XCTest 的层级里会只剩
TouchBar、找不到任何窗口，用例以「元素不存在」失败。

因此 macOS 上的 E2E **默认整体 skip、不启动 App**，只在显式要求时才跑；由人（而不是
脚本或 AI 助手自行决定）确认后再触发：

```shell
TEST_RUNNER_GALLERY_MACOS_E2E=1 xcodebuild test -project GalleryApp.xcodeproj -scheme GalleryApp \
  -destination 'platform=macOS' -derivedDataPath .build -only-testing:GalleryAppUITests
```

日常回归用 iOS 模拟器跑，它的事件只送进模拟器，不占用宿主机的鼠标。测试里点击统一走
`press()`：macOS 上 `tap()` 合成的是触摸式事件，AppKit 窗口收不到，必须用 `click()`。

装进模拟器手动看：

```shell
SIM=$(xcrun simctl list devices available | grep -m1 "iPhone 18 Pro Max" | grep -oE '[0-9A-F-]{36}')
xcrun simctl boot $SIM
xcrun simctl install $SIM .build/Build/Products/Debug-iphonesimulator/GalleryApp.app
xcrun simctl launch $SIM com.gallery.app
xcrun simctl io $SIM screenshot shot.png
```

## 视频播放

视频由 [MPVKit](https://github.com/mpvkit/MPVKit)（libmpv + FFmpeg，LGPL）播放，不用 AVPlayer，
所以 hev1、Xvid AVI、WebM、FLV、TS、WMV 都能放，见 `docs/adr/0012`。代价是包体积从 3.6 MB 到 36 MB。

模拟器测不了 AV1 和 4K VP9：MoltenVK 会让模拟器的 Metal 驱动崩溃。E2E 夹具（`视频合集/fmt_*`）只覆盖
640×360 的各格式小样，这两类要在真机上看。

## 链接直达

`gallery://` 链接就是把 Web 地址的 `https://gallery.test4x.com` 换成 `gallery://`，路径和 `mode` 照旧：

- `gallery:///摄影/每日一图?mode=image`：打开文件夹的照片墙；`mode=album` 是相册墙；不写时同位置面板，有子文件夹开相册墙，没有就开照片。
- `gallery:///摄影/每日一图/2024/[2024-04-12] 京都岚山 [8P+1V]/arashiyama_v_01.mp4`：路径指向单个图片或视频时，打开它所在相册的照片，并直接进播放器停在这一项。

路径要先做百分号编码：

```shell
URL="gallery:///$(python3 -c 'import sys, urllib.parse; print(urllib.parse.quote(sys.argv[1]))' '摄影/每日一图')?mode=image"
xcrun simctl openurl booted "$URL"                                              # 模拟器
xcrun devicectl device process launch --device <UDID> --payload-url "$URL" com.gallery.app   # 真机
```

## 网络前提

客户端**没有登录流程、不存任何凭证**：后端挂在 tinyauth 之后，但对
`192.168.2.0/24`（家庭局域网）与 `10.126.126.0/24`（easytier）配了 IP bypass。
详见 `docs/adr/0004`。

不在这两个网段时会拿到 tinyauth 的登录页而非 JSON；客户端会把这种情况识别出来并提示
「请接入家庭局域网或 easytier」，而不是白屏。E2E 打本地后端，不受此限。

默认指向 `https://gallery.test4x.com`；要指向别处，改 `UserDefaults` 的
`gallery.baseURL`。

## 签名

- **模拟器**：不需要签名。
- **本机 macOS**：ad-hoc 签名（`CODE_SIGN_IDENTITY = "-"`），`project.yml` 里已配好。
- **真机**：**不走 Xcode 签名**，装到 iPhone 18 Pro Max。按 `ios-cert/README.md` 的配方，
  先出未签名的 Release 构建，再用 18 Pro Max 那组 Ad Hoc 分发证书
  （`ios-cert/18ProMax_W4PQ9UWW7X/`）重签。该证书 `get-task-allow=false`，装上去的包
  无法用 Xcode 调试——真机调试要另用免费 personal team 签一个 `.dev` bundle id 的版本。

## 目录

| 路径 | 内容 |
|---|---|
| `Sources/GalleryKit/` | 模型、网络、分页状态机。无 UI 依赖，可在 macOS 上全速调试 |
| `Sources/GalleryUI/` | 瀑布流墙、单元格、文件夹页、播放器 |
| `Sources/App/` | App 入口与根视图（iOS sheet / macOS sidebar 的分叉在这里） |
| `Resources/Assets.xcassets/` | App 图标，由 `web/public/gallery.png`（前端 favicon）缩放而来 |
| `Tests/GalleryKitTests/` | 纯逻辑单测 |
| `Tests/GalleryAppUITests/` | E2E，打本地夹具后端（`scripts/e2e-backend.sh`） |
