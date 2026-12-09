import AppKit
import CFNetwork
import Darwin
import WebKit

class DraggableWKWebView: WKWebView {
    override func mouseDown(with event: NSEvent) {
        let loc = convert(event.locationInWindow, from: nil)
        // 顶部 54pt 为工具栏拖拽区，避开左侧红黄绿交通灯 (x: 0..80) 和右侧按钮区 (x > bounds.width - 480)
        if loc.y >= bounds.height - 54 && loc.x > 80 && loc.x < bounds.width - 480 {
            window?.performDrag(with: event)
        } else {
            super.mouseDown(with: event)
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
    private let windowFrameSaveName = "MonitorMainWindow"
    private let windowZoomedDefaultsKey = "MonitorMainWindowZoomed"
    var window: NSWindow!
    var webView: WKWebView!
    var backendProcess: Process?
    let targetPort = 28800
    private var isTerminating = false
    private var backendLogHandle: FileHandle?
    private var restartTimestamps: [Date] = []
    private var loadGeneration: UInt64 = 0

    func applicationDidFinishLaunching(_ notification: Notification) {
        // 严控本地共享缓存上限，降低 WebKit 与底座物理内存占用
        URLCache.shared = URLCache(memoryCapacity: 4 * 1024 * 1024, diskCapacity: 16 * 1024 * 1024, diskPath: nil)
        setupMenu()
        startBackendProcess()
        createMainWindow()
        loadWebInterface()
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleLowPowerCacheTrimNotification),
            name: NSApplication.didHideNotification,
            object: nil
        )
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleLowPowerCacheTrimNotification),
            name: NSWindow.didMiniaturizeNotification,
            object: window
        )
    }

    @objc private func handleLowPowerCacheTrimNotification() {
        trimTransientCaches(completion: nil)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.name == "windowDragHandler", let event = NSApp.currentEvent {
            self.window.performDrag(with: event)
        } else if message.name == "windowZoomHandler" {
            self.window.performZoom(nil)
        }
    }

    func userContentController(
        _ userContentController: WKUserContentController,
        didReceive message: WKScriptMessage,
        replyHandler: @escaping (Any?, String?) -> Void
    ) {
        guard message.name == "nativeBridge",
              let body = message.body as? [String: Any],
              let action = body["action"] as? String else {
            replyHandler(nil, "无效的原生桥接调用参数")
            return
        }
        let payload = (body["payload"] as? [String: Any]) ?? [:]
        DispatchQueue.main.async { [weak self] in
            guard let self = self else {
                replyHandler(nil, "应用窗口已关闭")
                return
            }
            switch action {
            case "pickSavePath":
                self.handlePickSavePath(payload: payload, replyHandler: replyHandler)
            case "pickDirectory":
                self.handlePickDirectory(payload: payload, replyHandler: replyHandler)
            case "revealInFinder":
                self.handleRevealInFinder(payload: payload, replyHandler: replyHandler)
            case "setAppearance":
                self.handleSetAppearance(payload: payload, replyHandler: replyHandler)
            case "getMemoryStats":
                replyHandler(self.collectMemoryStats(), nil)
            case "trimMemory":
                self.trimTransientCaches {
                    replyHandler(self.collectMemoryStats(), nil)
                }
            case "retryBackend":
                self.retryBackendConnection()
                replyHandler(["ok": true], nil)
            case "openBackendLog":
                let logURL = URL(fileURLWithPath: self.backendLogPath())
                if FileManager.default.fileExists(atPath: logURL.path) {
                    NSWorkspace.shared.activateFileViewerSelecting([logURL])
                } else {
                    NSWorkspace.shared.open(logURL.deletingLastPathComponent())
                }
                replyHandler(["ok": true], nil)
            default:
                replyHandler(nil, "不支持的原生操作: \(action)")
            }
        }
    }

    private func sanitizeFileName(_ raw: String) -> String {
        let base = (raw.replacingOccurrences(of: "\\", with: "/") as NSString).lastPathComponent
        let forbidden = CharacterSet(charactersIn: "<>:\"/\\|?*").union(.controlCharacters)
        let cleaned = base.unicodeScalars.map { forbidden.contains($0) ? "_" : String($0) }.joined()
            .trimmingCharacters(in: CharacterSet(charactersIn: " ."))
        if cleaned.isEmpty || cleaned == "." || cleaned == ".." {
            return "download.bin"
        }
        return cleaned
    }

    private func resolveInitialDirectoryURL(_ raw: String?) -> URL? {
        let fm = FileManager.default
        if let rawPath = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !rawPath.isEmpty {
            let expanded = (rawPath as NSString).expandingTildeInPath
            var isDir: ObjCBool = false
            if fm.fileExists(atPath: expanded, isDirectory: &isDir), isDir.boolValue {
                return URL(fileURLWithPath: expanded, isDirectory: true)
            }
        }
        if let downloads = fm.urls(for: .downloadsDirectory, in: .userDomainMask).first {
            return downloads
        }
        return fm.homeDirectoryForCurrentUser
    }

    private func handlePickSavePath(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        guard let win = self.window else {
            replyHandler(nil, "主窗口尚未就绪")
            return
        }
        let suggested = sanitizeFileName((payload["suggestedName"] as? String) ?? "download")
        let initialDir = resolveInitialDirectoryURL(payload["initialDir"] as? String)

        let panel = NSSavePanel()
        panel.nameFieldStringValue = suggested
        panel.canCreateDirectories = true
        panel.isExtensionHidden = false
        panel.allowsOtherFileTypes = true
        panel.showsTagField = true
        if let dirURL = initialDir {
            panel.directoryURL = dirURL
        }

        NSApp.activate(ignoringOtherApps: true)
        win.makeKeyAndOrderFront(nil)
        panel.beginSheetModal(for: win) { response in
            if response == .OK, let url = panel.url {
                replyHandler(["cancelled": false, "path": url.path], nil)
            } else {
                replyHandler(["cancelled": true], nil)
            }
        }
    }

    private func handlePickDirectory(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        guard let win = self.window else {
            replyHandler(nil, "主窗口尚未就绪")
            return
        }
        let initialDir = resolveInitialDirectoryURL(payload["initialDir"] as? String)
        let promptText = (payload["prompt"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)

        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.allowsMultipleSelection = false
        panel.prompt = "选择"
        panel.message = (promptText?.isEmpty == false) ? promptText! : "选择默认保存目录"
        if let dirURL = initialDir {
            panel.directoryURL = dirURL
        }

        NSApp.activate(ignoringOtherApps: true)
        win.makeKeyAndOrderFront(nil)
        panel.beginSheetModal(for: win) { response in
            if response == .OK, let url = panel.url {
                replyHandler(["cancelled": false, "path": url.path], nil)
            } else {
                replyHandler(["cancelled": true], nil)
            }
        }
    }

    private func handleRevealInFinder(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        guard let rawPath = (payload["path"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
              !rawPath.isEmpty else {
            replyHandler(nil, "目标路径不能为空")
            return
        }
        let expanded = (rawPath as NSString).expandingTildeInPath
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: expanded, isDirectory: &isDir) else {
            replyHandler(nil, "目标路径不存在: \(expanded)")
            return
        }
        let targetURL = URL(fileURLWithPath: expanded, isDirectory: isDir.boolValue)
        if isDir.boolValue {
            NSWorkspace.shared.open(targetURL)
        } else {
            NSWorkspace.shared.activateFileViewerSelecting([targetURL])
        }
        replyHandler(["ok": true], nil)
    }

    private func readProcessFootprintBytes(pid: pid_t) -> UInt64 {
        guard pid > 0 else { return 0 }
        if pid == getpid() {
            var info = task_vm_info_data_t()
            var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.stride / MemoryLayout<integer_t>.stride)
            let kerr = withUnsafeMutablePointer(to: &info) { ptr in
                ptr.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                    task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
                }
            }
            if kerr == KERN_SUCCESS {
                return UInt64(info.phys_footprint)
            }
        }
        var r4 = rusage_info_v4()
        let rc = withUnsafeMutablePointer(to: &r4) { ptr in
            ptr.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) { p in
                proc_pid_rusage(pid, RUSAGE_INFO_V4, p)
            }
        }
        if rc == 0 {
            return r4.ri_phys_footprint
        }
        return 0
    }

    private func collectMemoryStats() -> [String: Any] {
        let shellBytes = readProcessFootprintBytes(pid: getpid())
        var coreBytes: UInt64 = 0
        if let proc = backendProcess, proc.isRunning {
            coreBytes = readProcessFootprintBytes(pid: proc.processIdentifier)
        }
        return [
            "platform": "macos",
            "shellBytes": shellBytes,
            "coreBytes": coreBytes,
            "totalBytes": shellBytes + coreBytes
        ]
    }

    private func trimTransientCaches(completion: (() -> Void)?) {
        URLCache.shared.removeAllCachedResponses()
        WKWebsiteDataStore.default().removeData(
            ofTypes: [WKWebsiteDataTypeMemoryCache, WKWebsiteDataTypeFetchCache],
            modifiedSince: Date.distantPast
        ) {
            completion?()
        }
    }

    private func handleSetAppearance(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        let mode = (payload["mode"] as? String)?.lowercased() ?? "system"
        switch mode {
        case "light":
            window?.appearance = NSAppearance(named: .aqua)
        case "dark":
            window?.appearance = NSAppearance(named: .darkAqua)
        default:
            window?.appearance = nil
        }
        replyHandler(["ok": true], nil)
    }

    private func setupMenu() {
        let mainMenu = NSMenu()
        let appMenuItem = NSMenuItem()
        mainMenu.addItem(appMenuItem)

        let appMenu = NSMenu()
        appMenuItem.submenu = appMenu

        let appName = ProcessInfo.processInfo.processName
        appMenu.addItem(withTitle: "关于 \(appName)", action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "隐藏 \(appName)", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        let hideOthers = NSMenuItem(title: "隐藏其他", action: #selector(NSApplication.hideOtherApplications(_:)), keyEquivalent: "h")
        hideOthers.keyEquivalentModifierMask = [.command, .option]
        appMenu.addItem(hideOthers)
        appMenu.addItem(withTitle: "显示全部", action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "退出 \(appName)", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")

        // 编辑菜单 (极其核心：macOS 系统的 Cmd+V 粘贴、Cmd+C 复制、Cmd+X、Cmd+A 全选必须在此注册进入响应者链)
        let editMenuItem = NSMenuItem()
        mainMenu.addItem(editMenuItem)
        let editMenu = NSMenu(title: "编辑")
        editMenuItem.submenu = editMenu

        editMenu.addItem(withTitle: "撤销", action: #selector(UndoManager.undo), keyEquivalent: "z")
        let redoItem = NSMenuItem(title: "重做", action: #selector(UndoManager.redo), keyEquivalent: "Z")
        redoItem.keyEquivalentModifierMask = [.command, .shift]
        editMenu.addItem(redoItem)
        editMenu.addItem(NSMenuItem.separator())
        editMenu.addItem(withTitle: "剪切", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        editMenu.addItem(withTitle: "复制", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        editMenu.addItem(withTitle: "粘贴", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        editMenu.addItem(withTitle: "全选", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")

        // 窗口菜单
        let windowMenuItem = NSMenuItem()
        mainMenu.addItem(windowMenuItem)
        let windowMenu = NSMenu(title: "窗口")
        windowMenuItem.submenu = windowMenu
        windowMenu.addItem(withTitle: "最小化", action: #selector(NSWindow.miniaturize(_:)), keyEquivalent: "m")
        windowMenu.addItem(withTitle: "缩放", action: #selector(NSWindow.performZoom(_:)), keyEquivalent: "")
        windowMenu.addItem(NSMenuItem.separator())
        windowMenu.addItem(withTitle: "重新加载页面", action: #selector(reloadWebView), keyEquivalent: "r")

        NSApplication.shared.mainMenu = mainMenu
    }

    @objc private func reloadWebView() {
        if webView?.url?.scheme == "http" {
            webView?.reload()
        } else {
            retryBackendConnection()
        }
    }

    private func backendAppDir() -> URL {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        return appSupport.appendingPathComponent("MultiServerMonitor")
    }

    private func backendLogPath() -> String {
        return backendAppDir().appendingPathComponent("monitor-core.log").path
    }

    private func retryBackendConnection() {
        restartTimestamps.removeAll()
        if backendProcess?.isRunning != true {
            startBackendProcess()
        }
        loadWebInterface(forceShowLoading: true)
    }

    private func prepareCoreExecutable(appDir: URL) -> String? {
        let bundle = Bundle.main
        var bundleCorePath = bundle.bundlePath + "/Contents/MacOS/monitor-core"
        if !FileManager.default.fileExists(atPath: bundleCorePath) {
            let cwd = FileManager.default.currentDirectoryPath
            bundleCorePath = cwd + "/backend/monitor-server"
        }

        let fm = FileManager.default
        let binDir = appDir.appendingPathComponent("bin")
        try? fm.createDirectory(at: binDir, withIntermediateDirectories: true)

        let runtimeCoreURL = binDir.appendingPathComponent("monitor-core")
        let pendingNewURL = binDir.appendingPathComponent("monitor-core.new")
        let seedMarkerURL = binDir.appendingPathComponent(".bundle-seed")

        // 1. 若存在自更新落盘的新二进制，优先完成原子替换
        if fm.fileExists(atPath: pendingNewURL.path) {
            let backupURL = binDir.appendingPathComponent("monitor-core.bak")
            try? fm.removeItem(at: backupURL)
            if fm.fileExists(atPath: runtimeCoreURL.path) {
                try? fm.moveItem(at: runtimeCoreURL, to: backupURL)
            }
            do {
                try fm.moveItem(at: pendingNewURL, to: runtimeCoreURL)
                try? fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: runtimeCoreURL.path)
                try? fm.removeItem(at: backupURL)
                NSLog("已完成 monitor-core 热更新原子替换")
            } catch {
                NSLog("热更新替换失败，尝试回滚旧版: %@", error.localizedDescription)
                if fm.fileExists(atPath: backupURL.path) {
                    try? fm.moveItem(at: backupURL, to: runtimeCoreURL)
                }
            }
        }

        // 2. 对比 Bundle 内嵌核心是否更新或尚未初始化，必要时同步种子文件
        if fm.fileExists(atPath: bundleCorePath) {
            let attrs = try? fm.attributesOfItem(atPath: bundleCorePath)
            let size = (attrs?[.size] as? NSNumber)?.uint64Value ?? 0
            let mtime = (attrs?[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0
            let seedSignature = "\(size)-\(Int(mtime))"
            let savedSignature = (try? String(contentsOf: seedMarkerURL, encoding: .utf8)) ?? ""

            if !fm.fileExists(atPath: runtimeCoreURL.path) || seedSignature != savedSignature {
                let tmpCopy = binDir.appendingPathComponent("monitor-core.seed.tmp")
                try? fm.removeItem(at: tmpCopy)
                do {
                    try fm.copyItem(atPath: bundleCorePath, toPath: tmpCopy.path)
                    try? fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: tmpCopy.path)
                    try? fm.removeItem(at: runtimeCoreURL)
                    try fm.moveItem(at: tmpCopy, to: runtimeCoreURL)
                    try? seedSignature.write(to: seedMarkerURL, atomically: true, encoding: .utf8)
                    NSLog("已同步 Bundle monitor-core 种子至运行目录")
                } catch {
                    NSLog("同步 monitor-core 种子失败: %@", error.localizedDescription)
                    if !fm.fileExists(atPath: runtimeCoreURL.path) {
                        return bundleCorePath
                    }
                }
            }
        }

        guard fm.fileExists(atPath: runtimeCoreURL.path) else {
            return nil
        }
        return runtimeCoreURL.path
    }

    private func startBackendProcess() {
        // 确保配置持久化路径在 ~/Library/Application Support/MultiServerMonitor
        let appDir = backendAppDir()
        try? FileManager.default.createDirectory(at: appDir, withIntermediateDirectories: true)

        guard let executablePath = prepareCoreExecutable(appDir: appDir) else {
            NSLog("未找到可执行的 monitor-core")
            return
        }

        let configPath = appDir.appendingPathComponent("servers.json").path
        let staticPath = Bundle.main.resourcePath ?? ""

        let process = Process()
        process.executableURL = URL(fileURLWithPath: executablePath)
        process.arguments = [
            "-mode=standalone",
            "-port=\(targetPort)",
            "-config=\(configPath)",
            "-data-dir=\(appDir.path)",
            "-static=\(staticPath)"
        ]

        // 继承 macOS 系统代理设置，确保 GUI App 启动的 Go 子进程能够直连 GitHub Releases 热更新
        var env = ProcessInfo.processInfo.environment
        if let proxySettings = CFNetworkCopySystemProxySettings()?.takeRetainedValue() as? [String: Any] {
            if let httpEnable = proxySettings[kCFNetworkProxiesHTTPEnable as String] as? Int, httpEnable == 1,
               let host = proxySettings[kCFNetworkProxiesHTTPProxy as String] as? String,
               let port = proxySettings[kCFNetworkProxiesHTTPPort as String] as? Int,
               env["HTTP_PROXY"] == nil && env["http_proxy"] == nil {
                env["HTTP_PROXY"] = "http://\(host):\(port)"
            }
            if let httpsEnable = proxySettings[kCFNetworkProxiesHTTPSEnable as String] as? Int, httpsEnable == 1,
               let host = proxySettings[kCFNetworkProxiesHTTPSProxy as String] as? String,
               let port = proxySettings[kCFNetworkProxiesHTTPSPort as String] as? Int,
               env["HTTPS_PROXY"] == nil && env["https_proxy"] == nil {
                env["HTTPS_PROXY"] = "http://\(host):\(port)"
            }
            if let socksEnable = proxySettings[kCFNetworkProxiesSOCKSEnable as String] as? Int, socksEnable == 1,
               let host = proxySettings[kCFNetworkProxiesSOCKSProxy as String] as? String,
               let port = proxySettings[kCFNetworkProxiesSOCKSPort as String] as? Int,
               env["ALL_PROXY"] == nil && env["all_proxy"] == nil {
                env["ALL_PROXY"] = "socks5://\(host):\(port)"
            }
            if env["NO_PROXY"] == nil && env["no_proxy"] == nil {
                env["NO_PROXY"] = "127.0.0.1,localhost,::1"
            }
        }
        process.environment = env

        // 将后端输出重定向到日志文件，替代无人读取的 Pipe 阻塞并保留异常退出排查依据
        let logPath = backendLogPath()
        if let attrs = try? FileManager.default.attributesOfItem(atPath: logPath),
           let fileSize = attrs[.size] as? NSNumber,
           fileSize.uint64Value > 5 * 1024 * 1024 {
            try? Data().write(to: URL(fileURLWithPath: logPath))
        }
        if !FileManager.default.fileExists(atPath: logPath) {
            FileManager.default.createFile(atPath: logPath, contents: nil)
        }
        if let logHandle = FileHandle(forWritingAtPath: logPath) {
            logHandle.seekToEndOfFile()
            try? backendLogHandle?.close()
            backendLogHandle = logHandle
            process.standardOutput = logHandle
            process.standardError = logHandle
        } else {
            process.standardOutput = FileHandle.nullDevice
            process.standardError = FileHandle.nullDevice
        }

        process.terminationHandler = { [weak self] proc in
            DispatchQueue.main.async {
                guard let self = self else { return }
                if self.backendProcess === proc {
                    self.backendProcess = nil
                }
                guard !self.isTerminating else { return }

                // 退出码 42：核心引擎热更新主动请求重启，不计入崩溃限流并立即无感拉起新版
                if proc.terminationStatus == 42 {
                    NSLog("检测到核心热更新重启信号 (exit 42)，正在拉起新版本 monitor-core...")
                    self.startBackendProcess()
                    self.waitForHealthAndReload()
                    return
                }

                NSLog("后台 Go 服务异常退出 (status: %d, reason: %d)，准备自动拉起", proc.terminationStatus, proc.terminationReason.rawValue)
                let now = Date()
                self.restartTimestamps = self.restartTimestamps.filter { now.timeIntervalSince($0) < 60 }
                guard self.restartTimestamps.count < 5 else {
                    NSLog("60 秒内重启次数已达上限 (5次)，暂停自动重启以避免循环崩溃")
                    self.showBackendErrorPage(reason: "本地核心服务 (monitor-core) 连续启动失败，已暂停自动重启。")
                    return
                }
                self.restartTimestamps.append(now)
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.0) { [weak self] in
                    guard let self = self, !self.isTerminating, self.backendProcess == nil else { return }
                    self.startBackendProcess()
                }
            }
        }

        do {
            try process.run()
            self.backendProcess = process
            NSLog("后端核心服务已启动 (PID: %d, Port: %d)", process.processIdentifier, targetPort)
        } catch {
            NSLog("启动后端服务失败: %@", error.localizedDescription)
        }
    }

    private func waitForHealthAndReload() {
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self = self else { return }
            for _ in 0..<40 {
                if let data = try? Data(contentsOf: URL(string: "http://127.0.0.1:\(self.targetPort)/api/health")!),
                   let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   (json["status"] as? String) == "ok" {
                    DispatchQueue.main.async {
                        if self.webView?.url?.scheme == "http" {
                            self.webView?.reload()
                        } else if let targetURL = URL(string: "http://127.0.0.1:\(self.targetPort)") {
                            self.webView?.load(URLRequest(url: targetURL))
                        }
                    }
                    return
                }
                Thread.sleep(forTimeInterval: 0.1)
            }
        }
    }

    private func createMainWindow() {
        let rect = NSRect(x: 0, y: 0, width: 1240, height: 800)
        let styleMask: NSWindow.StyleMask = [
            .titled,
            .closable,
            .miniaturizable,
            .resizable,
            .fullSizeContentView
        ]

        window = NSWindow(contentRect: rect, styleMask: styleMask, backing: .buffered, defer: false)
        window.title = "Multi-Server Monitor"
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.backgroundColor = NSColor(name: nil) { appearance in
            appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
                ? NSColor(calibratedRed: 0.06, green: 0.07, blue: 0.09, alpha: 1.0)
                : NSColor(calibratedRed: 0.96, green: 0.97, blue: 0.98, alpha: 1.0)
        }
        window.isMovableByWindowBackground = true // 开启鼠标按住背景/工具栏直接拖拽窗口
        window.minSize = NSSize(width: 980, height: 640)
        window.delegate = self
        let shouldRestoreZoom = UserDefaults.standard.bool(forKey: windowZoomedDefaultsKey)
        isRestoringWindowState = true
        if !window.setFrameUsingName(windowFrameSaveName) {
            window.center()
        } else {
            let visible = NSScreen.screens.contains { $0.visibleFrame.intersects(window.frame) }
            if !visible {
                window.center()
            }
        }
        window.setFrameAutosaveName(windowFrameSaveName)

        // 配置精致的现代 WKWebView 与原生交互桥梁
        let config = WKWebViewConfiguration()
        config.preferences.setValue(true, forKey: "allowFileAccessFromFileURLs")
        let contentController = WKUserContentController()
        contentController.add(self, name: "windowDragHandler")
        contentController.add(self, name: "windowZoomHandler")
        contentController.addScriptMessageHandler(self, contentWorld: .page, name: "nativeBridge")
        let bridgeScriptSource = """
        window.__MONITOR_DESKTOP__ = {
          platform: 'macos',
          hasNativeDialog: true,
          pickSavePath: function(opts) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'pickSavePath',
              payload: opts || {}
            });
          },
          pickDirectory: function(opts) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'pickDirectory',
              payload: opts || {}
            });
          },
          revealInFinder: function(path) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'revealInFinder',
              payload: { path: path || '' }
            });
          },
          setAppearance: function(mode) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'setAppearance',
              payload: { mode: mode || 'system' }
            });
          },
          getMemoryStats: function() {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'getMemoryStats',
              payload: {}
            });
          },
          trimMemory: function() {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'trimMemory',
              payload: {}
            });
          }
        };
        if (document.documentElement) {
          document.documentElement.dataset.platform = 'macos';
        }
        """
        contentController.addUserScript(WKUserScript(
            source: bridgeScriptSource,
            injectionTime: .atDocumentStart,
            forMainFrameOnly: true
        ))
        config.userContentController = contentController
        
        webView = DraggableWKWebView(frame: window.contentView!.bounds, configuration: config)
        webView.autoresizingMask = [.width, .height]
        webView.navigationDelegate = self
        webView.setValue(false, forKey: "drawsBackground") // 允许与原生毛玻璃/窗口色无缝融合

        window.contentView?.addSubview(webView)
        window.makeKeyAndOrderFront(nil)
        if shouldRestoreZoom && !window.isZoomed {
            DispatchQueue.main.async { [weak self] in
                guard let self = self, let win = self.window else { return }
                if !win.isZoomed {
                    win.zoom(nil)
                }
                self.isRestoringWindowState = false
                self.persistMainWindowState()
            }
        } else {
            isRestoringWindowState = false
        }
        NSApplication.shared.activate(ignoringOtherApps: true)
    }

    private func loadWebInterface(forceShowLoading: Bool = false) {
        loadGeneration &+= 1
        let currentGen = loadGeneration
        let url = URL(string: "http://127.0.0.1:\(targetPort)")!
        if forceShowLoading || webView?.url?.scheme != "http" {
            showLoadingPage()
        }

        // 轮询探活检测后端是否就绪后加载
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self = self else { return }
            var ready = false
            for _ in 0..<40 {
                if let data = try? Data(contentsOf: URL(string: "http://127.0.0.1:\(self.targetPort)/api/health")!),
                   let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   (json["status"] as? String) == "ok" {
                    ready = true
                    break
                }
                Thread.sleep(forTimeInterval: 0.1)
            }

            DispatchQueue.main.async {
                guard self.loadGeneration == currentGen else { return }
                if ready {
                    self.webView.load(URLRequest(url: url))
                } else {
                    self.showBackendErrorPage(reason: "等待本地核心服务就绪超时 (127.0.0.1:\(self.targetPort))，请检查启动日志或点击重试。")
                }
            }
        }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        handleWebLoadFailure(error)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        handleWebLoadFailure(error)
    }

    private func handleWebLoadFailure(_ error: Error) {
        let nsErr = error as NSError
        if nsErr.domain == NSURLErrorDomain && nsErr.code == NSURLErrorCancelled {
            return
        }
        showBackendErrorPage(reason: "页面加载失败: \(error.localizedDescription)")
    }

    private func showLoadingPage() {
        let html = """
        <!DOCTYPE html>
        <html lang="zh-CN">
        <head>
        <meta charset="utf-8" />
        <style>
          :root { color-scheme: light dark; }
          body {
            margin: 0; height: 100vh; display: flex; align-items: center; justify-content: center;
            font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", sans-serif;
            background: #0f1117; color: #e2e8f0; user-select: none; -webkit-app-region: drag;
          }
          @media (prefers-color-scheme: light) {
            body { background: #f5f7fa; color: #1e293b; }
          }
          .wrap { text-align: center; }
          .spinner {
            width: 28px; height: 28px; margin: 0 auto 14px; border-radius: 50%;
            border: 2.5px solid rgba(59, 130, 246, 0.25); border-top-color: #3b82f6;
            animation: spin 0.85s linear infinite;
          }
          .title { font-size: 14px; opacity: 0.82; }
          @keyframes spin { to { transform: rotate(360deg); } }
        </style>
        </head>
        <body>
          <div class="wrap">
            <div class="spinner"></div>
            <div class="title">正在启动本地监控核心服务...</div>
          </div>
        </body>
        </html>
        """
        webView?.loadHTMLString(html, baseURL: nil)
    }

    private func showBackendErrorPage(reason: String) {
        let logPath = backendLogPath()
        var tailText = "暂无日志输出"
        if let raw = try? String(contentsOfFile: logPath, encoding: .utf8) {
            let lines = raw.split(separator: "\n", omittingEmptySubsequences: false)
            tailText = lines.suffix(12).joined(separator: "\n")
        }
        let safeReason = escapeHTML(reason)
        let safeTail = escapeHTML(tailText)
        let html = """
        <!DOCTYPE html>
        <html lang="zh-CN">
        <head>
        <meta charset="utf-8" />
        <style>
          :root { color-scheme: light dark; }
          body {
            margin: 0; height: 100vh; display: flex; align-items: center; justify-content: center;
            font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", sans-serif;
            background: #0f1117; color: #e2e8f0;
          }
          @media (prefers-color-scheme: light) {
            body { background: #f5f7fa; color: #0f172a; }
            .card { background: #ffffff !important; border-color: #e2e8f0 !important; }
            .log { background: #f8fafc !important; color: #334155 !important; border-color: #e2e8f0 !important; }
            .btn-sec { background: #f1f5f9 !important; color: #0f172a !important; border-color: #cbd5e1 !important; }
          }
          .card {
            width: min(620px, 86vw); padding: 26px 28px; border-radius: 14px;
            background: #161b22; border: 1px solid #2b3340; box-shadow: 0 20px 50px rgba(0,0,0,0.28);
          }
          h2 { margin: 0 0 10px; font-size: 18px; color: #f87171; }
          .desc { margin: 0 0 16px; font-size: 13.5px; line-height: 1.55; opacity: 0.9; }
          .log {
            margin: 0 0 18px; padding: 12px 14px; border-radius: 8px;
            background: #0d1117; border: 1px solid #262e3a; color: #94a3b8;
            font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px;
            line-height: 1.5; max-height: 190px; overflow: auto; white-space: pre-wrap; word-break: break-all;
          }
          .actions { display: flex; gap: 10px; }
          button {
            border: 0; border-radius: 8px; padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 500;
          }
          .btn-pri { background: #2563eb; color: #fff; }
          .btn-sec { background: #21262d; color: #cbd5e1; border: 1px solid #30363d; }
        </style>
        </head>
        <body>
          <div class="card">
            <h2>本地服务未能正常启动</h2>
            <p class="desc">\(safeReason)</p>
            <pre class="log">\(safeTail)</pre>
            <div class="actions">
              <button class="btn-pri" onclick="callBridge('retryBackend')">重试启动并连接</button>
              <button class="btn-sec" onclick="callBridge('openBackendLog')">在访达中查看日志</button>
            </div>
          </div>
          <script>
            function callBridge(action) {
              if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.nativeBridge) {
                window.webkit.messageHandlers.nativeBridge.postMessage({ action: action, payload: {} });
              }
            }
          </script>
        </body>
        </html>
        """
        webView?.loadHTMLString(html, baseURL: nil)
    }

    private func escapeHTML(_ text: String) -> String {
        return text
            .replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
            .replacingOccurrences(of: "\"", with: "&quot;")
    }

    private var isRestoringWindowState = false

    private func persistMainWindowState() {
        guard !isRestoringWindowState, let win = window else { return }
        if !win.isZoomed {
            win.saveFrame(usingName: windowFrameSaveName)
        }
        UserDefaults.standard.set(win.isZoomed, forKey: windowZoomedDefaultsKey)
    }

    func windowDidResize(_ notification: Notification) {
        persistMainWindowState()
    }

    func windowDidEndLiveResize(_ notification: Notification) {
        persistMainWindowState()
    }

    func windowDidMove(_ notification: Notification) {
        persistMainWindowState()
    }

    func windowWillClose(_ notification: Notification) {
        persistMainWindowState()
    }

    // 当用户关闭最后一个窗口时，退出整个 App
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        persistMainWindowState()
        return true
    }

    // 当用户按 Cmd+Q 或退出应用时，严谨清理并终止 Go 后台进程
    func applicationWillTerminate(_ notification: Notification) {
        persistMainWindowState()
        isTerminating = true
        if let process = backendProcess, process.isRunning {
            NSLog("正在关闭后台 Go 服务进程 (PID: %d)...", process.processIdentifier)
            process.terminate()
            process.waitUntilExit()
            NSLog("后台 Go 服务已安全退出")
        }
        try? backendLogHandle?.close()
        backendLogHandle = nil
        let killTask = Process()
        killTask.executableURL = URL(fileURLWithPath: "/usr/bin/pkill")
        killTask.arguments = ["-f", "monitor-core"]
        try? killTask.run()
        killTask.waitUntilExit()
    }
}

// 注册系统级退出信号，保证异常终止时也彻底关停后端
signal(SIGINT) { _ in
    let task = Process()
    task.executableURL = URL(fileURLWithPath: "/usr/bin/pkill")
    task.arguments = ["-f", "monitor-core"]
    try? task.run()
    task.waitUntilExit()
    exit(0)
}
signal(SIGTERM) { _ in
    let task = Process()
    task.executableURL = URL(fileURLWithPath: "/usr/bin/pkill")
    task.arguments = ["-f", "monitor-core"]
    try? task.run()
    task.waitUntilExit()
    exit(0)
}

// 启动原生 Cocoa 应用事件循环
let app = NSApplication.shared
app.setActivationPolicy(.regular)
let delegate = AppDelegate()
app.delegate = delegate
app.run()
