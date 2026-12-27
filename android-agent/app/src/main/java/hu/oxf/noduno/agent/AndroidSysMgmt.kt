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

internal fun NodunoAgentService.handleSysMgmt(ws: WebSocket, req: JSONObject) {
    val id = req.optString("id")
    val op = req.optString("op")
    val reply = JSONObject().put("id", id).put("op", op)

    when (op) {
        "lock.status" -> {
            reply.put("lock", lockJson()).put("ok", true)
        }
        "lock.apply" -> {
            val lk = req.optJSONObject("lock") ?: JSONObject()
            val wantNet = lk.optBoolean("internet_disabled", false)
            lockNet = false
            lockScreen = lk.optBoolean("screen_locked", false)
            lockInput = lk.optBoolean("input_locked", false)
            lockMonOff = lk.optBoolean("monitor_off", false)
            lockMsg = lk.optString("lock_message", "")
            applyAndroidLock()
            if (wantNet) {
                reply.put("lock", lockJson()).put("error", "Disable Internet is not supported on non-root Android devices; other lock controls were applied")
            } else {
                reply.put("lock", lockJson()).put("ok", true)
            }
        }
        "demo.start" -> {
            val demo = req.optJSONObject("demo") ?: JSONObject()
            val mode = demo.optString("mode", "window")
            if (!Settings.canDrawOverlays(this)) {
                reply.put("error", "Display Over Other Apps permission required for Screen Cast")
            } else {
                startAndroidDemoOverlay(mode == "fullscreen")
                reply.put("ok", true)
            }
        }
        "demo.frame" -> {
            val b64 = req.optString("demo_frame")
            if (b64.isNotBlank()) {
                try {
                    renderDemoBinaryFrame(Base64.decode(b64, Base64.DEFAULT))
                } catch (_: Throwable) {}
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
                val autoOpen = pop.optBoolean("auto_open", false)
                if (autoOpen && (linkURL.startsWith("https://", true) || linkURL.startsWith("http://", true))) {
                    try {
                        val openIntent = Intent(Intent.ACTION_VIEW, Uri.parse(linkURL)).apply {
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        startActivity(openIntent)
                        reply.put("popup_res", JSONObject().put("clicked", "Open").put("opened_link", true)).put("ok", true)
                    } catch (t: Throwable) {
                        reply.put("error", "Failed to open URL: ${t.message}")
                    }
                } else {
                    val errMsg = showAndroidPopup(title, msg, linkURL)
                    if (errMsg != null) {
                        reply.put("error", errMsg)
                    } else {
                        val btn = pop.optJSONArray("buttons")?.optString(0)?.ifBlank { "OK" } ?: "OK"
                        reply.put("popup_res", JSONObject().put("clicked", btn).put("opened_link", false)).put("ok", true)
                    }
                }
            }
        }
        "hw.list" -> {
            reply.put("hardware", collectAndroidHardware()).put("ok", true)
        }
        "sec.status" -> {
            reply.put("security", collectAndroidSecurityStatus()).put("ok", true)
        }
        "net.conns" -> {
            reply.put("net_conns", collectAndroidNetConns()).put("ok", true)
        }
        "logs.list" -> {
            reply.put("logs", collectAndroidLogs()).put("ok", true)
        }
        "svc.list" -> {
            reply.put("services", JSONArray()).put("ok", true)
        }
        "startup.list" -> {
            reply.put("startup", JSONArray()).put("ok", true)
        }
        "tasks.list" -> {
            reply.put("tasks", JSONArray()).put("ok", true)
        }
        "agent.config.get" -> {
            reply.put("config", JSONObject()
                .put("heartbeat_sec", 4)
                .put("monitor_sec", 5)
                .put("allow_screen", NodunoPrefs.mediaProjectionData != null)
                .put("allow_camera", ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
                .put("allow_audio", ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
            ).put("ok", true)
        }
        "agent.config.set" -> {
            reply.put("ok", true)
        }
        "agent.restart" -> {
            reply.put("ok", true)
            sendJson(ws, reply)
            Handler(Looper.getMainLooper()).postDelayed({
                try {
                    val svc = Intent(this, NodunoAgentService::class.java)
                    ContextCompat.startForegroundService(this, svc)
                } catch (_: Throwable) {}
            }, 400)
            return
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
        "media.prepare", "media.play", "media.pause", "media.resume", "media.stop", "media.seek", "media.volume", "media.mute", "media.status" -> {
            val (stateObj, err) = handleAndroidMediaOp(ws, op, req.optJSONObject("media_req"))
            if (err != null) {
                reply.put("error", err)
            } else {
                reply.put("media_state", stateObj)
                reply.put("ok", true)
            }
        }
        else -> {
            reply.put("error", "unsupported on android: $op")
        }
    }
    sendJson(ws, reply)
}


internal fun NodunoAgentService.collectAndroidHardware(): JSONObject {
    val hw = JSONObject()
    val usbArr = JSONArray()
    try {
        val um = getSystemService(Context.USB_SERVICE) as android.hardware.usb.UsbManager
        for ((_, dev) in um.deviceList) {
            usbArr.put(JSONObject()
                .put("id", "${dev.vendorId}:${dev.productId}")
                .put("name", dev.productName ?: dev.deviceName)
                .put("vendor", dev.manufacturerName ?: ""))
        }
    } catch (_: Throwable) {}
    hw.put("usb", usbArr)

    try {
        val bm = getSystemService(Context.BATTERY_SERVICE) as android.os.BatteryManager
        val pct = bm.getIntProperty(android.os.BatteryManager.BATTERY_PROPERTY_CAPACITY)
        val charging = bm.isCharging
        hw.put("battery", JSONObject()
            .put("present", pct >= 0)
            .put("percent", pct.coerceIn(0, 100))
            .put("charging", charging)
            .put("health", "good"))
    } catch (_: Throwable) {}
    return hw
}

internal fun NodunoAgentService.collectAndroidSecurityStatus(): JSONObject {
    val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)
    val ctx = this
    val details = buildString {
        append("Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})\n")
        append("Device Admin: ${if (dpm.isAdminActive(comp)) "enabled" else "disabled"}\n")
        append("Accessibility: ${if (NodunoAccessibilityService.instance != null) "enabled" else "disabled"}\n")
        append("Overlay: ${if (Settings.canDrawOverlays(ctx)) "granted" else "denied"}\n")
        append("Notifications: ${if (NotificationManagerCompat.from(ctx).areNotificationsEnabled()) "enabled" else "disabled"}")
    }
    return JSONObject()
        .put("firewall", "Android Sandbox")
        .put("av", "Google Play Protect")
        .put("updates", "Security patch ${Build.VERSION.SECURITY_PATCH}")
        .put("details", details)
}

internal fun NodunoAgentService.collectAndroidNetConns(): JSONArray {
    val arr = JSONArray()
    try {
        val ifaces = java.net.NetworkInterface.getNetworkInterfaces()
        while (ifaces != null && ifaces.hasMoreElements()) {
            val nif = ifaces.nextElement()
            if (!nif.isUp || nif.isLoopback) continue
            val addrs = nif.inetAddresses
            while (addrs.hasMoreElements()) {
                val a = addrs.nextElement()
                val ip = a.hostAddress ?: continue
                arr.put(JSONObject()
                    .put("proto", if (ip.contains(":")) "ipv6" else "ipv4")
                    .put("local", "$ip (${nif.name})")
                    .put("remote", "-")
                    .put("state", "UP"))
            }
        }
    } catch (_: Throwable) {}
    return arr
}

internal fun NodunoAgentService.collectAndroidLogs(): JSONArray {
    val arr = JSONArray()
    try {
        val p = Runtime.getRuntime().exec(arrayOf("logcat", "-d", "-t", "60", "-v", "time"))
        p.inputStream.bufferedReader().useLines { lines ->
            lines.forEach { line ->
                if (line.isNotBlank()) {
                    arr.put(JSONObject().put("source", "logcat").put("level", "info").put("message", line))
                }
            }
        }
    } catch (_: Throwable) {}
    return arr
}


@SuppressLint("MissingPermission")
internal fun NodunoAgentService.readAndroidLocation(): JSONObject {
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

internal fun NodunoAgentService.getClipboard(): String {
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

internal fun NodunoAgentService.setClipboard(text: String) {
    Handler(Looper.getMainLooper()).post {
        val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        cm.setPrimaryClip(ClipData.newPlainText("Noduno", text))
    }
}

internal fun NodunoAgentService.showAndroidPopup(title: String, msg: String, linkURL: String = ""): String? {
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

internal fun NodunoAgentService.listInstalledApps(): JSONArray {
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

internal fun NodunoAgentService.listAccessibleProcesses(): JSONArray {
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

internal fun NodunoAgentService.runAndroidNetDiag(tool: String, target: String): Pair<String, String?> {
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

