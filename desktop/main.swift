import AppKit
import CFNetwork
import Darwin
import WebKit

class DraggableWKWebView: WKWebView {
    var isNativeFileDropActive = false
    var onNativeFileDragState: ((String) -> Void)?
    var onNativeFileDrop: (([URL]) -> Void)?
    private var isInterceptingExternalFileDrag = false
    private(set) var lastLeftMouseDownEvent: NSEvent?

    override var mouseDownCanMoveWindow: Bool {
        return false
    }

    func clearLastLeftMouseDownEvent() {
        lastLeftMouseDownEvent = nil
    }

    override init(frame: CGRect, configuration: WKWebViewConfiguration) {
        super.init(frame: frame, configuration: configuration)
        ensureFileURLDragTypeRegistered()
    }

    required init?(coder: NSCoder) {
        super.init(coder: coder)
        ensureFileURLDragTypeRegistered()
    }

    private func ensureFileURLDragTypeRegistered() {
        var types = self.registeredDraggedTypes
        if !types.contains(.fileURL) {
            types.append(.fileURL)
            self.registerForDraggedTypes(types)
        }
    }

    private func extractFileURLs(from sender: NSDraggingInfo) -> [URL] {
        // 仅拦截来自外部（如 Finder）的文件拖放，应用内部 HTML5 拖拽完全交由 WebKit 处理
        guard sender.draggingSource == nil else { return [] }
        let pasteboard = sender.draggingPasteboard
        var rawURLs: [URL] = []
        if let urls = pasteboard.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL],
           !urls.isEmpty {
            rawURLs = urls
        } else if let paths = pasteboard.propertyList(forType: NSPasteboard.PasteboardType("NSFilenamesPboardType")) as? [String],
                  !paths.isEmpty {
            rawURLs = paths.map { URL(fileURLWithPath: $0) }
        }
        var seen = Set<String>()
        var result: [URL] = []
        for url in rawURLs where url.isFileURL {
            let key = url.standardizedFileURL.path
            if !seen.contains(key) {
                seen.insert(key)
                result.append(url)
            }
        }
        return result
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        let urls = extractFileURLs(from: sender)
        guard !urls.isEmpty else {
            isInterceptingExternalFileDrag = false
            return super.draggingEntered(sender)
        }
        isInterceptingExternalFileDrag = true
        if isNativeFileDropActive {
            onNativeFileDragState?("enter")
            return .copy
        }
        return []
    }

    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
        if isInterceptingExternalFileDrag {
            return isNativeFileDropActive ? .copy : []
        }
        return super.draggingUpdated(sender)
    }

    override func draggingExited(_ sender: NSDraggingInfo?) {
        if isInterceptingExternalFileDrag {
            isInterceptingExternalFileDrag = false
            onNativeFileDragState?("leave")
            return
        }
        super.draggingExited(sender)
    }

    override func draggingEnded(_ sender: NSDraggingInfo) {
        if isInterceptingExternalFileDrag {
            isInterceptingExternalFileDrag = false
            onNativeFileDragState?("leave")
            return
        }
        super.draggingEnded(sender)
    }

    override func prepareForDragOperation(_ sender: NSDraggingInfo) -> Bool {
        if isInterceptingExternalFileDrag {
            return isNativeFileDropActive
        }
        return super.prepareForDragOperation(sender)
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        if isInterceptingExternalFileDrag {
            let urls = extractFileURLs(from: sender)
            let active = isNativeFileDropActive
            isInterceptingExternalFileDrag = false
            onNativeFileDragState?("leave")
            guard active, !urls.isEmpty else { return false }
            onNativeFileDrop?(urls)
            return true
        }
        return super.performDragOperation(sender)
    }

    override func mouseDown(with event: NSEvent) {
        // WKWebView 默认采用翻转坐标系（isFlipped == true，y=0 在顶部），不可用裸坐标拦截 mouseDown 拖窗；
        // 统一将事件完整透传给页面，仅由顶部工具栏显式通过 windowDragHandler 触发原生拖拽。
        if event.type == .leftMouseDown {
            lastLeftMouseDownEvent = event
        }
        super.mouseDown(with: event)
    }

    override func mouseUp(with event: NSEvent) {
        lastLeftMouseDownEvent = nil
        super.mouseUp(with: event)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
    private let windowFrameSaveName = "MonitorMainWindow"
    private let windowZoomedDefaultsKey = "MonitorMainWindowZoomed"
    private let maxDroppedFiles = 200
    var window: NSWindow!
    var webView: DraggableWKWebView!
    var backendProcess: Process?
    let targetPort = 28800
    private var isTerminating = false
    private var backendLogHandle: FileHandle?
    private var restartTimestamps: [Date] = []
    private var loadGeneration: UInt64 = 0
    private var droppedFiles: [String: URL] = [:]
    private var droppedFileOrder: [String] = []
    private lazy var localUploadSession: URLSession = {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.connectionProxyDictionary = [:]
        cfg.timeoutIntervalForRequest = 300
        cfg.timeoutIntervalForResource = 3600
        return URLSession(configuration: cfg)
    }()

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

    private func beginWindowDragFromWeb() {
        guard let win = self.window else { return }
        // 仅在左键仍处于按下状态时触发原生拖拽，避免快速点击释放或异步 IPC 延迟误触发
        guard (NSEvent.pressedMouseButtons & 1) != 0 else { return }

        let dragEvent: NSEvent?
        if let current = NSApp.currentEvent,
           current.type == .leftMouseDown,
           current.window === win {
            dragEvent = current
        } else if let saved = webView?.lastLeftMouseDownEvent,
                  saved.window === win,
                  ProcessInfo.processInfo.systemUptime - saved.timestamp < 1.0 {
            dragEvent = saved
        } else {
            dragEvent = nil
        }

        guard let event = dragEvent, event.clickCount < 2 else { return }
        webView?.clearLastLeftMouseDownEvent()
        win.performDrag(with: event)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.name == "windowDragHandler" {
            beginWindowDragFromWeb()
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
            case "setFileDropActive":
                let active = (payload["active"] as? Bool) ?? false
                self.webView?.isNativeFileDropActive = active
                replyHandler(["ok": true], nil)
            case "releaseDroppedFiles":
                if (payload["all"] as? Bool) == true {
                    self.droppedFiles.removeAll()
                    self.droppedFileOrder.removeAll()
                } else if let ids = payload["ids"] as? [String] {
                    self.removeDroppedFiles(ids: ids)
                }
                replyHandler(["ok": true], nil)
            case "readDroppedTextFile":
                self.handleReadDroppedTextFile(payload: payload, replyHandler: replyHandler)
            case "uploadDroppedFile":
                self.handleUploadDroppedFile(payload: payload, replyHandler: replyHandler)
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

    private func registerDroppedFile(url: URL) -> String {
        let id = UUID().uuidString
        droppedFiles[id] = url
        droppedFileOrder.append(id)
        while droppedFileOrder.count > maxDroppedFiles {
            let evicted = droppedFileOrder.removeFirst()
            droppedFiles.removeValue(forKey: evicted)
        }
        return id
    }

    private func removeDroppedFiles(ids: [String]) {
        guard !ids.isEmpty else { return }
        let removeSet = Set(ids)
        for id in removeSet {
            droppedFiles.removeValue(forKey: id)
        }
        droppedFileOrder.removeAll { removeSet.contains($0) }
    }

    private func handleReadDroppedTextFile(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        guard let id = (payload["id"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
              !id.isEmpty,
              let fileURL = droppedFiles[id] else {
            replyHandler(nil, "拖入的文件已失效，请重新拖入")
            return
        }
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: fileURL.path, isDirectory: &isDir), !isDir.boolValue else {
            removeDroppedFiles(ids: [id])
            replyHandler(nil, "拖入的目标不是有效文件")
            return
        }
        let attrs = try? fm.attributesOfItem(atPath: fileURL.path)
        let size = (attrs?[.size] as? NSNumber)?.int64Value ?? 0
        guard size <= 10 * 1024 * 1024 else {
            removeDroppedFiles(ids: [id])
            replyHandler(nil, "文件超过 10MB，无法作为配置文本读取")
            return
        }
        do {
            let data = try Data(contentsOf: fileURL)
            guard let content = String(data: data, encoding: .utf8) else {
                removeDroppedFiles(ids: [id])
                replyHandler(nil, "文件不是有效的 UTF-8 文本")
                return
            }
            removeDroppedFiles(ids: [id])
            replyHandler(["name": fileURL.lastPathComponent, "content": content], nil)
        } catch {
            removeDroppedFiles(ids: [id])
            replyHandler(nil, "读取拖入文件失败: \(error.localizedDescription)")
        }
    }

    private func sanitizeMultipartFileName(_ raw: String) -> String {
        let cleaned = raw
            .replacingOccurrences(of: "\r", with: "")
            .replacingOccurrences(of: "\n", with: "")
            .replacingOccurrences(of: "\"", with: "_")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return cleaned.isEmpty ? "upload.bin" : cleaned
    }

    private func handleUploadDroppedFile(payload: [String: Any], replyHandler: @escaping (Any?, String?) -> Void) {
        guard let id = (payload["id"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
              !id.isEmpty,
              let fileURL = droppedFiles[id] else {
            replyHandler(nil, "拖入的文件已失效，请重新拖入")
            return
        }
        let serverId = ((payload["serverId"] as? String) ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let dir = ((payload["dir"] as? String) ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let overwrite = (payload["overwrite"] as? Bool) ?? false
        guard !serverId.isEmpty, !dir.isEmpty else {
            replyHandler(nil, "缺少目标服务器或上传目录参数")
            return
        }
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove(charactersIn: "/")
        guard let encodedServerId = serverId.addingPercentEncoding(withAllowedCharacters: allowed),
              let uploadURL = URL(string: "http://127.0.0.1:\(targetPort)/api/servers/\(encodedServerId)/files/upload") else {
            replyHandler(nil, "构造本地上传接口地址失败")
            return
        }

        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: fileURL.path, isDirectory: &isDir), !isDir.boolValue else {
            removeDroppedFiles(ids: [id])
            replyHandler(nil, "本地文件不存在或为目录")
            return
        }
        let attrs = try? fm.attributesOfItem(atPath: fileURL.path)
        let fileSize = (attrs?[.size] as? NSNumber)?.int64Value ?? -1
        guard fileSize >= 0 else {
            replyHandler(nil, "无法读取本地文件大小")
            return
        }
        guard let fileHandle = try? FileHandle(forReadingFrom: fileURL) else {
            replyHandler(nil, "无法打开本地文件进行读取")
            return
        }

        let boundary = "----MonitorUpload\(UUID().uuidString.replacingOccurrences(of: "-", with: ""))"
        let safeFileName = sanitizeMultipartFileName(fileURL.lastPathComponent)
        let overwriteVal = overwrite ? "1" : "0"
        var prefixStr = ""
        prefixStr += "--\(boundary)\r\n"
        prefixStr += "Content-Disposition: form-data; name=\"dir\"\r\n\r\n"
        prefixStr += "\(dir)\r\n"
        prefixStr += "--\(boundary)\r\n"
        prefixStr += "Content-Disposition: form-data; name=\"overwrite\"\r\n\r\n"
        prefixStr += "\(overwriteVal)\r\n"
        prefixStr += "--\(boundary)\r\n"
        prefixStr += "Content-Disposition: form-data; name=\"file\"; filename=\"\(safeFileName)\"\r\n"
        prefixStr += "Content-Type: application/octet-stream\r\n\r\n"
        let suffixStr = "\r\n--\(boundary)--\r\n"

        guard let prefixData = prefixStr.data(using: .utf8),
              let suffixData = suffixStr.data(using: .utf8) else {
            try? fileHandle.close()
            replyHandler(nil, "编码上传表单数据失败")
            return
        }

        let totalLength = Int64(prefixData.count) + fileSize + Int64(suffixData.count)
        var inStream: InputStream?
        var outStream: OutputStream?
        Stream.getBoundStreams(withBufferSize: 65536, inputStream: &inStream, outputStream: &outStream)
        guard let requestBodyStream = inStream, let writerStream = outStream else {
            try? fileHandle.close()
            replyHandler(nil, "创建本地上传数据流失败")
            return
        }

        var request = URLRequest(url: uploadURL)
        request.httpMethod = "POST"
        request.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        request.setValue(String(totalLength), forHTTPHeaderField: "Content-Length")
        request.httpBodyStream = requestBodyStream

        final class UploadStreamContext: @unchecked Sendable {
            private let lock = NSLock()
            private var cancelled = false
            let writerStream: OutputStream
            let fileHandle: FileHandle
            let prefixData: Data
            let suffixData: Data

            init(writerStream: OutputStream, fileHandle: FileHandle, prefixData: Data, suffixData: Data) {
                self.writerStream = writerStream
                self.fileHandle = fileHandle
                self.prefixData = prefixData
                self.suffixData = suffixData
            }

            func cancel() {
                lock.lock()
                cancelled = true
                lock.unlock()
            }

            var isCancelled: Bool {
                lock.lock()
                let value = cancelled
                lock.unlock()
                return value
            }

            func writeAll(_ data: Data) -> Bool {
                return data.withUnsafeBytes { rawBuf -> Bool in
                    guard let basePtr = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                        return true
                    }
                    var offset = 0
                    let count = data.count
                    while offset < count {
                        if isCancelled {
                            return false
                        }
                        let status = writerStream.streamStatus
                        if status == .closed || status == .error || status == .atEnd {
                            return false
                        }
                        if !writerStream.hasSpaceAvailable {
                            Thread.sleep(forTimeInterval: 0.002)
                            continue
                        }
                        let written = writerStream.write(basePtr.advanced(by: offset), maxLength: count - offset)
                        if written > 0 {
                            offset += written
                        } else if written == 0 {
                            Thread.sleep(forTimeInterval: 0.002)
                        } else {
                            return false
                        }
                    }
                    return true
                }
            }

            func pump() {
                writerStream.open()
                defer {
                    try? fileHandle.close()
                    writerStream.close()
                }
                guard writeAll(prefixData) else { return }
                while !isCancelled {
                    var reachedEOF = false
                    let ok = autoreleasepool { () -> Bool in
                        let chunk = fileHandle.readData(ofLength: 65536)
                        if chunk.isEmpty {
                            reachedEOF = true
                            return true
                        }
                        return writeAll(chunk)
                    }
                    if !ok || reachedEOF {
                        if !ok { return }
                        break
                    }
                }
                if !isCancelled {
                    _ = writeAll(suffixData)
                }
            }
        }
        let streamCtx = UploadStreamContext(
            writerStream: writerStream,
            fileHandle: fileHandle,
            prefixData: prefixData,
            suffixData: suffixData
        )

        DispatchQueue.global(qos: .userInitiated).async {
            streamCtx.pump()
        }

        let task = localUploadSession.dataTask(with: request) { [weak self] data, response, error in
            streamCtx.cancel()
            DispatchQueue.main.async {
                if let error = error {
                    replyHandler(nil, "上传失败: \(error.localizedDescription)")
                    return
                }
                let httpResp = response as? HTTPURLResponse
                let statusCode = httpResp?.statusCode ?? 0
                let jsonObj = data.flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] } ?? [:]
                guard (200...299).contains(statusCode) else {
                    let errMsg = (jsonObj["error"] as? String) ?? "上传失败 (HTTP \(statusCode))"
                    replyHandler(nil, errMsg)
                    return
                }
                self?.removeDroppedFiles(ids: [id])
                replyHandler(jsonObj, nil)
            }
        }
        task.resume()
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
        window.isMovableByWindowBackground = false // 禁止点击内容区（如终端底部）误拖窗口，仅允许顶部工具栏显式拖拽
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
          hasNativeFileOpen: true,
          hasNativeFileDrop: true,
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
          },
          setFileDropActive: function(active) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'setFileDropActive',
              payload: { active: Boolean(active) }
            });
          },
          uploadDroppedFile: function(opts) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'uploadDroppedFile',
              payload: opts || {}
            });
          },
          readDroppedTextFile: function(id) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'readDroppedTextFile',
              payload: { id: id || '' }
            });
          },
          releaseDroppedFiles: function(ids, all) {
            return window.webkit.messageHandlers.nativeBridge.postMessage({
              action: 'releaseDroppedFiles',
              payload: { ids: Array.isArray(ids) ? ids : [], all: Boolean(all) }
            });
          }
        };
        window.__monitorEmitNativeFileDrag = function(state) {
          try {
            window.dispatchEvent(new CustomEvent('monitor-native-file-drag', { detail: { state: state } }));
          } catch (e) {}
        };
        window.__monitorEmitNativeFileDrop = function(items) {
          try {
            window.dispatchEvent(new CustomEvent('monitor-native-file-drop', { detail: { items: Array.isArray(items) ? items : [] } }));
          } catch (e) {}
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
        webView.uiDelegate = self
        webView.setValue(false, forKey: "drawsBackground") // 允许与原生毛玻璃/窗口色无缝融合
        webView.onNativeFileDragState = { [weak self] state in
            let safeState = state == "enter" ? "enter" : "leave"
            self?.webView?.evaluateJavaScript(
                "window.__monitorEmitNativeFileDrag && window.__monitorEmitNativeFileDrag('\(safeState)');",
                completionHandler: nil
            )
        }
        webView.onNativeFileDrop = { [weak self] urls in
            guard let self = self else { return }
            let fm = FileManager.default
            var payloadItems: [[String: Any]] = []
            for url in urls {
                let resolvedPath = url.standardizedFileURL.path
                var isDir: ObjCBool = false
                guard fm.fileExists(atPath: resolvedPath, isDirectory: &isDir) else { continue }
                if isDir.boolValue {
                    payloadItems.append([
                        "id": "",
                        "name": url.lastPathComponent,
                        "size": 0,
                        "isDir": true
                    ])
                } else {
                    let attrs = try? fm.attributesOfItem(atPath: resolvedPath)
                    let size = (attrs?[.size] as? NSNumber)?.int64Value ?? 0
                    let id = self.registerDroppedFile(url: url)
                    payloadItems.append([
                        "id": id,
                        "name": url.lastPathComponent,
                        "size": size,
                        "isDir": false
                    ])
                }
            }
            guard !payloadItems.isEmpty,
                  let data = try? JSONSerialization.data(withJSONObject: payloadItems),
                  let json = String(data: data, encoding: .utf8) else {
                return
            }
            self.webView?.evaluateJavaScript(
                "window.__monitorEmitNativeFileDrop && window.__monitorEmitNativeFileDrop(\(json));",
                completionHandler: nil
            )
        }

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

    func webView(
        _ webView: WKWebView,
        runOpenPanelWith parameters: WKOpenPanelParameters,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping ([URL]?) -> Void
    ) {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.canChooseFiles = !parameters.allowsDirectories
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.resolvesAliases = true
        panel.canCreateDirectories = false
        panel.prompt = "选择"

        var completed = false
        let finish: ([URL]?) -> Void = { urls in
            guard !completed else { return }
            completed = true
            completionHandler(urls)
        }

        NSApp.activate(ignoringOtherApps: true)
        if let win = self.window, win.attachedSheet == nil {
            win.makeKeyAndOrderFront(nil)
            panel.beginSheetModal(for: win) { response in
                finish(response == .OK ? panel.urls : nil)
            }
        } else {
            panel.begin { response in
                finish(response == .OK ? panel.urls : nil)
            }
        }
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        if navigationAction.request.url?.isFileURL == true {
            decisionHandler(.cancel)
            return
        }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
        self.webView?.isNativeFileDropActive = false
        droppedFiles.removeAll()
        droppedFileOrder.removeAll()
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
            background: #0f1117; color: #e2e8f0; user-select: none;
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
          <script>
            document.addEventListener('mousedown', function(e) {
              if (e.button === 0 && e.detail < 2 && window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.windowDragHandler) {
                window.webkit.messageHandlers.windowDragHandler.postMessage('drag');
              }
            });
          </script>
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
            document.addEventListener('mousedown', function(e) {
              if (e.button !== 0 || e.detail >= 2 || e.clientY > 54) return;
              if (e.target && e.target.closest && e.target.closest('button, pre, a, input, textarea')) return;
              if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.windowDragHandler) {
                window.webkit.messageHandlers.windowDragHandler.postMessage('drag');
              }
            });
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
