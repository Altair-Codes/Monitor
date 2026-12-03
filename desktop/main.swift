import AppKit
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

final class AppDelegate: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKScriptMessageHandler {
    var window: NSWindow!
    var webView: WKWebView!
    var backendProcess: Process?
    let targetPort = 28800
    private var isTerminating = false
    private var backendLogHandle: FileHandle?
    private var restartTimestamps: [Date] = []

    func applicationDidFinishLaunching(_ notification: Notification) {
        setupMenu()
        startBackendProcess()
        createMainWindow()
        loadWebInterface()
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.name == "windowDragHandler", let event = NSApp.currentEvent {
            self.window.performDrag(with: event)
        } else if message.name == "windowZoomHandler" {
            self.window.performZoom(nil)
        }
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
        webView?.reload()
    }

    private func startBackendProcess() {
        let bundle = Bundle.main
        var executablePath = bundle.bundlePath + "/Contents/MacOS/monitor-core"
        
        // 开发调试环境备用路径
        if !FileManager.default.fileExists(atPath: executablePath) {
            let cwd = FileManager.default.currentDirectoryPath
            executablePath = cwd + "/backend/monitor-server"
        }

        guard FileManager.default.fileExists(atPath: executablePath) else {
            NSLog("未找到后端执行文件: %@", executablePath)
            return
        }

        // 确保配置持久化路径在 ~/Library/Application Support/MultiServerMonitor
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let appDir = appSupport.appendingPathComponent("MultiServerMonitor")
        try? FileManager.default.createDirectory(at: appDir, withIntermediateDirectories: true)
        let configPath = appDir.appendingPathComponent("servers.json").path
        let staticPath = bundle.resourcePath ?? ""

        let process = Process()
        process.executableURL = URL(fileURLWithPath: executablePath)
        process.arguments = [
            "-mode=standalone",
            "-port=\(targetPort)",
            "-config=\(configPath)",
            "-static=\(staticPath)"
        ]

        // 将后端输出重定向到日志文件，替代无人读取的 Pipe 阻塞并保留异常退出排查依据
        let logPath = appDir.appendingPathComponent("monitor-core.log").path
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
                NSLog("后台 Go 服务异常退出 (status: %d, reason: %d)，准备自动拉起", proc.terminationStatus, proc.terminationReason.rawValue)
                let now = Date()
                self.restartTimestamps = self.restartTimestamps.filter { now.timeIntervalSince($0) < 60 }
                guard self.restartTimestamps.count < 5 else {
                    NSLog("60 秒内重启次数已达上限 (5次)，暂停自动重启以避免循环崩溃")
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
        window.isMovableByWindowBackground = true // 开启鼠标按住背景/工具栏直接拖拽窗口
        window.minSize = NSSize(width: 980, height: 640)
        window.center()
        window.setFrameAutosaveName("MonitorMainWindow")

        // 配置精致的现代 WKWebView 与原生交互桥梁
        let config = WKWebViewConfiguration()
        config.preferences.setValue(true, forKey: "allowFileAccessFromFileURLs")
        let contentController = WKUserContentController()
        contentController.add(self, name: "windowDragHandler")
        contentController.add(self, name: "windowZoomHandler")
        config.userContentController = contentController
        
        webView = DraggableWKWebView(frame: window.contentView!.bounds, configuration: config)
        webView.autoresizingMask = [.width, .height]
        webView.navigationDelegate = self
        webView.setValue(false, forKey: "drawsBackground") // 允许与原生毛玻璃/窗口色无缝融合

        window.contentView?.addSubview(webView)
        window.makeKeyAndOrderFront(nil)
        NSApplication.shared.activate(ignoringOtherApps: true)
    }

    private func loadWebInterface() {
        let url = URL(string: "http://127.0.0.1:\(targetPort)")!
        
        // 轮询探活检测后端是否就绪后加载
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self = self else { return }
            for _ in 0..<30 {
                if let data = try? Data(contentsOf: URL(string: "http://127.0.0.1:\(self.targetPort)/api/health")!),
                   let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   (json["status"] as? String) == "ok" {
                    break
                }
                Thread.sleep(forTimeInterval: 0.1)
            }

            DispatchQueue.main.async {
                self.webView.load(URLRequest(url: url))
            }
        }
    }

    // 当用户关闭最后一个窗口时，退出整个 App
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        return true
    }

    // 当用户按 Cmd+Q 或退出应用时，严谨清理并终止 Go 后台进程
    func applicationWillTerminate(_ notification: Notification) {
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
