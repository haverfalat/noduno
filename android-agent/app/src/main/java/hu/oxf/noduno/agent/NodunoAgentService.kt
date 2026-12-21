package hu.oxf.noduno.agent

import android.Manifest
import android.annotation.SuppressLint
import android.app.*
import android.app.admin.DevicePolicyManager
import android.content.*
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.graphics.*
import android.hardware.camera2.*
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.location.Location
import android.location.LocationManager
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.ImageReader
import android.media.MediaRecorder
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.*
import android.provider.Settings
import android.util.Base64
import android.util.DisplayMetrics
import android.view.Gravity
import android.view.WindowManager
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.*
import okhttp3.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.HttpURLConnection
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.Socket
import java.net.URL
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class NodunoAgentService : Service() {

    companion object {
        private val pendingEventsLock = Any()
        private val pendingEvents = mutableListOf<JSONObject>()

        fun enqueueEvent(action: String, category: String, severity: String, detail: String) {
            val ev = JSONObject().apply {
                put("action", action)
                put("category", category)
                put("severity", severity)
                put("detail", detail)
            }
            synchronized(pendingEventsLock) {
                if (pendingEvents.size < 2000) {
                    pendingEvents.add(ev)
                }
            }
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val http = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(35, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()

    private val wsHttp = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .pingInterval(15, TimeUnit.SECONDS)
        .build()

    private val jsonMedia = "application/json; charset=utf-8".toMediaType()
    private val mediaSeq = AtomicInteger(1)

    @Volatile private var lockScreen = false
    @Volatile private var lockInput = false
    @Volatile private var lockNet = false
    @Volatile private var lockMonOff = false
    @Volatile private var lockMsg = ""
    private var lockOverlayView: LinearLayout? = null
    private var demoOverlayView: android.widget.ImageView? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null
    private var dragStartX = 0f
    private var dragStartY = 0f
    private var dragStartAt = 0L
    private var lastInputErrAt = 0L

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        acquireLocks()
        startForegroundCompat()
        scheduleWatchdog()
        scope.launch { runLoops() }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForegroundCompat()
        return START_STICKY
    }

    override fun onDestroy() {
        clearLockOverlay()
        releaseLocks()
        scope.cancel()
        super.onDestroy()
    }

    @SuppressLint("WakelockTimeout")
    private fun acquireLocks() {
        try {
            val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
            wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "noduno:agent").apply { acquire() }
            val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
            @Suppress("DEPRECATION")
            wifiLock = wm.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "noduno:wifi").apply { acquire() }
        } catch (_: Throwable) {}
    }

    private fun releaseLocks() {
        try { if (wakeLock?.isHeld == true) wakeLock?.release() } catch (_: Throwable) {}
        try { if (wifiLock?.isHeld == true) wifiLock?.release() } catch (_: Throwable) {}
    }

    private fun scheduleWatchdog() {
        try {
            val am = getSystemService(Context.ALARM_SERVICE) as AlarmManager
            val pi = PendingIntent.getBroadcast(
                this, 202, Intent(this, BootReceiver::class.java),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            am.setInexactRepeating(AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + 60_000L, 60_000L, pi)
        } catch (_: Throwable) {}
    }

    private fun startForegroundCompat() {
        val chanId = "noduno_agent_silent"
        val nm = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm.getNotificationChannel(chanId) == null) {
            val ch = NotificationChannel(chanId, "Noduno Background Service", NotificationManager.IMPORTANCE_MIN).apply {
                setSound(null, null)
                enableLights(false)
                enableVibration(false)
                setShowBadge(false)
            }
            nm.createNotificationChannel(ch)
        }
        val notif = NotificationCompat.Builder(this, chanId)
            .setContentTitle("Noduno Agent")
            .setContentText("Running in background")
            .setSmallIcon(R.drawable.ic_noduno)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .setOngoing(true)
            .build()
        if (Build.VERSION.SDK_INT >= 29) {
            var fgsType = ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            if (NodunoPrefs.mediaProjectionData != null) {
                fgsType = fgsType or ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION
            }
            startForeground(101, notif, fgsType)
        } else {
            startForeground(101, notif)
        }
    }

    private suspend fun runLoops() {
        // 1. Report loop (every 4s for responsive audio/telemetry updates)
        scope.launch {
            while (isActive) {
                try {
                    sendReport()
                } catch (_: Throwable) {
                }
                delay(4_000)
            }
        }
        // 2. Presence WebSocket loop
        scope.launch {
            while (isActive) {
                try {
                    connectPresence()
                } catch (_: Throwable) {
                }
                delay(3_000)
            }
        }
        // 4. Automatic APK update check loop (20s after start, then every 15m)
        scope.launch {
            delay(20_000)
            while (isActive) {
                try {
                    checkForAndroidUpdate()
                } catch (_: Throwable) {
                }
                delay(15 * 60_000L)
            }
        }
        // 3. Store-and-forward activity event collector & spool flusher (every 5s)
        scope.launch {
            var prevIPs = ""
            var prevVol = -1
            while (isActive) {
                try {
                    val curIPs = getLocalIPv4Summary()
                    if (prevIPs.isNotEmpty() && curIPs != prevIPs) {
                        enqueueEvent("device.network.change", "network", "info", curIPs)
                    }
                    prevIPs = curIPs

                    val am = getSystemService(Context.AUDIO_SERVICE) as AudioManager
                    val curVol = am.getStreamVolume(AudioManager.STREAM_MUSIC)
                    if (prevVol >= 0 && curVol != prevVol) {
                        enqueueEvent("device.audio.changed", "device_activity", "info", "Volume step $curVol")
                    }
                    prevVol = curVol

                    flushSpoolEvents()
                } catch (_: Throwable) {}
                delay(5_000)
            }
        }
        // 4. Session polling loop
        while (scope.isActive) {
            try {
                pollNextSession()
            } catch (_: Throwable) {
                delay(1_500)
            }
        }
    }

    private fun getLocalIPv4Summary(): String {
        val list = mutableListOf<String>()
        try {
            val netIfaces = NetworkInterface.getNetworkInterfaces()
            while (netIfaces.hasMoreElements()) {
                val nif = netIfaces.nextElement()
                if (!nif.isUp || nif.isLoopback) continue
                val inetAddrs = nif.inetAddresses
                while (inetAddrs.hasMoreElements()) {
                    val a = inetAddrs.nextElement()
                    if (a is Inet4Address && !a.isLoopbackAddress) {
                        list.add("${nif.name}:${a.hostAddress}")
                    }
                }
            }
        } catch (_: Throwable) {}
        return list.sorted().joinToString(", ")
    }

    private fun flushSpoolEvents() {
        val spoolFile = File(filesDir, "events_spool.jsonl")
        val all = mutableListOf<JSONObject>()
        if (spoolFile.exists()) {
            try {
                spoolFile.readLines().forEach { line ->
                    if (line.isNotBlank()) all.add(JSONObject(line))
                }
            } catch (_: Throwable) {}
        }
        synchronized(pendingEventsLock) {
            if (pendingEvents.isNotEmpty()) {
                all.addAll(pendingEvents)
                pendingEvents.clear()
            }
        }
        if (all.isEmpty()) return
        val capped = if (all.size > 5000) all.subList(all.size - 5000, all.size) else all

        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) {
            spoolFile.writeText(capped.joinToString("\n") { it.toString() })
            return
        }

        var idx = 0
        while (idx < capped.size) {
            val end = (idx + 80).coerceAtMost(capped.size)
            val arr = JSONArray()
            for (i in idx until end) arr.put(capped[i])
            val req = Request.Builder()
                .url("$server/agent/events")
                .header("Authorization", "Bearer $token")
                .post(arr.toString().toRequestBody(jsonMedia))
                .build()
            try {
                http.newCall(req).execute().use { res ->
                    if (!res.isSuccessful) {
                        spoolFile.writeText(capped.subList(idx, capped.size).joinToString("\n") { it.toString() })
                        return
                    }
                }
            } catch (_: Throwable) {
                spoolFile.writeText(capped.subList(idx, capped.size).joinToString("\n") { it.toString() })
                return
            }
            idx = end
        }
        // All spooled events published cleanly: delete local spool file.
        if (spoolFile.exists()) spoolFile.delete()
    }

    private fun buildCapabilities(): JSONArray {
        val caps = JSONArray()
        caps.put("files")
        caps.put("terminal")
        caps.put("screen")
        caps.put("sysmgmt")
        caps.put("clipboard")
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
            caps.put("camera")
        }
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            caps.put("audio")
        }
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED ||
            ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED) {
            caps.put("location")
        }
        return caps
    }

    private fun buildAudioState(): JSONObject {
        val am = getSystemService(Context.AUDIO_SERVICE) as AudioManager
        val curVol = am.getStreamVolume(AudioManager.STREAM_MUSIC)
        val maxVol = am.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
        val volPct = (curVol * 100) / maxVol

        val outputs = JSONArray()
        val outDevs = am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)
        outDevs.forEachIndexed { idx, dev ->
            val label = dev.productName?.toString()?.takeIf { it.isNotBlank() } ?: "Audio Output ${dev.id}"
            outputs.put(JSONObject().apply {
                put("ID", dev.id.toString())
                put("Name", label)
                put("Default", idx == 0)
                put("Adjustable", true)
                put("Volume", volPct)
            })
        }

        val inputs = JSONArray()
        val inDevs = am.getDevices(AudioManager.GET_DEVICES_INPUTS)
        inDevs.forEachIndexed { idx, dev ->
            val label = dev.productName?.toString()?.takeIf { it.isNotBlank() } ?: "Audio Input ${dev.id}"
            val rate = dev.sampleRates.firstOrNull() ?: 16000
            val ch = dev.channelCounts.firstOrNull() ?: 1
            inputs.put(JSONObject().apply {
                put("ID", dev.id.toString())
                put("Name", label)
                put("Default", idx == 0)
                put("Available", true)
                put("SampleRate", rate)
                put("Channels", ch)
            })
        }

        return JSONObject().apply {
            put("Outputs", outputs)
            put("Inputs", inputs)
            put("Enabled", outputs.length() > 0 || inputs.length() > 0)
            put("Message", "")
        }
    }

    private fun sendReport() {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) return

        val am = getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        val mi = ActivityManager.MemoryInfo()
        am.getMemoryInfo(mi)

        val statFs = StatFs(Environment.getDataDirectory().path)
        val totalDisk = statFs.totalBytes
        val freeDisk = statFs.availableBytes
        val diskPct = if (totalDisk > 0) ((totalDisk - freeDisk).toDouble() / totalDisk.toDouble()) * 100.0 else 0.0
        val memPct = if (mi.totalMem > 0) ((mi.totalMem - mi.availMem).toDouble() / mi.totalMem.toDouble()) * 100.0 else 0.0

        val ifaces = JSONArray()
        try {
            val netIfaces = NetworkInterface.getNetworkInterfaces()
            while (netIfaces.hasMoreElements()) {
                val nif = netIfaces.nextElement()
                if (!nif.isUp || nif.isLoopback) continue
                val addrs = JSONArray()
                val inetAddrs = nif.inetAddresses
                while (inetAddrs.hasMoreElements()) {
                    val a = inetAddrs.nextElement()
                    if (a is Inet4Address && !a.isLoopbackAddress) {
                        addrs.put(a.hostAddress)
                    }
                }
                if (addrs.length() > 0) {
                    ifaces.put(JSONObject().apply {
                        put("Name", nif.name)
                        put("Addresses", addrs)
                    })
                }
            }
        } catch (_: Throwable) {}

        val vols = JSONArray().put(JSONObject().apply {
            put("Device", "userdata")
            put("Mount", Environment.getDataDirectory().absolutePath)
            put("Format", "ext4")
            put("Total", totalDisk)
            put("Used", totalDisk - freeDisk)
            put("Free", freeDisk)
        })

        val body = JSONObject().apply {
            put("Capabilities", buildCapabilities())
            put("System", "Android ${Build.VERSION.RELEASE}")
            put("Kernel", System.getProperty("os.version") ?: "")
            put("Model", "${Build.MANUFACTURER} ${Build.MODEL}")
            put("Processor", Build.HARDWARE)
            put("Cores", Runtime.getRuntime().availableProcessors())
            put("MemoryAvailable", mi.availMem)
            put("Interfaces", ifaces)
            put("Volumes", vols)
            put("Audio", buildAudioState())
            put("Metrics", JSONObject().apply {
                put("mem_pct", memPct)
                put("disk_pct", diskPct)
                put("uptime_sec", SystemClock.elapsedRealtime() / 1000L)
            })
        }

        val req = Request.Builder()
            .url("$server/report")
            .header("Authorization", "Bearer $token")
            .post(body.toString().toRequestBody(jsonMedia))
            .build()
        var appliedAudio = false
        http.newCall(req).execute().use { res ->
            if (res.isSuccessful) {
                val raw = res.body?.string()?.trim() ?: ""
                if (raw.startsWith("[")) {
                    try {
                        val arr = JSONArray(raw)
                        val am = getSystemService(Context.AUDIO_SERVICE) as AudioManager
                        val maxVol = am.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
                        for (i in 0 until arr.length()) {
                            val item = arr.optJSONObject(i) ?: continue
                            if (item.has("Volume") && !item.isNull("Volume")) {
                                val pct = item.optInt("Volume", -1).coerceIn(0, 100)
                                val target = (pct * maxVol + 50) / 100
                                am.setStreamVolume(AudioManager.STREAM_MUSIC, target, 0)
                                appliedAudio = true
                            }
                        }
                    } catch (_: Throwable) {}
                }
            }
        }
        if (appliedAudio) {
            // Re-report full state immediately so Admin UI confirms the new volume right away.
            sendReport()
        }
    }

    private suspend fun connectPresence() {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) {
            delay(3_000)
            return
        }
        val wsUrl = server.replaceFirst("^http".toRegex(), "ws") + "/presence"
        val done = CompletableDeferred<Unit>()
        val req = Request.Builder()
            .url(wsUrl)
            .header("Authorization", "Bearer $token")
            .build()
        val ws = wsHttp.newWebSocket(req, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                webSocket.send(ByteString.EMPTY)
            }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                done.complete(Unit)
            }
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                done.complete(Unit)
            }
        })
        // /presence expects a 0-byte BinaryMessage every <20s to stay online.
        val hb = scope.launch {
            while (isActive && !done.isCompleted) {
                delay(10_000)
                if (!ws.send(ByteString.EMPTY)) {
                    done.complete(Unit)
                    break
                }
            }
        }
        done.await()
        hb.cancel()
        ws.cancel()
    }

    private fun pollNextSession() {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) {
            Thread.sleep(2000)
            return
        }
        val req = Request.Builder()
            .url("$server/sessions/next")
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        http.newCall(req).execute().use { res ->
            if (!res.isSuccessful) {
                Thread.sleep(1000)
                return
            }
            val raw = res.body?.string() ?: return
            val obj = JSONObject(raw)
            val id = obj.optString("ID").ifBlank { obj.optString("id") }
            val kind = obj.optString("Kind").ifBlank { obj.optString("kind") }
            if (id.isNotBlank() && kind.isNotBlank()) {
                scope.launch { handleSession(id, kind) }
            }
        }
    }

    private fun handleSession(sessionId: String, kind: String) {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        val wsUrl = server.replaceFirst("^http".toRegex(), "ws") + "/agent/sessions/$sessionId"
        val req = Request.Builder()
            .url(wsUrl)
            .header("Authorization", "Bearer $token")
            .build()

        val wsRef = arrayOfNulls<WebSocket>(1)
        val closed = CompletableDeferred<Unit>()
        var screenJob: Job? = null
        var cameraJob: Job? = null
        var audioJob: Job? = null
        var termProc: java.lang.Process? = null
        var termJob: Job? = null

        val listener = object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                wsRef[0] = webSocket
                if (kind == "terminal") {
                    webSocket.send(JSONObject().put("Kind", "accounts").put("Accounts", JSONArray().put("shell")).toString())
                    try {
                        val pb = ProcessBuilder("/system/bin/sh")
                            .redirectErrorStream(true)
                        pb.environment()["TERM"] = "xterm-256color"
                        pb.environment()["HOME"] = Environment.getExternalStorageDirectory().absolutePath
                        val p = pb.start()
                        termProc = p
                        val welcome = "Android Shell (${Build.MODEL})\r\nandroid$ ".toByteArray(Charsets.UTF_8)
                        webSocket.send(JSONObject().put("Kind", "output").put("Data", Base64.encodeToString(welcome, Base64.NO_WRAP)).toString())
                        termJob = scope.launch {
                            val buf = ByteArray(8192)
                            try {
                                val inp = p.inputStream
                                while (isActive) {
                                    val n = inp.read(buf)
                                    if (n <= 0) break
                                    val textOut = String(buf, 0, n, Charsets.UTF_8).replace("\r\n", "\n").replace("\n", "\r\n")
                                    val outBytes = textOut.toByteArray(Charsets.UTF_8)
                                    val b64 = Base64.encodeToString(outBytes, Base64.NO_WRAP)
                                    webSocket.send(JSONObject().put("Kind", "output").put("Data", b64).toString())
                                }
                            } catch (_: Throwable) {
                            } finally {
                                val code = try { p.waitFor() } catch (_: Throwable) { 0 }
                                webSocket.send(JSONObject().put("Kind", "exit").put("Exit", code).toString())
                            }
                        }
                    } catch (t: Throwable) {
                        webSocket.send(JSONObject().put("Kind", "error").put("Error", t.message ?: "sh failed").toString())
                    }
                } else if (kind == "screen") {
                    val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                    val dm = DisplayMetrics()
                    @Suppress("DEPRECATION")
                    wm.defaultDisplay.getRealMetrics(dm)
                    val disp = JSONObject().apply {
                        put("id", 0)
                        put("name", "Android Display")
                        put("width", dm.widthPixels)
                        put("height", dm.heightPixels)
                        put("primary", true)
                        put("connected", true)
                    }
                    val hello = JSONObject().apply {
                        put("kind", "displays")
                        put("displays", JSONArray().put(disp))
                        put("display", 0)
                    }
                    webSocket.send(hello.toString())
                    if (NodunoPrefs.mediaProjectionData == null) {
                        val errObj = JSONObject().apply {
                            put("kind", "error")
                            put("unavailable", true)
                            put("error", "Grant Screen Capture (button 8) on the Android device first")
                        }
                        webSocket.send(errObj.toString())
                    } else {
                        screenJob = scope.launch { streamScreen(webSocket) }
                    }
                }
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                val frame = Ndp2Frame.decode(bytes.toByteArray()) ?: return
                if ((frame.flags.toInt() and Ndp2Frame.FLAG_JSON.toInt()) != 0) {
                    handleJsonFrame(webSocket, kind, String(frame.payload, Charsets.UTF_8),
                        startCam = { cameraJob?.cancel(); cameraJob = scope.launch { streamCamera(webSocket) } },
                        stopCam = { cameraJob?.cancel() },
                        startAudio = { audioJob?.cancel(); audioJob = scope.launch { streamAudio(webSocket) } },
                        stopAudio = { audioJob?.cancel() },
                        termProc = termProc
                    )
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                handleJsonFrame(webSocket, kind, text,
                    startCam = { cameraJob?.cancel(); cameraJob = scope.launch { streamCamera(webSocket) } },
                    stopCam = { cameraJob?.cancel() },
                    startAudio = { audioJob?.cancel(); audioJob = scope.launch { streamAudio(webSocket) } },
                    stopAudio = { audioJob?.cancel() },
                    termProc = termProc
                )
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                screenJob?.cancel()
                cameraJob?.cancel()
                audioJob?.cancel()
                termJob?.cancel()
                termProc?.destroy()
                closed.complete(Unit)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                screenJob?.cancel()
                cameraJob?.cancel()
                audioJob?.cancel()
                termJob?.cancel()
                termProc?.destroy()
                closed.complete(Unit)
            }
        }
        wsHttp.newWebSocket(req, listener)
        runBlocking { closed.await() }
    }

    private fun handleJsonFrame(
        ws: WebSocket,
        kind: String,
        text: String,
        startCam: () -> Unit,
        stopCam: () -> Unit,
        startAudio: () -> Unit,
        stopAudio: () -> Unit,
        termProc: java.lang.Process?
    ) {
        try {
            val obj = JSONObject(text)
            when (kind) {
                "sysmgmt" -> handleSysMgmt(ws, obj)
                "files" -> handleFiles(ws, obj)
                "screen" -> handleScreenInput(ws, obj)
                "terminal" -> {
                    val tKind = obj.optString("Kind").ifBlank { obj.optString("kind") }
                    if (tKind == "input") {
                        val b64 = obj.optString("Data").ifBlank { obj.optString("data") }
                        if (b64.isNotBlank() && termProc != null) {
                            val raw = Base64.decode(b64, Base64.DEFAULT)
                            val str = String(raw, Charsets.UTF_8).replace("\r", "\n")
                            // Echo typed input back to the terminal UI and translate \r -> \n for pipe-backed sh.
                            val echo = String(raw, Charsets.UTF_8).replace("\r", "\r\n").toByteArray(Charsets.UTF_8)
                            ws.send(JSONObject().put("Kind", "output").put("Data", Base64.encodeToString(echo, Base64.NO_WRAP)).toString())
                            termProc.outputStream.write(str.toByteArray(Charsets.UTF_8))
                            termProc.outputStream.flush()
                        }
                    }
                }
                "camera" -> {
                    when (obj.optString("op")) {
                        "start" -> startCam()
                        "stop" -> stopCam()
                    }
                }
                "audio" -> {
                    when (obj.optString("op")) {
                        "start" -> startAudio()
                        "stop" -> stopAudio()
                    }
                }
            }
        } catch (_: Throwable) {}
    }

    private fun sendJson(ws: WebSocket, obj: JSONObject) {
        ws.send(obj.toString())
    }

    private fun handleSysMgmt(ws: WebSocket, req: JSONObject) {
        val id = req.optString("id")
        val op = req.optString("op")
        val reply = JSONObject().put("id", id).put("op", op)

        when (op) {
            "lock.status" -> {
                reply.put("lock", lockJson()).put("ok", true)
            }
            "lock.apply" -> {
                val lk = req.optJSONObject("lock") ?: JSONObject()
                lockNet = lk.optBoolean("internet_disabled", false)
                lockScreen = lk.optBoolean("screen_locked", false)
                lockInput = lk.optBoolean("input_locked", false)
                lockMonOff = lk.optBoolean("monitor_off", false)
                lockMsg = lk.optString("lock_message", "")
                applyAndroidLock()
                reply.put("lock", lockJson()).put("ok", true)
            }
            "demo.start" -> {
                val demo = req.optJSONObject("demo") ?: JSONObject()
                val mode = demo.optString("mode", "window")
                if (!Settings.canDrawOverlays(this)) {
                    reply.put("error", "Display Over Other Apps permission required for Demo")
                } else {
                    startAndroidDemoOverlay(mode == "fullscreen")
                    reply.put("ok", true)
                }
            }
            "demo.frame" -> {
                val b64 = req.optString("demo_frame")
                if (b64.isNotBlank()) {
                    val bytes = Base64.decode(b64, Base64.DEFAULT)
                    val bmp = BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                    if (bmp != null) {
                        Handler(Looper.getMainLooper()).post {
                            demoOverlayView?.setImageBitmap(bmp)
                        }
                    }
                }
                if (id.isBlank()) return
                reply.put("ok", true)
            }
            "demo.stop" -> {
                stopAndroidDemoOverlay()
                reply.put("ok", true)
            }
            "loc.get" -> {
                val loc = readAndroidLocation()
                reply.put("location", loc).put("ok", true)
            }
            "clip.get" -> {
                val txt = getClipboard()
                reply.put("clipboard", JSONObject().apply {
                    put("available", true)
                    put("format", if (txt.isEmpty()) "empty" else "text/plain")
                    put("text", txt)
                }).put("ok", true)
            }
            "clip.set" -> {
                val txt = req.optString("clip_text", "")
                setClipboard(txt)
                reply.put("ok", true)
            }
            "clip.clear" -> {
                setClipboard("")
                reply.put("ok", true)
            }
            "ui.popup", "notify.popup" -> {
                val pop = req.optJSONObject("popup")
                if (pop == null) {
                    reply.put("error", "missing popup request")
                } else {
                    val title = pop.optString("title", "Noduno").ifBlank { "Noduno" }
                    val msg = pop.optString("message", "")
                    val linkURL = pop.optString("action_url").ifBlank { pop.optString("link_url") }
                    val errMsg = showAndroidPopup(title, msg, linkURL)
                    if (errMsg != null) {
                        reply.put("error", errMsg)
                    } else {
                        val btn = pop.optJSONArray("buttons")?.optString(0)?.ifBlank { "OK" } ?: "OK"
                        reply.put("popup_res", JSONObject().put("clicked", btn).put("opened_link", false)).put("ok", true)
                    }
                }
            }
            "apps.list" -> {
                reply.put("apps", listInstalledApps()).put("ok", true)
            }
            "proc.list" -> {
                reply.put("processes", listAccessibleProcesses()).put("ok", true)
            }
            "net.diag" -> {
                val tool = req.optString("diag_tool", "ping").lowercase()
                val target = req.optString("diag_target", "").trim()
                val out = runAndroidNetDiag(tool, target)
                reply.put("diag_output", out.first)
                if (out.second != null) reply.put("error", out.second) else reply.put("ok", true)
            }
            "power.action" -> {
                val act = req.optString("power_action")
                if (act == "sleep" || act == "lock") {
                    val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
                    val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)
                    if (dpm.isAdminActive(comp)) {
                        dpm.lockNow()
                        reply.put("ok", true)
                    } else {
                        reply.put("error", "Device Admin permission not enabled on Android device")
                    }
                } else {
                    reply.put("error", "Android requires Device Owner privileges for $act")
                }
            }
            else -> {
                reply.put("error", "unsupported on android: $op")
            }
        }
        sendJson(ws, reply)
    }

    private fun lockJson(): JSONObject = JSONObject().apply {
        put("internet_disabled", lockNet)
        put("screen_locked", lockScreen)
        put("input_locked", lockInput)
        put("monitor_off", lockMonOff)
        put("lock_message", lockMsg)
    }

    private fun applyAndroidLock() {
        NodunoAccessibilityService.inputLocked = lockInput
        Handler(Looper.getMainLooper()).post {
            if (lockScreen && Settings.canDrawOverlays(this)) {
                showLockOverlay(lockMsg.ifBlank { "This device has been locked by your administrator." })
            } else {
                clearLockOverlay()
            }
            if (lockMonOff) {
                val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
                val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)
                if (dpm.isAdminActive(comp)) {
                    dpm.lockNow()
                }
            }
        }
    }

    private fun showLockOverlay(message: String) {
        clearLockOverlay()
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setBackgroundColor(Color.parseColor("#0B0F17"))
            setPadding(48, 48, 48, 48)
            addView(TextView(context).apply {
                text = "🔒"
                textSize = 54f
                gravity = Gravity.CENTER
            })
            addView(TextView(context).apply {
                text = "Screen Locked"
                textSize = 26f
                setTextColor(Color.WHITE)
                gravity = Gravity.CENTER
                setPadding(0, 24, 0, 12)
            })
            addView(TextView(context).apply {
                text = message
                textSize = 16f
                setTextColor(Color.parseColor("#94A3B8"))
                gravity = Gravity.CENTER
            })
        }
        val params = WindowManager.LayoutParams(
            WindowManager.LayoutParams.MATCH_PARENT,
            WindowManager.LayoutParams.MATCH_PARENT,
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O)
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
            else
                @Suppress("DEPRECATION") WindowManager.LayoutParams.TYPE_SYSTEM_ALERT,
            WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or
                WindowManager.LayoutParams.FLAG_FULLSCREEN or
                WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON,
            PixelFormat.TRANSLUCENT
        )
        wm.addView(layout, params)
        lockOverlayView = layout
    }

    private fun clearLockOverlay() {
        lockOverlayView?.let { v ->
            try {
                val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                wm.removeView(v)
            } catch (_: Throwable) {}
        }
        lockOverlayView = null
    }

    private fun startAndroidDemoOverlay(fullscreen: Boolean) {
        if (fullscreen) NodunoAccessibilityService.inputLocked = true
        Handler(Looper.getMainLooper()).post {
            stopAndroidDemoOverlayUI()
            val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
            val iv = android.widget.ImageView(this).apply {
                setBackgroundColor(Color.BLACK)
                scaleType = android.widget.ImageView.ScaleType.FIT_CENTER
            }
            val flags = if (fullscreen) {
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
            } else {
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
            }
            val w = if (fullscreen) WindowManager.LayoutParams.MATCH_PARENT else 720
            val h = if (fullscreen) WindowManager.LayoutParams.MATCH_PARENT else 420
            val params = WindowManager.LayoutParams(
                w, h,
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O)
                    WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
                else
                    @Suppress("DEPRECATION") WindowManager.LayoutParams.TYPE_SYSTEM_ALERT,
                flags,
                PixelFormat.TRANSLUCENT
            ).apply {
                if (!fullscreen) {
                    gravity = Gravity.TOP or Gravity.END
                    x = 24
                    y = 24
                }
            }
            wm.addView(iv, params)
            demoOverlayView = iv
        }
    }

    private fun stopAndroidDemoOverlayUI() {
        demoOverlayView?.let { v ->
            try {
                val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                wm.removeView(v)
            } catch (_: Throwable) {}
        }
        demoOverlayView = null
    }

    private fun stopAndroidDemoOverlay() {
        NodunoAccessibilityService.inputLocked = lockInput
        Handler(Looper.getMainLooper()).post { stopAndroidDemoOverlayUI() }
    }

    @SuppressLint("MissingPermission")
    private fun readAndroidLocation(): JSONObject {
        val out = JSONObject()
        val fine = ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
        val coarse = ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED
        if (!fine && !coarse) {
            return out.put("available", false).put("permission", "denied").put("error", "Location permission not granted")
        }
        val lm = getSystemService(Context.LOCATION_SERVICE) as LocationManager
        var best: Location? = null
        for (p in lm.getProviders(true)) {
            val l = lm.getLastKnownLocation(p) ?: continue
            if (best == null || l.accuracy < best.accuracy) best = l
        }
        if (best == null) {
            return out.put("available", false).put("permission", "granted").put("error", "No cached GPS/network fix available yet")
        }
        return out.apply {
            put("available", true)
            put("permission", "granted")
            put("latitude", best.latitude)
            put("longitude", best.longitude)
            put("accuracy_meters", best.accuracy.toDouble())
            put("altitude", best.altitude)
            put("speed", best.speed.toDouble())
            put("heading", best.bearing.toDouble())
            put("provider", best.provider ?: "android")
            put("source", if (best.provider == LocationManager.GPS_PROVIDER) "gps" else "network")
        }
    }

    private fun getClipboard(): String {
        var res = ""
        val done = CompletableDeferred<Unit>()
        Handler(Looper.getMainLooper()).post {
            try {
                val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                val clip = cm.primaryClip
                if (clip != null && clip.itemCount > 0) {
                    res = clip.getItemAt(0).coerceToText(this)?.toString() ?: ""
                }
            } catch (_: Throwable) {}
            done.complete(Unit)
        }
        runBlocking { done.await() }
        return res
    }

    private fun setClipboard(text: String) {
        Handler(Looper.getMainLooper()).post {
            val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.setPrimaryClip(ClipData.newPlainText("Noduno", text))
        }
    }

    private fun showAndroidPopup(title: String, msg: String, linkURL: String = ""): String? {
        if (!NotificationManagerCompat.from(this).areNotificationsEnabled()) {
            return "Notifications are disabled for Noduno Agent on this Android device"
        }
        val nm = getSystemService(NotificationManager::class.java)
        val alertChan = "noduno_alerts"
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm.getNotificationChannel(alertChan) == null) {
            nm.createNotificationChannel(NotificationChannel(alertChan, "Noduno Alerts", NotificationManager.IMPORTANCE_HIGH))
        }
        val builder = NotificationCompat.Builder(this, alertChan)
            .setContentTitle(title)
            .setContentText(msg)
            .setStyle(NotificationCompat.BigTextStyle().bigText(msg))
            .setSmallIcon(R.drawable.ic_noduno)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
        val trimmedURL = linkURL.trim()
        if (trimmedURL.startsWith("https://", ignoreCase = true) || trimmedURL.startsWith("http://", ignoreCase = true)) {
            val viewIntent = Intent(Intent.ACTION_VIEW, Uri.parse(trimmedURL)).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK
            }
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            builder.setContentIntent(PendingIntent.getActivity(this, (System.currentTimeMillis() % 10000).toInt(), viewIntent, flags))
        }
        nm.notify((System.currentTimeMillis() % 100000).toInt(), builder.build())
        return null
    }

    private fun listInstalledApps(): JSONArray {
        val arr = JSONArray()
        val pm = packageManager
        @Suppress("DEPRECATION")
        val pkgs = pm.getInstalledPackages(0)
        for (pi in pkgs) {
            val ai = pi.applicationInfo ?: continue
            val isSystem = (ai.flags and ApplicationInfo.FLAG_SYSTEM) != 0
            if (isSystem) continue
            val label = pm.getApplicationLabel(ai)?.toString() ?: pi.packageName
            arr.put(JSONObject().apply {
                put("name", label)
                put("version", pi.versionName ?: "")
                put("publisher", pi.packageName)
            })
        }
        return arr
    }

    private fun listAccessibleProcesses(): JSONArray {
        val arr = JSONArray()
        val procDir = File("/proc")
        val entries = procDir.listFiles { f -> f.isDirectory && f.name.all { it.isDigit() } } ?: return arr
        for (dir in entries) {
            val pid = dir.name.toIntOrNull() ?: continue
            val cmd = runCatching { File(dir, "cmdline").readText().replace('\u0000', ' ').trim() }.getOrDefault("")
            if (cmd.isEmpty()) continue
            arr.put(JSONObject().apply {
                put("pid", pid)
                put("name", cmd.substringAfterLast('/').substringBefore(' ').ifBlank { cmd })
                put("cmdline", cmd)
            })
        }
        return arr
    }

    private fun runAndroidNetDiag(tool: String, target: String): Pair<String, String?> {
        if (target.isEmpty() || target.any { it.isWhitespace() || it == ';' || it == '|' || it == '&' || it == '`' || it == '$' }) {
            return "" to "invalid diagnostic target"
        }
        return try {
            when (tool) {
                "ping" -> {
                    val p = ProcessBuilder("/system/bin/ping", "-c", "4", target).redirectErrorStream(true).start()
                    val out = p.inputStream.bufferedReader().readText()
                    val code = p.waitFor()
                    out to if (code == 0) null else "ping exited with code $code"
                }
                "dns" -> {
                    val addrs = InetAddress.getAllByName(target).joinToString("\n") { it.hostAddress ?: "" }
                    addrs to null
                }
                "tcp" -> {
                    val host = target.substringBefore(':')
                    val port = target.substringAfter(':', "").toIntOrNull()
                        ?: return "" to "expected host:port for tcp check"
                    val t0 = System.currentTimeMillis()
                    Socket().use { s -> s.connect(InetSocketAddress(host, port), 4000) }
                    "Connected to $host:$port in ${System.currentTimeMillis() - t0} ms" to null
                }
                "http" -> {
                    val u = if (target.startsWith("http://") || target.startsWith("https://")) target else "https://$target"
                    val conn = (URL(u).openConnection() as HttpURLConnection).apply {
                        connectTimeout = 5000
                        readTimeout = 5000
                        requestMethod = "HEAD"
                    }
                    try {
                        val code = conn.responseCode
                        "HTTP $code ${conn.responseMessage ?: ""}".trim() to null
                    } finally {
                        conn.disconnect()
                    }
                }
                else -> "" to "unsupported diag tool on android: $tool"
            }
        } catch (t: Throwable) {
            "" to (t.message ?: "diagnostic failed")
        }
    }

    private fun handleFiles(ws: WebSocket, req: JSONObject) {
        val op = req.optString("Op").ifBlank { req.optString("op") }
        val rawPath = req.optString("Path").ifBlank { req.optString("path") }
        val path = rawPath.ifBlank { Environment.getExternalStorageDirectory().absolutePath }
        val reply = JSONObject().put("Op", op).put("Done", true)
        try {
            val f = File(path)
            when (op) {
                "list" -> {
                    val entries = JSONArray()
                    (f.listFiles() ?: emptyArray()).sortedBy { it.name.lowercase() }.forEach { child ->
                        entries.put(JSONObject().apply {
                            put("name", child.name)
                            put("path", child.absolutePath)
                            put("dir", child.isDirectory)
                            put("size", child.length())
                            put("mode", if (child.isDirectory) "drwxr-xr-x" else "-rw-r--r--")
                            put("mod_time", child.lastModified() / 1000L)
                        })
                    }
                    reply.put("Path", f.absolutePath).put("Entries", entries)
                }
                "mkdir" -> {
                    if (!f.mkdirs() && !f.isDirectory) reply.put("Error", "mkdir failed")
                }
                "delete" -> {
                    if (!f.deleteRecursively()) reply.put("Error", "delete failed")
                }
                "rename" -> {
                    val toPath = req.optString("Destination").ifBlank { req.optString("to") }
                    if (!f.renameTo(File(toPath))) reply.put("Error", "rename failed")
                }
                "download" -> {
                    val total = f.length()
                    val startOffset = req.optLong("Offset", 0L).coerceIn(0L, total)
                    val chunkSize = 256 * 1024
                    val buf = ByteArray(chunkSize)
                    var offset = startOffset
                    java.io.RandomAccessFile(f, "r").use { raf ->
                        raf.seek(startOffset)
                        while (true) {
                            val n = raf.read(buf)
                            if (n <= 0) break
                            val nextOff = offset + n
                            val isDone = nextOff >= total
                            val chunkReply = JSONObject().apply {
                                put("Op", "download")
                                put("Path", f.absolutePath)
                                put("Offset", offset)
                                put("Total", total)
                                put("Data", Base64.encodeToString(buf, 0, n, Base64.NO_WRAP))
                                put("Done", isDone)
                            }
                            sendJson(ws, chunkReply)
                            offset = nextOff
                        }
                    }
                    if (total == 0L || startOffset >= total) {
                        sendJson(ws, JSONObject().put("Op", "download").put("Path", f.absolutePath).put("Offset", startOffset).put("Total", total).put("Data", "").put("Done", true))
                    }
                    return
                }
                "download-zip" -> {
                    val pathsArr = req.optJSONArray("Paths")
                    val baos = ByteArrayOutputStream()
                    java.util.zip.ZipOutputStream(baos).use { zos ->
                        fun addEntry(file: File, prefix: String) {
                            val name = if (prefix.isEmpty()) file.name else "$prefix/${file.name}"
                            if (file.isDirectory) {
                                (file.listFiles() ?: emptyArray()).forEach { addEntry(it, name) }
                            } else if (file.isFile) {
                                zos.putNextEntry(java.util.zip.ZipEntry(name))
                                file.inputStream().use { it.copyTo(zos) }
                                zos.closeEntry()
                            }
                        }
                        if (pathsArr != null && pathsArr.length() > 0) {
                            for (i in 0 until pathsArr.length()) {
                                val p = pathsArr.optString(i)
                                if (p.isNotBlank()) addEntry(File(p), "")
                            }
                        } else if (f.exists()) {
                            addEntry(f, "")
                        }
                    }
                    val zipBytes = baos.toByteArray()
                    val total = zipBytes.size.toLong()
                    val chunkSize = 256 * 1024
                    var off = 0
                    if (zipBytes.isEmpty()) {
                        sendJson(ws, JSONObject().put("Op", "download-zip").put("Offset", 0).put("Total", 0).put("Data", "").put("Done", true))
                    } else {
                        while (off < zipBytes.size) {
                            val end = (off + chunkSize).coerceAtMost(zipBytes.size)
                            val len = end - off
                            sendJson(ws, JSONObject().apply {
                                put("Op", "download-zip")
                                put("Offset", off.toLong())
                                put("Total", total)
                                put("Data", Base64.encodeToString(zipBytes, off, len, Base64.NO_WRAP))
                                put("Done", end >= zipBytes.size)
                            })
                            off = end
                        }
                    }
                    return
                }
                "upload" -> {
                    val dataStr = req.optString("Data").ifBlank { req.optString("data") }
                    val offset = req.optLong("Offset", 0L)
                    val done = req.optBoolean("Done", true)
                    f.parentFile?.mkdirs()
                    if (offset == 0L && f.exists()) {
                        f.delete()
                    }
                    if (dataStr.isNotBlank()) {
                        val bytes = Base64.decode(dataStr, Base64.DEFAULT)
                        java.io.RandomAccessFile(f, "rw").use { raf ->
                            raf.seek(offset)
                            raf.write(bytes)
                        }
                    }
                    if (!done) return
                    reply.put("Path", f.absolutePath).put("Total", f.length())
                }
                else -> reply.put("Error", "unsupported file op: $op")
            }
        } catch (t: Throwable) {
            reply.put("Error", t.message ?: "file error")
        }
        sendJson(ws, reply)
    }

    private fun handleScreenInput(ws: WebSocket, obj: JSONObject) {
        if (obj.optString("kind") == "clipboard") {
            setClipboard(obj.optString("clipboard", ""))
            return
        }
        val acc = NodunoAccessibilityService.instance
        if (acc == null) {
            val now = System.currentTimeMillis()
            if (now - lastInputErrAt > 4000) {
                lastInputErrAt = now
                sendJson(ws, JSONObject().apply {
                    put("kind", "error")
                    put("error", "Enable Noduno Accessibility Service on the Android device to allow remote input control.")
                })
            }
            return
        }
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val dm = DisplayMetrics()
        @Suppress("DEPRECATION")
        wm.defaultDisplay.getRealMetrics(dm)
        val screenW = dm.widthPixels.coerceAtLeast(1).toFloat()
        val screenH = dm.heightPixels.coerceAtLeast(1).toFloat()

        // Protocol coordinates x, y are normalized 0.0..1.0.
        fun toPx(norm: Double, size: Float): Float {
            return if (norm in 0.0..1.0) (norm.toFloat() * size).coerceIn(0f, size - 1f)
            else norm.toFloat().coerceIn(0f, size - 1f)
        }

        when (obj.optString("kind")) {
            "mouse" -> {
                val action = obj.optString("action")
                val button = obj.optString("button", "left")
                val px = toPx(obj.optDouble("x", 0.5), screenW)
                val py = toPx(obj.optDouble("y", 0.5), screenH)
                when (action) {
                    "down" -> {
                        dragStartX = px
                        dragStartY = py
                        dragStartAt = System.currentTimeMillis()
                    }
                    "up" -> {
                        val dx = px - dragStartX
                        val dy = py - dragStartY
                        val distSq = dx * dx + dy * dy
                        val elapsed = (System.currentTimeMillis() - dragStartAt).coerceIn(80L, 1200L)
                        if (button == "right") {
                            acc.longPress(px, py)
                        } else if (distSq > 24f * 24f) {
                            acc.swipe(dragStartX, dragStartY, px, py, elapsed)
                        } else {
                            acc.tap(px, py)
                        }
                    }
                    "click" -> {
                        if (button == "right") acc.longPress(px, py) else acc.tap(px, py)
                    }
                    "dblclick" -> acc.doubleTap(px, py)
                }
            }
            "scroll" -> {
                val dy = obj.optDouble("dy", obj.optDouble("delta_y", 0.0))
                val dx = obj.optDouble("dx", obj.optDouble("delta_x", 0.0))
                val x = toPx(obj.optDouble("x", 0.5), screenW)
                val y = toPx(obj.optDouble("y", 0.5), screenH)
                val spanY = (screenH * 0.22f).coerceIn(120f, 380f)
                val spanX = (screenW * 0.22f).coerceIn(120f, 380f)
                if (kotlin.math.abs(dy) >= kotlin.math.abs(dx) && dy != 0.0) {
                    val dir = if (dy > 0) 1f else -1f
                    acc.swipe(x, (y + dir * spanY).coerceIn(1f, screenH - 1f), x, (y - dir * spanY).coerceIn(1f, screenH - 1f), 220)
                } else if (dx != 0.0) {
                    val dir = if (dx > 0) 1f else -1f
                    acc.swipe((x + dir * spanX).coerceIn(1f, screenW - 1f), y, (x - dir * spanX).coerceIn(1f, screenW - 1f), y, 220)
                }
            }
            "key" -> {
                val act = obj.optString("action")
                if (act == "down" || act == "key_down") {
                    val key = obj.optString("key")
                    if (key.length == 1 && obj.optJSONArray("modifiers")?.length() ?: 0 == 0) {
                        acc.injectText(key)
                    } else {
                        acc.injectKey(key)
                    }
                } else if (act == "char") {
                    acc.injectText(obj.optString("text"))
                }
            }
        }
    }

    @Volatile
    private var activeMediaProjection: MediaProjection? = null

    @SuppressLint("WrongConstant")
    private suspend fun streamScreen(ws: WebSocket) {
        val code = NodunoPrefs.mediaProjectionResultCode
        val data = NodunoPrefs.mediaProjectionData ?: run {
            ws.send(JSONObject().put("kind", "error").put("error", "Screen capture permission not granted on Android device").toString())
            return
        }
        try {
            // Android 14+ requires foreground service with MEDIA_PROJECTION type before calling getMediaProjection.
            startForegroundCompat()
        } catch (_: Throwable) {}

        val mp: MediaProjection = activeMediaProjection ?: try {
            val mpm = getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
            val created = mpm.getMediaProjection(code, data) ?: return
            // Android 14+ (API 34) throws IllegalStateException if createVirtualDisplay is called without a registered callback!
            created.registerCallback(object : MediaProjection.Callback() {
                override fun onStop() {
                    activeMediaProjection = null
                    NodunoPrefs.mediaProjectionData = null
                    NodunoPrefs.mediaProjectionResultCode = 0
                }
            }, Handler(Looper.getMainLooper()))
            activeMediaProjection = created
            created
        } catch (t: Throwable) {
            activeMediaProjection = null
            NodunoPrefs.mediaProjectionData = null
            NodunoPrefs.mediaProjectionResultCode = 0
            ws.send(JSONObject().put("kind", "error").put("error", "Screen capture unavailable: ${t.message}").toString())
            return
        }

        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val dm = DisplayMetrics()
        @Suppress("DEPRECATION")
        wm.defaultDisplay.getRealMetrics(dm)
        val w = (dm.widthPixels / 2).coerceAtLeast(360)
        val h = (dm.heightPixels / 2).coerceAtLeast(240)
        val reader = ImageReader.newInstance(w, h, PixelFormat.RGBA_8888, 2)
        val vd: VirtualDisplay = try {
            mp.createVirtualDisplay(
                "NodunoScreen", w, h, dm.densityDpi,
                DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,
                reader.surface, null, Handler(Looper.getMainLooper())
            )
        } catch (t: Throwable) {
            reader.close()
            ws.send(JSONObject().put("kind", "error").put("error", "VirtualDisplay failed: ${t.message}").toString())
            return
        }
        try {
            val out = ByteArrayOutputStream()
            while (currentCoroutineContext().isActive) {
                val img = reader.acquireLatestImage()
                if (img != null) {
                    val plane = img.planes[0]
                    val rowStride = plane.rowStride
                    val pixelStride = plane.pixelStride
                    val rowPadding = rowStride - pixelStride * w
                    val bmp = Bitmap.createBitmap(w + rowPadding / pixelStride, h, Bitmap.Config.ARGB_8888)
                    bmp.copyPixelsFromBuffer(plane.buffer)
                    val cropped = Bitmap.createBitmap(bmp, 0, 0, w, h)
                    img.close()
                    out.reset()
                    cropped.compress(Bitmap.CompressFormat.JPEG, 70, out)
                    bmp.recycle()
                    cropped.recycle()
                    sendMediaV2Frame(ws, w, h, out.toByteArray())
                }
                delay(66) // ~15 fps
            }
        } finally {
            vd.release()
            reader.close()
            mp.stop()
        }
    }

    private fun sendMediaV2Frame(ws: WebSocket, w: Int, h: Int, jpeg: ByteArray) {
        val seq = mediaSeq.getAndIncrement().toLong()
        val obj = JSONObject().apply {
            put("kind", "frame")
            put("format", "jpeg")
            put("width", w)
            put("height", h)
            put("seq", seq)
            put("data", Base64.encodeToString(jpeg, Base64.NO_WRAP))
        }
        ws.send(obj.toString())
    }

    @SuppressLint("MissingPermission")
    private suspend fun streamCamera(ws: WebSocket) {
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) return
        val cm = getSystemService(Context.CAMERA_SERVICE) as CameraManager
        val camId = cm.cameraIdList.firstOrNull() ?: return
        val reader = ImageReader.newInstance(640, 480, ImageFormat.JPEG, 2)
        reader.setOnImageAvailableListener({ r ->
            val img = r.acquireLatestImage() ?: return@setOnImageAvailableListener
            val buf = img.planes[0].buffer
            val bytes = ByteArray(buf.remaining())
            buf.get(bytes)
            img.close()
            sendMediaV2Frame(ws, 640, 480, bytes)
        }, Handler(Looper.getMainLooper()))

        val devDef = CompletableDeferred<CameraDevice?>()
        cm.openCamera(camId, object : CameraDevice.StateCallback() {
            override fun onOpened(camera: CameraDevice) { devDef.complete(camera) }
            override fun onDisconnected(camera: CameraDevice) { camera.close(); devDef.complete(null) }
            override fun onError(camera: CameraDevice, error: Int) { camera.close(); devDef.complete(null) }
        }, Handler(Looper.getMainLooper()))

        val dev = devDef.await() ?: run { reader.close(); return }
        try {
            val req = dev.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
                addTarget(reader.surface)
            }
            @Suppress("DEPRECATION")
            dev.createCaptureSession(listOf(reader.surface), object : CameraCaptureSession.StateCallback() {
                override fun onConfigured(session: CameraCaptureSession) {
                    session.setRepeatingRequest(req.build(), null, null)
                }
                override fun onConfigureFailed(session: CameraCaptureSession) {}
            }, Handler(Looper.getMainLooper()))
            while (currentCoroutineContext().isActive) {
                delay(500)
            }
        } finally {
            dev.close()
            reader.close()
        }
    }

    @SuppressLint("MissingPermission")
    private suspend fun streamAudio(ws: WebSocket) {
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) return
        val rate = 16000
        val minBuf = AudioRecord.getMinBufferSize(rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        val rec = AudioRecord(MediaRecorder.AudioSource.MIC, rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, minBuf)
        rec.startRecording()
        val buf = ByteArray(minBuf)
        try {
            while (currentCoroutineContext().isActive) {
                val n = rec.read(buf, 0, buf.size)
                if (n > 0) {
                    val b64 = Base64.encodeToString(buf.copyOf(n), Base64.NO_WRAP)
                    sendJson(ws, JSONObject()
                        .put("kind", "audio")
                        .put("format", "pcm16")
                        .put("sample_rate", rate)
                        .put("channels", 1)
                        .put("data", b64))
                }
            }
        } finally {
            rec.stop()
            rec.release()
        }
    }

    @Volatile
    private var lastNotifiedUpdateVersion: String = ""

    private fun checkForAndroidUpdate() {
        val server = NodunoPrefs.server(this).trimEnd('/')
        if (server.isEmpty()) return
        val arch = if (Build.SUPPORTED_ABIS.any { it.contains("arm64") }) "arm64" else "amd64"
        val manifestReq = Request.Builder()
            .url("$server/agent/update/android/$arch")
            .get()
            .build()
        val manifestBody = http.newCall(manifestReq).execute().use { resp ->
            if (!resp.isSuccessful) return
            resp.body?.string() ?: return
        }
        val obj = JSONObject(manifestBody)
        val remoteVer = (obj.optString("Version").ifBlank { obj.optString("version") }).trim()
        val expectedSha = (obj.optString("SHA256").ifBlank { obj.optString("sha256") }).trim().lowercase()
        val relPath = (obj.optString("Path").ifBlank { obj.optString("path") }).trim()
        if (remoteVer.isEmpty() || relPath.isEmpty()) return
        if (remoteVer.removePrefix("v") == BuildConfig.VERSION_NAME.removePrefix("v")) return
        if (remoteVer == lastNotifiedUpdateVersion) return

        val dlReq = Request.Builder()
            .url(if (relPath.startsWith("http")) relPath else "$server$relPath")
            .get()
            .build()
        val apkFile = File(cacheDir, "noduno-update.apk")
        http.newCall(dlReq).execute().use { resp ->
            if (!resp.isSuccessful) return
            val stream = resp.body?.byteStream() ?: return
            val digest = java.security.MessageDigest.getInstance("SHA-256")
            java.io.FileOutputStream(apkFile).use { out ->
                val buf = ByteArray(32 * 1024)
                while (true) {
                    val n = stream.read(buf)
                    if (n <= 0) break
                    digest.update(buf, 0, n)
                    out.write(buf, 0, n)
                }
            }
            if (expectedSha.isNotEmpty()) {
                val actualSha = digest.digest().joinToString("") { "%02x".format(it) }
                if (actualSha != expectedSha) {
                    apkFile.delete()
                    return
                }
            }
        }
        lastNotifiedUpdateVersion = remoteVer

        // Silent install if Device Owner, otherwise post a one-tap update notification.
        val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as android.app.admin.DevicePolicyManager
        if (dpm.isDeviceOwnerApp(packageName)) {
            installApkSilently(apkFile)
            return
        }

        val apkUri = androidx.core.content.FileProvider.getUriForFile(this, "$packageName.fileprovider", apkFile)
        val installIntent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(apkUri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        val pi = android.app.PendingIntent.getActivity(
            this,
            9002,
            installIntent,
            android.app.PendingIntent.FLAG_UPDATE_CURRENT or android.app.PendingIntent.FLAG_IMMUTABLE
        )
        val nm = getSystemService(NotificationManager::class.java)
        val chan = "noduno_updates"
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm.getNotificationChannel(chan) == null) {
            nm.createNotificationChannel(NotificationChannel(chan, "Noduno Updates", NotificationManager.IMPORTANCE_HIGH))
        }
        val notif = NotificationCompat.Builder(this, chan)
            .setSmallIcon(R.drawable.ic_noduno)
            .setContentTitle("Noduno Agent update ready (v$remoteVer)")
            .setContentText("Tap to install the latest version.")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(pi)
            .build()
        nm.notify(9002, notif)
    }

    private fun installApkSilently(apkFile: File) {
        val pi = packageManager.packageInstaller
        val params = android.content.pm.PackageInstaller.SessionParams(
            android.content.pm.PackageInstaller.SessionParams.MODE_FULL_INSTALL
        )
        val sessionId = pi.createSession(params)
        pi.openSession(sessionId).use { session ->
            session.openWrite("noduno-update.apk", 0, apkFile.length()).use { out ->
                apkFile.inputStream().use { it.copyTo(out) }
                session.fsync(out)
            }
            val intent = Intent(this, BootReceiver::class.java)
            val pending = android.app.PendingIntent.getBroadcast(
                this,
                sessionId,
                intent,
                android.app.PendingIntent.FLAG_UPDATE_CURRENT or android.app.PendingIntent.FLAG_IMMUTABLE
            )
            session.commit(pending.intentSender)
        }
    }
}
