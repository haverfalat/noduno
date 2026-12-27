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
        @Volatile var presenceOnline: Boolean = false
        @Volatile var lastConnError: String = ""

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
    internal val http = OkHttpClient.Builder()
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
    internal val mediaSeq = AtomicInteger(1)

    @Volatile internal var lockScreen = false
    @Volatile internal var lockInput = false
    @Volatile internal var lockNet = false
    @Volatile internal var lockMonOff = false
    @Volatile internal var lockMsg = ""
    internal var lockOverlayView: LinearLayout? = null
    internal var demoOverlayView: android.widget.ImageView? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null
    internal var dragStartX = 0f
    internal var dragStartY = 0f
    internal var dragStartAt = 0L
    internal var lastInputErrAt = 0L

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
        scope.cancel()
        releasePersistentScreenCapture()
        stopActiveTalkTrack()
        handleAndroidMediaOp(null, "media.stop", null)
        stopAndroidDemoOverlayUI()
        clearLockOverlay()
        NodunoAccessibilityService.inputLocked = false
        releaseLocks()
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

    internal fun startForegroundCompat() {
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
        // 0. Sync machine metadata (version, OS, CPU, RAM) on startup so APK upgrades show the new version immediately.
        scope.launch {
            try { sendMachineInfo() } catch (_: Throwable) {}
        }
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

        // Live CPU % (via /proc/stat delta with cpufreq fallback for Android 8+ SELinux restrictions)
        var cpuPct = 0.0
        try {
            val statLine = File("/proc/stat").bufferedReader().use { it.readLine() }
            if (statLine != null && statLine.startsWith("cpu ")) {
                val parts = statLine.trim().split(Regex("\\s+")).drop(1).mapNotNull { it.toLongOrNull() }
                if (parts.size >= 4) {
                    val idle = parts[3] + (parts.getOrNull(4) ?: 0L)
                    val total = parts.sum()
                    if (prevCpuTotal >= 0 && total > prevCpuTotal) {
                        val dt = total - prevCpuTotal
                        val di = idle - prevCpuIdle
                        cpuPct = (((dt - di).toDouble() / dt.toDouble()) * 100.0).coerceIn(0.0, 100.0)
                    }
                    prevCpuTotal = total
                    prevCpuIdle = idle
                }
            }
        } catch (_: Throwable) {
            try {
                val cur = File("/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq").readText().trim().toDoubleOrNull()
                val maxF = File("/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq").readText().trim().toDoubleOrNull()
                if (cur != null && maxF != null && maxF > 0) {
                    cpuPct = ((cur / maxF) * 100.0).coerceIn(0.0, 100.0)
                }
            } catch (_: Throwable) {}
        }

        // Live Network RX/TX B/s via Android TrafficStats
        var netRxBps = 0L
        var netTxBps = 0L
        try {
            val nowMs = SystemClock.elapsedRealtime()
            val rx = android.net.TrafficStats.getTotalRxBytes()
            val tx = android.net.TrafficStats.getTotalTxBytes()
            if (rx >= 0 && tx >= 0 && prevNetRxBytes >= 0 && nowMs > prevNetSampleMs) {
                val dtSec = (nowMs - prevNetSampleMs).toDouble() / 1000.0
                if (dtSec > 0.1) {
                    netRxBps = ((rx - prevNetRxBytes).coerceAtLeast(0L) / dtSec).toLong()
                    netTxBps = ((tx - prevNetTxBytes).coerceAtLeast(0L) / dtSec).toLong()
                }
            }
            if (rx >= 0 && tx >= 0) {
                prevNetRxBytes = rx
                prevNetTxBytes = tx
                prevNetSampleMs = nowMs
            }
        } catch (_: Throwable) {}

        // Live Battery %, Charging, and Temperature
        var batteryPct = -1
        var batteryCharging = false
        var tempC = 0.0
        try {
            val bm = getSystemService(Context.BATTERY_SERVICE) as android.os.BatteryManager
            val cap = bm.getIntProperty(android.os.BatteryManager.BATTERY_PROPERTY_CAPACITY)
            if (cap in 0..100) batteryPct = cap
            batteryCharging = bm.isCharging
            val battIntent = registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
            if (battIntent != null) {
                if (batteryPct < 0) {
                    val lvl = battIntent.getIntExtra(android.os.BatteryManager.EXTRA_LEVEL, -1)
                    val scl = battIntent.getIntExtra(android.os.BatteryManager.EXTRA_SCALE, -1)
                    if (lvl >= 0 && scl > 0) batteryPct = (lvl * 100) / scl
                }
                val tTenths = battIntent.getIntExtra(android.os.BatteryManager.EXTRA_TEMPERATURE, 0)
                if (tTenths > 0) tempC = tTenths / 10.0
            }
        } catch (_: Throwable) {}

        val activeProcs = try { am.runningAppProcesses?.size ?: 1 } catch (_: Throwable) { 1 }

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
            put("LockState", lockJson())
            put("demo_active", demoOverlayView != null)
            put("Metrics", JSONObject().apply {
                put("cpu_pct", cpuPct)
                put("mem_pct", memPct)
                put("disk_pct", diskPct)
                put("net_rx_bps", netRxBps)
                put("net_tx_bps", netTxBps)
                if (batteryPct >= 0) put("battery_pct", batteryPct)
                put("battery_charging", batteryCharging)
                if (tempC > 0) put("temp_c", tempC)
                put("uptime_sec", SystemClock.elapsedRealtime() / 1000L)
                put("active_procs", activeProcs)
                put("connected_users", 1)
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

    private fun sendMachineInfo() {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) return
        val am = getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        val mi = ActivityManager.MemoryInfo()
        am.getMemoryInfo(mi)
        val rawAbi = Build.SUPPORTED_ABIS.firstOrNull() ?: "arm64"
        val goArch = if (rawAbi.contains("x86_64")) "amd64" else "arm64"
        val payload = JSONObject().apply {
            put("UID", NodunoPrefs.uid(this@NodunoAgentService))
            put("Host", "${Build.MANUFACTURER} ${Build.MODEL}")
            put("OS", "android")
            put("Arch", goArch)
            put("CPUs", Runtime.getRuntime().availableProcessors())
            put("Memory", mi.totalMem)
            put("Username", "android")
            put("Version", BuildConfig.VERSION_NAME)
        }
        val req = Request.Builder()
            .url("$server/agent/machine")
            .header("Authorization", "Bearer $token")
            .post(payload.toString().toRequestBody(jsonMedia))
            .build()
        http.newCall(req).execute().use { _ -> }
    }

    private suspend fun connectPresence() {
        val server = NodunoPrefs.server(this)
        val token = NodunoPrefs.token(this)
        if (server.isBlank() || token.isBlank()) {
            presenceOnline = false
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
                presenceOnline = true
                lastConnError = ""
                webSocket.send(ByteString.EMPTY)
            }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                presenceOnline = false
                if (reason.isNotBlank()) lastConnError = "closed ($code): $reason"
                done.complete(Unit)
            }
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                presenceOnline = false
                lastConnError = if (response != null) "HTTP ${response.code}" else (t.message ?: "connection failed")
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
                        sendJson(webSocket, errObj)
                    } else {
                        screenJob = scope.launch { streamScreen(webSocket) }
                    }
                } else if (kind == "camera") {
                    sendCameraList(webSocket)
                }
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                ndp2Sockets.add(webSocket)
                val raw = bytes.toByteArray()
                val frame = Ndp2Frame.decode(raw) ?: return
                if (frame.type == Ndp2Frame.MSG_PING) {
                    val pong = Ndp2Frame.encode(Ndp2Frame.MSG_PONG, 0, frame.seq, ByteArray(0))
                    webSocket.send(ByteString.of(*pong))
                    return
                }
                if (frame.type == Ndp2Frame.MSG_STREAM_CHUNK) {
                    renderDemoBinaryFrame(frame.payload)
                    return
                }
                if ((frame.flags.toInt() and Ndp2Frame.FLAG_JSON.toInt()) != 0) {
                    handleJsonFrame(webSocket, kind, String(frame.payload, Charsets.UTF_8),
                        startCam = { devId -> cameraJob?.cancel(); cameraJob = scope.launch { streamCamera(webSocket, devId) } },
                        stopCam = { cameraJob?.cancel() },
                        startAudio = { rate -> audioJob?.cancel(); audioJob = scope.launch { streamAudio(webSocket, rate) } },
                        stopAudio = { audioJob?.cancel() },
                        startTalk = { rate -> startActiveTalkTrack(webSocket, rate) },
                        writeTalk = { pcm -> enqueueTalkPCM(pcm) },
                        stopTalk = { stopActiveTalkTrack() },
                        termProc = termProc
                    )
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                handleJsonFrame(webSocket, kind, text,
                    startCam = { devId -> cameraJob?.cancel(); cameraJob = scope.launch { streamCamera(webSocket, devId) } },
                    stopCam = { cameraJob?.cancel() },
                    startAudio = { rate -> audioJob?.cancel(); audioJob = scope.launch { streamAudio(webSocket, rate) } },
                    stopAudio = { audioJob?.cancel() },
                    startTalk = { rate -> startActiveTalkTrack(webSocket, rate) },
                    writeTalk = { pcm -> enqueueTalkPCM(pcm) },
                    stopTalk = { stopActiveTalkTrack() },
                    termProc = termProc
                )
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                ndp2Sockets.remove(webSocket)
                cleanupFileSession(webSocket)
                if (kind == "sysmgmt") cleanupMediaSession(webSocket)
                screenJob?.cancel()
                cameraJob?.cancel()
                audioJob?.cancel()
                if (kind == "audio") stopActiveTalkTrack()
                termJob?.cancel()
                termProc?.destroy()
                closed.complete(Unit)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                ndp2Sockets.remove(webSocket)
                cleanupFileSession(webSocket)
                if (kind == "sysmgmt") cleanupMediaSession(webSocket)
                screenJob?.cancel()
                cameraJob?.cancel()
                audioJob?.cancel()
                if (kind == "audio") stopActiveTalkTrack()
                termJob?.cancel()
                termProc?.destroy()
                closed.complete(Unit)
            }
        }
        wsHttp.newWebSocket(req, listener)
        runBlocking { closed.await() }
    }

    internal val ndp2Sockets = java.util.Collections.newSetFromMap(java.util.concurrent.ConcurrentHashMap<WebSocket, Boolean>())

    private fun handleJsonFrame(
        ws: WebSocket,
        kind: String,
        text: String,
        startCam: (String) -> Unit,
        stopCam: () -> Unit,
        startAudio: (Int) -> Unit,
        stopAudio: () -> Unit,
        startTalk: (Int) -> Unit,
        writeTalk: (ByteArray) -> Unit,
        stopTalk: () -> Unit,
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
                    when (obj.optString("kind").ifBlank { obj.optString("op") }) {
                        "list" -> sendCameraList(ws)
                        "start" -> startCam(obj.optString("device"))
                        "stop" -> stopCam()
                    }
                }
                "audio" -> {
                    when (obj.optString("kind").ifBlank { obj.optString("op") }) {
                        "start" -> startAudio(obj.optInt("sample_rate", 16000))
                        "stop" -> stopAudio()
                        "talk_start" -> startTalk(obj.optInt("sample_rate", 24000))
                        "talk_data" -> {
                            val b64 = obj.optString("data")
                            if (b64.isNotBlank()) {
                                writeTalk(Base64.decode(b64, Base64.DEFAULT))
                            }
                        }
                        "talk_stop" -> stopTalk()
                    }
                }
            }
        } catch (_: Throwable) {}
    }

    internal fun sendJson(ws: WebSocket, obj: JSONObject) {
        val text = obj.toString()
        if (ndp2Sockets.contains(ws)) {
            val encoded = Ndp2Frame.encodeJson(text)
            ws.send(ByteString.of(*encoded))
        } else {
            ws.send(text)
        }
    }

    @Volatile internal var activeMediaProjection: MediaProjection? = null
    @Volatile internal var persistentVirtualDisplay: VirtualDisplay? = null
    @Volatile internal var persistentImageReader: ImageReader? = null
    @Volatile internal var persistentScreenW: Int = 0
    @Volatile internal var persistentScreenH: Int = 0
    internal val screenCaptureLock = Any()

    internal fun releasePersistentScreenCapture() {
        synchronized(screenCaptureLock) {
            try { persistentVirtualDisplay?.release() } catch (_: Throwable) {}
            persistentVirtualDisplay = null
            try { persistentImageReader?.close() } catch (_: Throwable) {}
            persistentImageReader = null
            try { activeMediaProjection?.stop() } catch (_: Throwable) {}
            activeMediaProjection = null
            persistentScreenW = 0
            persistentScreenH = 0
        }
    }
    @Volatile internal var activeTalkTrack: android.media.AudioTrack? = null
    @Volatile internal var talkWriterJob: Job? = null
    private val talkQueue = java.util.concurrent.LinkedBlockingQueue<ByteArray>(40)

    internal fun startActiveTalkTrack(ws: WebSocket, rate: Int) {
        stopActiveTalkTrack()
        val track = startTalkTrack(ws, rate) ?: return
        activeTalkTrack = track
        talkQueue.clear()
        talkWriterJob = scope.launch(Dispatchers.IO) {
            while (isActive && activeTalkTrack === track) {
                val pcm = try {
                    talkQueue.poll(100, TimeUnit.MILLISECONDS)
                } catch (_: InterruptedException) {
                    break
                } ?: continue
                try {
                    track.write(pcm, 0, pcm.size, android.media.AudioTrack.WRITE_BLOCKING)
                } catch (_: Throwable) {
                    break
                }
            }
        }
    }

    internal fun enqueueTalkPCM(pcm: ByteArray) {
        if (activeTalkTrack == null || pcm.isEmpty()) return
        if (!talkQueue.offer(pcm)) {
            talkQueue.poll()
            talkQueue.offer(pcm)
        }
    }

    internal fun stopActiveTalkTrack() {
        val job = talkWriterJob
        talkWriterJob = null
        job?.cancel()
        talkQueue.clear()
        val t = activeTalkTrack
        activeTalkTrack = null
        if (t != null) {
            try { t.pause() } catch (_: Throwable) {}
            try { t.flush() } catch (_: Throwable) {}
            try { t.stop() } catch (_: Throwable) {}
            try { t.release() } catch (_: Throwable) {}
        }
    }
    @Volatile internal var lastNotifiedUpdateVersion: String = ""
    private var prevNetRxBytes: Long = -1L
    private var prevNetTxBytes: Long = -1L
    private var prevNetSampleMs: Long = 0L
    private var prevCpuTotal: Long = -1L
    private var prevCpuIdle: Long = -1L
}
