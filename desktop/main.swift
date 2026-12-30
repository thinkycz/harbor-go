import AppKit
import UserNotifications
import CryptoKit
import LocalAuthentication
import UniformTypeIdentifiers
import WebKit

extension Sequence where Element == UInt8 {
  var hex: String { map { String(format: "%02x", $0) }.joined() }
}

final class Harbor: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate,
  WKDownloadDelegate, WKScriptMessageHandler
{
  #if HARBOR_PRODUCTION
    var live: Bool { !smoke }
  #else
    let live = false
  #endif
  var title: String { live ? "Harbor" : "Harbor Dev" }
  var preferenceKey: String {
    if live { return "production" }
    let dir = ProcessInfo.processInfo.environment["HARBOR_DATA_DIR"] ?? "default"
    return "workspace-" + SHA256.hash(data: Data(dir.utf8)).hex
  }
  let local = URLSession(configuration: .ephemeral)
  let child = Process()
  let pipe = Pipe()
  let acknowledgements = Pipe()
  var buffered = Data()
  var pending: Data?
  var pendingAttempt: String?
  var pendingTrust: String?
  var pendingStore: SudoCredential?
  var authentication: LAContext?
  var opening = false
  var checkingUnlock = false
  let smokeWebsite = CommandLine.arguments.contains("--check-website")
  let smokeDiagnostics = CommandLine.arguments.contains("--check-diagnostics")
  let smokeServer = ProcessInfo.processInfo.environment["HARBOR_SMOKE_SERVER"].flatMap(UInt64.init)
  let smoke = CommandLine.arguments.contains("--smoke-test")
  let origin = URL(string: "http://127.0.0.1:\(Int.random(in: 20000...49000))")!
  let token = (0..<32).map { _ in UInt8.random(in: 0...255) }
  var window: NSWindow!
  var view: WKWebView!
  var tray: NSStatusItem?
  var closing = false
  var passed = false

  private func sendNotice(_ title: String) async throws -> String? {
    let center = UNUserNotificationCenter.current()
    switch await center.notificationSettings().authorizationStatus {
    case .notDetermined:
      guard try await center.requestAuthorization(options: [.provisional, .alert]) else { return nil }
    case .authorized, .provisional:
      break
    default:
      return nil
    }
    let content = UNMutableNotificationContent()
    content.title = "Harbor"
    content.body = title
    let id = UUID().uuidString
    try await center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
    return id
  }

  private func checkNotification() async {
    do {
      guard let id = try await sendNotice("Test oznámení z Harboru") else {
        fputs("Notifications are disabled by macOS.\n", stderr)
        exit(2)
      }
      let center = UNUserNotificationCenter.current()
      for _ in 0..<20 {
        try await Task.sleep(for: .milliseconds(500))
        if await center.deliveredNotifications().contains(where: { $0.request.identifier == id }) {
          print("PASS: Harbor notification delivered to Notification Center")
          exit(0)
        }
      }
      fputs("Notification accepted but delivery could not be verified.\n", stderr)
    } catch {
      fputs("Notification failed: \(error)\n", stderr)
    }
    exit(1)
  }

  func applicationDidFinishLaunching(_ notification: Notification) {
    if CommandLine.arguments.contains("--check-notification") {
      Task { await checkNotification() }
      return
    }
    let bar = NSMenu()
    let appMenu = NSMenu()
    let toggle = appMenu.addItem(
      withTitle: "Show in menu bar", action: #selector(toggleTray), keyEquivalent: "")
    toggle.target = self
    let lock = appMenu.addItem(
      withTitle: "Lock administrator session", action: #selector(lockAdmin), keyEquivalent: "l")
    lock.target = self
    for event in [
      NSWorkspace.willSleepNotification, NSWorkspace.sessionDidResignActiveNotification,
      NSWorkspace.screensDidSleepNotification,
    ] {
      NSWorkspace.shared.notificationCenter.addObserver(
        self, selector: #selector(lockAdmin), name: event, object: nil)
    }
    DistributedNotificationCenter.default().addObserver(
      self, selector: #selector(lockAdmin), name: NSNotification.Name("com.apple.screenIsLocked"),
      object: nil)

    DistributedNotificationCenter.default().addObserver(
      self, selector: #selector(resumeTrust), name: NSNotification.Name("com.apple.screenIsUnlocked"),
      object: nil)
    for event in [NSWorkspace.sessionDidBecomeActiveNotification, NSWorkspace.didWakeNotification,
                  NSWorkspace.screensDidWakeNotification] {
      NSWorkspace.shared.notificationCenter.addObserver(
        self, selector: #selector(resumeTrust), name: event, object: nil)
    }

    appMenu.addItem(
      withTitle: "Quit " + title, action: #selector(NSApplication.terminate(_:)),
      keyEquivalent: "q")
    bar.addItem(withTitle: "", action: nil, keyEquivalent: "").submenu = appMenu
    let edit = NSMenu(title: "Edit")
    for (title, action, key) in [
      ("Undo", "undo:", "z"), ("Cut", "cut:", "x"), ("Copy", "copy:", "c"),
      ("Paste", "paste:", "v"), ("Select All", "selectAll:", "a"),
    ] {
      edit.addItem(withTitle: title, action: NSSelectorFromString(action), keyEquivalent: key)
    }
    bar.addItem(withTitle: "", action: nil, keyEquivalent: "").submenu = edit
    NSApp.mainMenu = bar
    if !smoke && UserDefaults.standard.bool(forKey: "tray") { toggleTray(toggle) }
    window = NSWindow(
      contentRect: NSRect(x: 0, y: 0, width: 1190, height: 800),
      styleMask: [.titled, .closable, .miniaturizable, .resizable],
      backing: .buffered, defer: false)
    window.title = live ? "Harbor · Live" : "Harbor Dev · Laboratory"
    window.isReleasedWhenClosed = false
    window.minSize = NSSize(width: smoke ? 360 : 750, height: 540)
    if smoke { window.setContentSize(NSSize(width: 390, height: 800)) }
    NotificationCenter.default.addObserver(
      self, selector: #selector(lockAdmin), name: NSWindow.willCloseNotification, object: window)
    window.center()

    let config = WKWebViewConfiguration()
    config.websiteDataStore = .nonPersistent()
    config.userContentController.add(self, name: "adminPlan")
    config.userContentController.add(self, name: "sudoSession")
    if !smoke {
      config.userContentController.add(self, name: "preferences")
      let saved =
        UserDefaults.standard.dictionary(forKey: preferenceKey) as? [String: String] ?? [:]
      if let json = try? JSONSerialization.data(withJSONObject: saved) {
        let source =
          "if(location.origin === '\(origin.absoluteString)'){Object.entries(\(String(decoding:json,as:UTF8.self))).forEach(([key,value])=>{if(localStorage.getItem(key)===null)localStorage.setItem(key,value)})}"
        config.userContentController.addUserScript(
          WKUserScript(source: source, injectionTime: .atDocumentStart, forMainFrameOnly: true))
      }
    }
    view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1190, height: 800), configuration: config)
    view.navigationDelegate = self
    view.uiDelegate = self
    view.allowsBackForwardNavigationGestures = true
    window.contentView = view
    if !smoke && !CommandLine.arguments.contains("--background") { showWindow() }
    child.executableURL =
      Bundle.main.url(forResource: "harbor-service", withExtension: nil)
      ?? Bundle.main.url(forResource: "harbor-dev", withExtension: nil)
    var env = [
      "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": NSHomeDirectory(), "HARBOR_MODE": "lab",
      "HARBOR_DESKTOP": "1", "HARBOR_PORT": String(origin.port!),
    ]
    if live {
      let profile = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        .appendingPathComponent("Harbor", isDirectory: true)
      if !FileManager.default.fileExists(atPath: profile.path) {
        let prompt = NSAlert()
        prompt.messageText = "Create a Harbor profile on this Mac?"
        prompt.informativeText = "Harbor will save server connections and activity in ~/Library/Application Support/Harbor. If you already used Harbor on this Mac, quit and restore your missing profile first."
        prompt.addButton(withTitle: "Quit")
        prompt.addButton(withTitle: "Create profile")
        guard prompt.runModal() == .alertSecondButtonReturn else {
          NSApp.terminate(nil)
          return
        }
        env["HARBOR_CREATE_PROFILE"] = "1"
      }
      recordLifecycle(profile.appendingPathComponent("desktop-intervals.json"), closing: false)
      env["HARBOR_MODE"] = "production"
      env["SSH_AUTH_SOCK"] = ProcessInfo.processInfo.environment["SSH_AUTH_SOCK"]
    } else if let dir = ProcessInfo.processInfo.environment["HARBOR_DATA_DIR"] {
      env["HARBOR_DATA_DIR"] = dir
    }
    let initialScopes: Set<String> = smoke || !desktopActive ? [] : scopes.filter {
      $0.utf8.count == 64 && $0.allSatisfy({ $0.isHexDigit && $0.isASCII })
    }
    env["HARBOR_INITIAL_SCOPES"] = String(initialScopes.count)
    child.environment = env
    child.standardInput = pipe
    child.standardOutput = acknowledgements
    acknowledgements.fileHandleForReading.readabilityHandler = { [weak self] handle in
      let chunk = handle.availableData
      if chunk.isEmpty {
        handle.readabilityHandler = nil
        return
      }
      DispatchQueue.main.async { self?.acknowledge(chunk) }
    }
    child.terminationHandler = { _ in
      DispatchQueue.main.async {
        if !self.closing {
          self.fail("Harbor stopped. Check the profile and close any other copy of Harbor.")
        }
      }
    }
    do {
      try child.run()
      try pipe.fileHandleForWriting.write(contentsOf: Data(token))
    } catch {
      fail("Could not launch the bundled service.")
      return
    }
    restoreTrust(initialScopes)
    ready(80)
    if smoke {
      DispatchQueue.main.asyncAfter(deadline: .now() + 55) { self.fail("Window test timed out") }
    }
  }

  func userContentController(
    _ controller: WKUserContentController, didReceive message: WKScriptMessage
  ) {
    let frame = message.frameInfo
    guard !smoke, window.contentView === view, frame.isMainFrame,
      frame.securityOrigin.host == origin.host,
      frame.securityOrigin.port == origin.port, frame.securityOrigin.protocol == origin.scheme
    else { return }
    if message.name == "preferences" {
      guard let values = message.body as? [String: String], let theme = values["theme"],
        ["light", "dark", "system"].contains(theme),
        let pins = values["pins"], pins.count < 8192,
        pins.allSatisfy({ "abcdefghijklmnopqrstuvwxyz0123456789/?=-|".contains($0) })
      else { return }
      UserDefaults.standard.set(["theme": theme, "pins": pins], forKey: preferenceKey)
      return
    }
    if message.name == "sudoSession", let action = message.body as? String, action == "lock" {
      lockAdmin()
      return
    }
    guard let request = message.body as? [String: String], let raw = request["server"],
      let id = UInt64(raw), id > 0
    else { return }
    let ticket = request["ticket"]
    guard
      (message.name == "sudoSession" && ticket == nil)
        || (message.name == "adminPlan" && ticket?.count == 48
          && ticket?.allSatisfy({ "0123456789abcdef".contains($0) }) == true)
    else { return }
    sessionInfo(id, ticket, request["action"])
  }

  var generation = 0
  var activeScopes = Set<String>()
  var trustKey: String { preferenceKey + "-trusted-servers" }
  var scopes: Set<String> {
    get { Set(UserDefaults.standard.stringArray(forKey: trustKey) ?? []) }
    set { UserDefaults.standard.set(Array(newValue), forKey: trustKey) }
  }
  var desktopActive: Bool {
    guard let session = CGSessionCopyCurrentDictionary() as? [String: Any] else { return false }
    return session[kCGSessionOnConsoleKey as String] as? Bool == true
      && session["CGSSessionScreenIsLocked"] as? Bool != true
  }
  func marker(_ scope: String) -> SudoCredential {
    SudoCredential(account: preferenceKey + "-trust-" + scope)
  }
  func sendTrust(_ scope: String, _ state: UInt8) {
    guard !smoke, !closing, child.isRunning, scope.utf8.count == 64,
      scope.allSatisfy({ $0.isHexDigit && $0.isASCII }) else { return }
    if state == 1 { activeScopes.insert(scope) } else { activeScopes.remove(scope) }
    var frame = Data(repeating: 255, count: 8)
    frame.append(contentsOf: [0,0,0,65,state])
    frame.append(contentsOf: scope.utf8)
    do { try pipe.fileHandleForWriting.write(contentsOf: frame) }
    catch { fail("The private connection to Harbor closed.") }
  }
  @objc func resumeTrust() {
    guard !smoke, !closing, child.isRunning, desktopActive else { return }
    restoreTrust(scopes.subtracting(activeScopes))
  }
  func restoreTrust(_ pending: Set<String>) {
    for scope in pending {
      let valid = desktopActive && (try? marker(scope).readSilently()) == Data(scope.utf8) && desktopActive
      sendTrust(scope, valid ? 1 : 2)
    }
  }
  func savedReply(_ scope: String, _ key: String, site: Bool = false) {
    var reply = Data(key.utf8)
    reply.append(0)
    if site {
      if desktopActive, var secret = try? SudoCredential(site: true, account: scope).siteSecret() {
        if secret.count == 64 { reply.append(secret) }
        secret.resetBytes(in: 0..<secret.count)
      }
    } else if desktopActive, activeScopes.contains(scope),
      var secret = try? SudoCredential(account: preferenceKey + "-" + scope).readSilently() {
      if (1...1024).contains(secret.count) { reply.append(secret) }
      secret.resetBytes(in: 0..<secret.count)
    }
    sendPrivateReply(&reply)
  }
  func sendPrivateReply(_ reply: inout Data) {
    var frame = Data(count: 8)
    withUnsafeBytes(of: UInt32(reply.count).bigEndian) { frame.append(contentsOf: $0) }
    frame.append(reply)
    try? pipe.fileHandleForWriting.write(contentsOf: frame)
    frame.resetBytes(in: 0..<frame.count)
    reply.resetBytes(in: 0..<reply.count)
  }
  func manage(_ action: String, _ id: UInt64, _ info: SessionInfo) {
    guard desktopActive, !opening, pendingAttempt == nil else { return }
    let item = SudoCredential(account: preferenceKey + "-" + info.scope)
    let destination = SudoCredential(account: preferenceKey + "-bootstrap-" + info.scope)
    if action == "resume" {
      resumeTrust()
      if !activeScopes.contains(info.scope) { manage("repair", id, info) }
      return
    }
    if action == "revoke" || action == "forget" {
      scopes.remove(info.scope)
      sendTrust(info.scope, 0)
      do {
        try marker(info.scope).forget()
        if info.user == "root" { try destination.forget() }
        if action == "forget" {
          try item.forget()
          UserDefaults.standard.removeObject(forKey: item.account)
        }
      } catch { NSAlert(error: error).runModal() }
      return
    }
    guard action == "trust" || action == "repair" else { return }
    opening = true
    defer { opening = false }
    let version = generation
    let alert = NSAlert()
    alert.messageText = "Trust \(info.user)@\(info.host) (port \(info.port)) for automatic access?"
    alert.informativeText = "While this Mac is unlocked, Harbor and connected agents can run any command as root, delete data and share filtered output without asking. Filtering can miss secrets. The sudo password stays in Keychain."
    if info.user == "root" {
      alert.informativeText += " Harbor will create harboradmin on an empty server, generate its sudo password and transfer trust to that account after verification."
      alert.addButton(withTitle: "Cancel")
      alert.addButton(withTitle: "Trust this server")
      guard alert.runModal() == .alertSecondButtonReturn, generation == version, desktopActive else { return }
      do {
        guard info.bootstrapScope.utf8.count == 64 else { return }
        var secret = try item.generatedPassword()
        defer { secret.resetBytes(in: 0..<secret.count) }
        try destination.save(Data(info.bootstrapScope.utf8))
        try marker(info.scope).save(Data(info.scope.utf8))
        scopes.insert(info.scope)
        sendTrust(info.scope, 1)
      } catch { NSAlert(error: error).runModal() }
      return
    }
    var saved = action == "trust" ? try? item.readSilently() : nil
    defer { if let count = saved?.count { saved?.resetBytes(in: 0..<count) } }
    let field = NSSecureTextField(frame: NSRect(x:0,y:0,width:350,height:26))
    if saved == nil {
      field.placeholderString = "Server sudo password"
      alert.accessoryView = field
      alert.window.initialFirstResponder = field
    }
    alert.addButton(withTitle:"Cancel")
    alert.addButton(withTitle:"Trust this server")
    defer { field.stringValue = "" }
    guard alert.runModal() == .alertSecondButtonReturn, generation == version, desktopActive else { return }
    var value = saved ?? Data(field.stringValue.utf8)
    defer { value.resetBytes(in: 0..<value.count) }
    submit(id, info, value, saved == nil ? item : nil)
    if pendingAttempt != nil { pendingTrust = info.scope }
  }
  @objc func lockAdmin() {
    activeScopes.removeAll()
    generation += 1
    authentication?.invalidate()
    authentication = nil
    clearPending()
    if child.isRunning && !closing {
      try? pipe.fileHandleForWriting.write(contentsOf: Data(count: 12))
    }
  }

  struct SessionInfo: Decodable {
    let scope, state, user, host, socket, trust, port, bootstrapScope: String
  }

  func sessionInfo(_ id: UInt64, _ ticket: String?, _ action: String? = nil) {
    if ticket == nil {
      guard !checkingUnlock, !opening, authentication == nil, pendingAttempt == nil else { return }
      checkingUnlock = true
    }
    var request = URLRequest(url: origin.appendingPathComponent("servers/\(id)/sudo-session"))
    request.setValue("harbor_desktop=" + token.hex, forHTTPHeaderField: "Cookie")
    request.httpShouldHandleCookies = false
    request.timeoutInterval = 5
    let version = generation
    local.dataTask(with: request) { data, response, _ in
      DispatchQueue.main.async {
        if ticket == nil { self.checkingUnlock = false }
        guard version == self.generation, self.child.isRunning, !self.closing else { return }
        guard let data = data, (response as? HTTPURLResponse)?.statusCode == 200,
          let info = try? JSONDecoder().decode(SessionInfo.self, from: data),
          info.scope.utf8.count == 64
        else {
          let alert = NSAlert()
          alert.messageText = "Could not verify the selected server."
          alert.runModal()
          return
        }
        if let ticket = ticket {
          self.launchPlan(ticket, info)
          return
        }
        if let action {
          self.manage(action, id, info)
          return
        }
        guard info.trust.isEmpty else { return }
        guard info.state != "busy", info.state != "unlocked", !self.opening, self.authentication == nil,
          self.pendingAttempt == nil
        else { return }
        self.askForUnlock(id, info)
      }
    }.resume()
  }

  func clearPending() {
    if let n = pending?.count { pending?.resetBytes(in: 0..<n) }
    pending = nil
    pendingTrust = nil
    pendingStore = nil
    pendingAttempt = nil
  }

  private var activeTasks = 0
  func acknowledge(_ chunk: Data) {
    buffered.append(chunk)
    while let end = buffered.firstIndex(of: 10) {
      let line = String(decoding: buffered[..<end], as: UTF8.self)
      buffered.removeSubrange(...end)
      if line.hasPrefix("HARBOR_BUSY "), let count = Int(line.dropFirst(12)) {
        activeTasks = count
        continue
      }
      if line.hasPrefix("HARBOR_NOTICE "), !smoke, let data=String(line.dropFirst(14)).data(using:.utf8),
        let title=try? JSONDecoder().decode(String.self,from:data) {
        Task {
          do { _ = try await sendNotice(title) }
          catch { NSLog("Harbor notification failed: %@", error.localizedDescription) }
        }
        continue
      }
      if line.hasPrefix("HARBOR_DIALOG "),let data=String(line.dropFirst(14)).data(using:.utf8),
         let q=try? JSONDecoder().decode([String:String].self,from:data),
         let key=q["key"],let kind=q["kind"],let title=q["title"],let body=q["body"] {
        if kind == "bootstrapVerified" {
          var reply = Data(key.utf8)
          reply.append(0)
          defer { sendPrivateReply(&reply) }
          guard desktopActive, activeScopes.contains(title), title != body,
            body.utf8.count == 64, body.allSatisfy({ $0.isHexDigit && $0.isASCII }) else { continue }
          do {
            let destination = SudoCredential(account: preferenceKey + "-bootstrap-" + title)
            guard try destination.readSilently() == Data(body.utf8),
              var secret = try SudoCredential(account: preferenceKey + "-" + title).readSilently() else { continue }
            defer { secret.resetBytes(in: 0..<secret.count) }
            let target = SudoCredential(account: preferenceKey + "-" + body)
            try target.save(secret)
            guard try target.readSilently() == secret else { continue }
            try marker(body).save(Data(body.utf8))
            scopes.insert(body)
            sendTrust(body, 1)
            scopes.remove(title)
            sendTrust(title, 0)
            try? marker(title).forget()
            try? SudoCredential(account: preferenceKey + "-" + title).forget()
            try? destination.forget()
            reply.append(1)
          } catch { continue }
          continue
        }
        if kind == "siteSecret" { savedReply(title,key,site:true); continue }
        if kind == "credential" { savedReply(title,key); continue }
        let alert=NSAlert()
        alert.messageText=title
        if kind == "approve" && (body.count > 650 || body.filter({ $0 == "\n" }).count > 12) {
          let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 540, height: 300))
          scroll.hasVerticalScroller = true
          let review = NSTextView(frame: scroll.contentView.bounds)
          review.isEditable = false
          review.isSelectable = true
          review.isVerticallyResizable = true
          review.autoresizingMask = [.width]
          review.textContainer?.widthTracksTextView = true
          review.textContainerInset = NSSize(width: 8, height: 8)
          review.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
          review.string = body
          scroll.documentView = review
          alert.accessoryView = scroll
          alert.informativeText = "Review all changes before approving."
        } else {
          alert.informativeText = body
        }
        let field:NSTextField = kind=="secret" ? NSSecureTextField() : NSTextField()
        if kind=="input" || kind=="secret" {
          field.frame=NSRect(x:0,y:0,width:380,height:26)
          alert.accessoryView=field
          alert.window.initialFirstResponder=field
        }
        let action: String
        switch title {
        case "An agent requests permission to run a custom SSH command": action = "Approve command"
        case "Allow administrator execution as root?": action = "Run as administrator"
        case "Share command output with the agent?": action = "Share output"
        case "Verify database permissions": action = "Verify permissions"
        default: action = kind == "approve" ? "Approve" : "Continue"
        }
        let ok=alert.addButton(withTitle:action)
        let cancel=alert.addButton(withTitle:"Cancel")
        if kind=="approve" {ok.keyEquivalent="";cancel.keyEquivalent="\r"}
        NSApp.activate(ignoringOtherApps:true)
        let accepted=alert.runModal() == .alertFirstButtonReturn
        var reply=Data(key.utf8)
        reply.append(0)
        if accepted {reply.append(contentsOf:(kind=="approve" ? "APPLY" : field.stringValue).utf8)}
        field.stringValue=""
        if reply.count>4096 {reply=Data(key.utf8);reply.append(0)}
        var frame=Data(count:8)
        withUnsafeBytes(of:UInt32(reply.count).bigEndian){frame.append(contentsOf:$0)}
        frame.append(reply)
        try? pipe.fileHandleForWriting.write(contentsOf:frame)
        reply.resetBytes(in:0..<reply.count)
        frame.resetBytes(in:0..<frame.count)
        continue
      }
      guard let receipt = pendingAttempt else { continue }
      if line == "HARBOR_LOCKED " + receipt { clearPending() }
      if line == "HARBOR_UNLOCKED " + receipt {
        defer { clearPending() }
        if let item = pendingStore, let bytes = pending {
          do {
            try item.save(bytes)
            UserDefaults.standard.set(true, forKey: item.account)
          } catch {
            let warning = NSAlert()
            warning.messageText =
              "Sudo unlocked for this session. Keychain could not save the password."
            warning.runModal()
            continue
          }
        }
        if let scope = pendingTrust, desktopActive {
          do {
            try marker(scope).save(Data(scope.utf8))
            scopes.insert(scope)
            sendTrust(scope, 1)
          } catch { NSAlert(error: error).runModal() }
        }
      }
    }
  }

  func askForUnlock(_ id: UInt64, _ info: SessionInfo) {
    opening = true
    defer { opening = false }
    let item = SudoCredential(account: preferenceKey + "-" + info.scope)
    let version = generation
    let saved = UserDefaults.standard.bool(forKey: item.account)
    let target = info.user + "@" + info.host
    if saved {
      let alert = NSAlert()
      alert.messageText = "Unlock sudo for " + target + "?"
      alert.informativeText =
        "Authenticate with your Mac. If Keychain asks separately, choose Always Allow only if you trust this build. For personal signed builds, HarborKeychain handles access across updates. Harbor locks after 15 idle minutes or when your Mac locks."
      alert.addButton(withTitle: "Use Keychain")
      alert.addButton(withTitle: "Enter manually")
      alert.addButton(withTitle: "Forget password")
      alert.addButton(withTitle: "Cancel")
      let choice = alert.runModal()
      guard version == generation else { return }
      if choice == .alertThirdButtonReturn {
        do {
          try item.forget()
          UserDefaults.standard.removeObject(forKey: item.account)
        } catch { NSAlert(error: error).runModal() }
        return
      }
      if choice == .alertFirstButtonReturn {
        let auth = LAContext()
        authentication = auth
        auth.evaluatePolicy(
          .deviceOwnerAuthentication,
          localizedReason: "Use Harbor’s saved sudo password for " + target
        ) { ok, _ in
          DispatchQueue.main.async {
            guard self.authentication === auth, version == self.generation else { return }
            defer {
              auth.invalidate()
              if self.authentication === auth { self.authentication = nil }
            }
            guard ok else { return }
            do {
              guard var value = try item.read(context: auth) else {
                UserDefaults.standard.removeObject(forKey: item.account)
                self.askForUnlock(id, info)
                return
              }
              defer { value.resetBytes(in: 0..<value.count) }
              if version == self.generation { self.submit(id, info, value, nil) }
            } catch { NSAlert(error: error).runModal() }
          }
        }
        return
      }
      guard choice == .alertSecondButtonReturn else { return }
    }
    let alert = NSAlert()
    alert.messageText = "Unlock sudo for " + target + "?"
    alert.informativeText =
      "One server at a time. Locks after 15 idle minutes, when your Mac locks or when you close Harbor. Server policy may expire sooner."
    let field = NSSecureTextField(frame: NSRect(x: 0, y: 34, width: 340, height: 26))
    field.placeholderString = "Sudo password"
    let remember = NSButton(
      checkboxWithTitle: saved
        ? "Replace password in Keychain" : "Remember in Keychain on this Mac", target: nil,
      action: nil)
    remember.frame = NSRect(x: 0, y: 0, width: 340, height: 25)
    let panel = NSView(frame: NSRect(x: 0, y: 0, width: 340, height: 60))
    panel.addSubview(field)
    panel.addSubview(remember)
    alert.accessoryView = panel
    alert.window.initialFirstResponder = field
    alert.addButton(withTitle: "Unlock")
    alert.addButton(withTitle: "Cancel")
    defer { field.stringValue = "" }
    guard alert.runModal() == .alertFirstButtonReturn, version == generation else { return }
    var password = Data(field.stringValue.utf8)
    field.stringValue = ""
    defer { password.resetBytes(in: 0..<password.count) }
    submit(id, info, password, remember.state == .on ? item : nil)
  }

  func submit(_ id: UInt64, _ info: SessionInfo, _ secret: Data, _ item: SudoCredential?) {
    guard !closing, child.isRunning, pendingAttempt == nil, (1...1024).contains(secret.count),
      !secret.contains(10), !secret.contains(13), !secret.contains(0)
    else { return }
    var payload = Data(capacity: 1100)
    defer { payload.resetBytes(in: 0..<payload.count) }
    withUnsafeBytes(of: id.bigEndian) { payload.append(contentsOf: $0) }
    withUnsafeBytes(of: UInt32(secret.count).bigEndian) { payload.append(contentsOf: $0) }
    payload.append(contentsOf: info.scope.utf8)
    let attempt = (0..<16).map { _ in UInt8.random(in: 0...255) }
    payload.append(contentsOf: attempt)
    payload.append(secret)
    pendingAttempt = attempt.hex
    if let item = item {
      pending = secret
      pendingStore = item
    }
    let version = generation
    DispatchQueue.main.asyncAfter(deadline: .now() + 45) {
      if self.generation == version && self.pendingAttempt == attempt.hex { self.clearPending() }
    }
    do { try pipe.fileHandleForWriting.write(contentsOf: payload) } catch {
      clearPending()
      fail("The private connection to Harbor closed.")
    }
  }

  func launchPlan(_ ticket: String, _ info: SessionInfo) {
    guard let binary = child.executableURL else { return }
    let unlocked = info.state == "unlocked"
    let alert = NSAlert()
    alert.messageText = "Review the task for \(info.user)@\(info.host) in Terminal?"
    alert.informativeText =
      unlocked
      ? "Use the unlocked session. Confirm changes in Terminal."
      : "Sudo is locked. Continue to enter the password in Terminal or cancel and unlock from the server page."
    alert.addButton(withTitle: "Open Terminal")
    alert.addButton(withTitle: "Cancel")
    guard info.trust.isEmpty || info.trust == "trusted" else { return }
    guard info.trust == "trusted" || alert.runModal() == .alertFirstButtonReturn else { return }
    func quote(_ value: String) -> String {
      "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }
    let profile = child.environment?["HARBOR_DATA_DIR"]
    let prefix =
      live
      ? "unset HARBOR_DATA_DIR HARBOR_SSH_CONFIG HARBOR_DESKTOP\nHARBOR_MODE=production "
      : "HARBOR_MODE=lab " + (profile.map { "HARBOR_DATA_DIR=" + quote($0) + " " } ?? "")
    let script =
      "#!/bin/bash\nset -eu\n/bin/rm -- \"$0\"\n" + prefix + quote(binary.path)
      + (unlocked ? " desktop:review " + quote(info.socket) + " " : " server:admin --plan=")
      + ticket + "\n"
    let manager = FileManager.default
    let file = manager.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".command")
    do {
      try Data(script.utf8).write(to: file, options: .withoutOverwriting)
      try manager.setAttributes([.posixPermissions: 0o700], ofItemAtPath: file.path)
      let terminal = URL(fileURLWithPath: "/System/Applications/Utilities/Terminal.app")
      NSWorkspace.shared.open([file], withApplicationAt: terminal, configuration: .init()) {
        _, error in
        if error != nil { try? manager.removeItem(at: file) }
      }
    } catch {
      try? manager.removeItem(at: file)
      NSAlert(error: error).runModal()
    }
  }

  func ready(_ attempts: Int) {
    guard attempts > 0 else {
      fail("No authenticated Harbor service responded.")
      return
    }
    var request = URLRequest(url: origin.appendingPathComponent("desktop-ready"))
    request.timeoutInterval = 1
    local.dataTask(with: request) { data, _, _ in
      DispatchQueue.main.async {
        guard self.child.isRunning else { return }
        guard let data = data,
          String(decoding: data, as: UTF8.self) == SHA256.hash(data: Data(self.token.hex.utf8)).hex
        else {
          DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { self.ready(attempts - 1) }
          return
        }
        let cookie = HTTPCookie(properties: [
          .name: "harbor_desktop", .value: self.token.hex, .domain: "127.0.0.1", .path: "/",
          HTTPCookiePropertyKey("HttpOnly"): "TRUE",
        ])!
        self.view.configuration.websiteDataStore.httpCookieStore.setCookie(cookie) {
          var url = self.origin.appendingPathComponent(self.smokeServer == nil ? "dashboard" : "servers")
          if self.smoke, let id = self.smokeServer {
            url.appendPathComponent(String(id))
            if self.smokeWebsite { url.appendPathComponent("projects") }
            url.append(queryItems: [
              URLQueryItem(name: "tab", value: self.smokeWebsite ? "create" : (self.smokeDiagnostics ? "overview" : "maintenance"))
            ])
          }
          self.view.load(URLRequest(url: url))
        }
      }
    }.resume()
  }

  @objc func showWindow() {
    window.makeKeyAndOrderFront(nil)
    NSApp.activate(ignoringOtherApps: true)
  }
  @objc func toggleTray(_ sender: NSMenuItem) {
    if let item = tray {
      NSStatusBar.system.removeStatusItem(item)
      tray = nil
    } else {
      tray = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
      tray?.button?.title = title
      tray?.button?.target = self
      tray?.button?.action = #selector(showWindow)
    }
    sender.state = tray == nil ? .off : .on
    UserDefaults.standard.set(tray != nil, forKey: "tray")
  }
  func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool
  {
    showWindow()
    return true
  }
  func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
    guard !smoke, !closing, activeTasks > 0 else { return .terminateNow }
    let prompt = NSAlert()
    prompt.messageText = "Work is still in progress"
    prompt.informativeText = "Quitting interrupts local tasks and locks administrator access. Remote operations may continue. Verify their status in Activity before retrying."
    prompt.addButton(withTitle: "Keep Harbor open")
    prompt.addButton(withTitle: "Quit anyway")
    if prompt.runModal() == .alertFirstButtonReturn {
      showWindow()
      return .terminateCancel
    }
    return .terminateNow
  }
  func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
    tray == nil
  }
  private var lifecycleURL: URL?
  private func recordLifecycle(_ url: URL, closing: Bool) {
    let now = Int(Date().timeIntervalSince1970)
    var rows = (try? JSONDecoder().decode([[Int]].self, from: Data(contentsOf: url))) ?? []
    if !closing, let last = rows.last, last.count == 1 {
      rows.removeLast()
      if now - last[0] >= 3600 { rows.append([last[0], now]) }
    }
    rows = Array(rows.filter { $0.count == 2 && $0[1] > now - 90 * 86400 }.suffix(128))
    if closing { rows.append([now]) }
    do {
      try JSONEncoder().encode(rows).write(to: url, options: .atomic)
      lifecycleURL = url
    } catch {
      try? FileManager.default.removeItem(at: url)
      lifecycleURL = nil
    }
  }
  func applicationWillTerminate(_ notification: Notification) {
    closing = true
    clearPending()
    authentication?.invalidate()
    pipe.fileHandleForWriting.closeFile()
    if child.isRunning {
      child.terminate()
      child.waitUntilExit()
    }
    if let url = lifecycleURL { recordLifecycle(url, closing: true) }
    if smoke && !passed { exit(1) }
  }
  func fail(_ message: String) {
    guard !closing else { return }
    closing = true
    if smoke {
      fputs(message + "\n", stderr)
    } else {
      let alert = NSAlert()
      alert.messageText = message
      alert.runModal()
    }
    NSApp.terminate(nil)
  }
  func webView(
    _ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
    decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let url = action.request.url else {
      decisionHandler(.cancel)
      return
    }
    if url.scheme == origin.scheme && url.host == origin.host && url.port == origin.port
      && action.targetFrame?.isMainFrame == true
    {
      decisionHandler(action.shouldPerformDownload ? .download : .allow)
    } else if url.scheme == "blob"
      && url.absoluteString.hasPrefix("blob:" + origin.absoluteString + "/")
      && action.shouldPerformDownload
    {
      decisionHandler(.download)
    } else {
      decisionHandler(.cancel)
      if action.navigationType == .linkActivated && url.scheme == "https" {
        NSWorkspace.shared.open(url)
      }
    }
  }
  func webView(
    _ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
    decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
  ) {
    let attachment =
      (response.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition")?
      .lowercased().hasPrefix("attachment") ?? false
    decisionHandler(attachment ? .download : .allow)
  }
  func webView(
    _ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload
  ) { download.delegate = self }
  func webView(
    _ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload
  ) { download.delegate = self }
  func download(
    _ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String,
    completionHandler: @escaping (URL?) -> Void
  ) {
    let save = NSSavePanel()
    save.nameFieldStringValue = (suggestedFilename as NSString).lastPathComponent
    save.beginSheetModal(for: window) { result in completionHandler(result == .OK ? save.url : nil)
    }
  }
  func webView(
    _ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
    initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void
  ) {
    let alert = NSAlert()
    alert.messageText = message
    alert.addButton(withTitle: "Continue")
    alert.addButton(withTitle: "Cancel")
    alert.beginSheetModal(for: window) { result in
      completionHandler(result == .alertFirstButtonReturn)
    }
  }
  func webView(
    _ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
    initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping ([URL]?) -> Void
  ) {
    guard
      frame.isMainFrame && frame.securityOrigin.host == origin.host
        && frame.securityOrigin.port == origin.port
    else {
      completionHandler(nil)
      return
    }
    let panel = NSOpenPanel()
    panel.allowedContentTypes = [.json]
    panel.canChooseDirectories = false
    panel.allowsMultipleSelection = false
    panel.beginSheetModal(for: window) { result in
      completionHandler(result == .OK ? panel.urls : nil)
    }
  }
  func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
    guard smoke else { return }
    checkSmoke(webView, attemptsLeft: 160)
  }

  private func checkSmoke(_ webView: WKWebView, attemptsLeft: Int) {
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
      guard !self.passed else { return }
      webView.evaluateJavaScript(
        """
        (()=>{if(document.cookie.includes('harbor_desktop')) throw Error('Session cookie exposed');
        if(!document.body.innerText.includes('LAB')) return 'loading';
        if (innerWidth > 400 || document.documentElement.scrollWidth > innerWidth) throw Error('Overflow '+innerWidth+' / '+document.documentElement.scrollWidth);
        if (\(self.smokeWebsite)) {
          const setup = document.querySelector('ol[aria-label="Website setup"]');
          if (!setup) {
            Array.from(document.querySelectorAll('button')).find(b=>b.textContent==='Add project')?.click();
            return 'loading wizard';
          }
          const step = setup.querySelector('[aria-current=step]').textContent;
          const form = setup.parentElement.querySelector('form');
          function field(name) {
            return Array.from(form.querySelectorAll('label')).find(l=>l.textContent.trim().startsWith(name))?.querySelector('input,select');
          }
          function change(name, value) {
            const node=field(name);
            if (node.value===value) return false;
            const select=node.tagName==='SELECT';
            Object.getOwnPropertyDescriptor(select?HTMLSelectElement.prototype:HTMLInputElement.prototype,'value').set.call(node,value);
            node.dispatchEvent(new Event(select?'change':'input',{bubbles:true}));
            return true;
          }
          switch(step) {
            case 'Repository':
              if (change('Git SSH URL','git@gitlab.com:fixture/team/demo.git')) return 'loading repository';
              break;
            case 'Application':
              if (change('Project name','Example')||change('Dedicated Linux user','fixture_web')) return 'loading application';
              break;
            case 'Environment':
              if (!window.checkedProduction) {
                if (change('Environment','production')) return 'loading production';
                if (field('Capture outgoing')||field('Dedicated Meilisearch')) throw Error('Production services');
                window.checkedProduction=true;
              }
              if (change('Environment','staging')) return 'loading staging';
              if (!field('Capture outgoing').checked) throw Error('Mailpit default');
              if (!field('Dedicated Meilisearch').checked) {field('Dedicated Meilisearch').click();return 'loading search';}
              break;
            case 'Infrastructure':
              if (!form.innerText.includes('Review missing software')) throw Error('Missing runtime review');
              break;
            case 'Configuration':
              if (change('Domain','app.example.test')) return 'loading domain';
              if (!field('Request a TLS').checked) throw Error('TLS default');
              break;
            case 'Deploy':
              for(const expected of ['fixture/team/demo.git','staging .env','Mailpit','Meilisearch','MySQL','with Certbot','Check prerequisites'])
                if(!form.innerText.includes(expected)) throw Error('Incomplete review '+expected);
              break;
            default: throw Error('Unexpected wizard step');
          }
          if (step!=='Deploy') {form.requestSubmit();return 'loading '+step;}
        } else if (\(self.smokeServer != nil)) {
          if (document.querySelector('[aria-label="Live activity"]')) throw Error('Routine scan opened Live activity');
          const buttons=Array.from(document.querySelectorAll('button'));
          if (document.querySelector('input[type=password]')) throw Error('Unexpected password input');
          if (!buttons.some(b=>b.textContent.includes('Unlock sudo') && !b.disabled)) return 'loading controls';
          if (\(self.smokeDiagnostics)) {
            document.querySelectorAll('details').forEach(d=>d.open=true);
            const text = document.body.innerText;
            if (text.includes('Noninteractive privileged Python denied')) throw Error('Misleading permission error');
            if (!text.includes('Current session · Locked') || !text.includes('Background access · Off')) return 'loading diagnostics '+text.includes('Current session · Locked')+' '+(text.match(/Background access · [A-Za-z ]+/)?.[0] || 'missing')+' hidden='+document.hidden;
          } else if (!Array.from(document.querySelectorAll('option')).some(b=>b.textContent.includes('Run read-only administrator audit'))) return false;
        }
        const root = document.documentElement, previous = root.dataset.theme;
        const pixel = document.createElement('canvas').getContext('2d');
        function luminance(color) {
          pixel.clearRect(0,0,1,1);
          pixel.fillStyle = color;
          pixel.fillRect(0,0,1,1);
          const [r,g,b,a] = pixel.getImageData(0,0,1,1).data;
          if (a !== 255) throw Error('Expected an opaque color: '+color);
          const linear = n => n <= 0.04045 ? n/12.92 : ((n+0.055)/1.055)**2.4;
          return 0.2126*linear(r/255)+0.7152*linear(g/255)+0.0722*linear(b/255);
        }
        for (const theme of ['light','dark']) {
          root.dataset.theme = theme;
          for (const [tag,classes] of [
            ['button','console-surface'], ['pre','console-surface'], ['button','primary'],
            ['button','cta'], ['button','quick'], ['button','primary cta'],
            ['div','bg-amber-50 text-amber-950'], ['div','bg-panel text-slate-900'],
            ['div','bg-panel text-slate-500'], ['input',''], ['select','']
          ]) {
            const node = document.createElement(tag);
            node.className = classes;
            document.body.appendChild(node);
            const style = getComputedStyle(node);
            const fg = luminance(style.color), bg = luminance(style.backgroundColor);
            node.remove();
            if ((Math.max(fg,bg)+0.05)/(Math.min(fg,bg)+0.05) < 4.5)
              throw Error('Low contrast: '+theme+' '+tag+' '+classes);
          }
        }
        root.dataset.theme = previous;
        document.dispatchEvent(new KeyboardEvent('keydown',{key:'k',metaKey:true}));
        if(!document.querySelector('dialog[open]'))throw Error('Search did not open');return true;})()
        """
      ) { value, error in
        if let state = value as? String, state.hasPrefix("loading"), attemptsLeft > 0 {
          self.checkSmoke(webView, attemptsLeft: attemptsLeft - 1)
          return
        }
        guard value as? Bool == true else {
          self.fail("Lab UI or search failed: " + String(describing: error) + String(describing: value))
          return
        }
        self.passed = true
        print("PASS: authenticated 390px lab UI, command palette and light/dark text contrast")
        if self.smokeWebsite {
          print("PASS: nested GitLab, environment, dependencies and website review without submission")
        } else if self.smokeServer != nil {
          print(
            self.smokeDiagnostics
              ? "PASS: locked session and background access displayed separately"
              : "PASS: native unlock and read-only audit controls")
        }
        NSApp.terminate(nil)
      }
    }
  }
}
umask(0o077)
let app = NSApplication.shared
let delegate = Harbor()
app.delegate = delegate
app.setActivationPolicy(delegate.smoke || CommandLine.arguments.contains("--check-notification") ? .accessory : .regular)
app.run()
