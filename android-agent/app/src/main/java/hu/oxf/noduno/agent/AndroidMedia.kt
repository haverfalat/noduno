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
import android.media.AudioAttributes
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.AudioTrack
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

internal fun NodunoAgentService.handleScreenInput(ws: WebSocket, obj: JSONObject) {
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


@SuppressLint("WrongConstant")
internal suspend fun NodunoAgentService.streamScreen(ws: WebSocket) {
    // 1. Try persistent MediaProjection + VirtualDisplay (reused across sessions without calling mp.stop()).
    var reader = persistentImageReader
    var w = persistentScreenW
    var h = persistentScreenH

    if (reader == null && NodunoPrefs.mediaProjectionData != null) {
        val code = NodunoPrefs.mediaProjectionResultCode
        val data = NodunoPrefs.mediaProjectionData
        try {
            startForegroundCompat()
        } catch (_: Throwable) {}

        synchronized(screenCaptureLock) {
            if (persistentImageReader == null && data != null) {
                try {
                    val mp: MediaProjection = activeMediaProjection ?: run {
                        val mpm = getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
                        val created = mpm.getMediaProjection(code, data) ?: return@synchronized
                        created.registerCallback(object : MediaProjection.Callback() {
                            override fun onStop() {
                                releasePersistentScreenCapture()
                                NodunoPrefs.mediaProjectionData = null
                                NodunoPrefs.mediaProjectionResultCode = 0
                            }
                        }, Handler(Looper.getMainLooper()))
                        activeMediaProjection = created
                        created
                    }
                    val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                    val dm = DisplayMetrics()
                    @Suppress("DEPRECATION")
                    wm.defaultDisplay.getRealMetrics(dm)
                    val sw = (dm.widthPixels / 2).coerceAtLeast(360)
                    val sh = (dm.heightPixels / 2).coerceAtLeast(240)
                    val r = ImageReader.newInstance(sw, sh, PixelFormat.RGBA_8888, 2)
                    val vd = mp.createVirtualDisplay(
                        "NodunoScreen", sw, sh, dm.densityDpi,
                        DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,
                        r.surface, null, Handler(Looper.getMainLooper())
                    )
                    persistentImageReader = r
                    persistentVirtualDisplay = vd
                    persistentScreenW = sw
                    persistentScreenH = sh
                } catch (_: Throwable) {
                    releasePersistentScreenCapture()
                    NodunoPrefs.mediaProjectionData = null
                    NodunoPrefs.mediaProjectionResultCode = 0
                }
            }
            reader = persistentImageReader
            w = persistentScreenW
            h = persistentScreenH
        }
    }

    if (reader != null && w > 0 && h > 0) {
        val activeReader = reader!!
        val out = ByteArrayOutputStream()
        while (currentCoroutineContext().isActive && persistentImageReader === activeReader) {
            val img = try { activeReader.acquireLatestImage() } catch (_: Throwable) { null }
            if (img != null) {
                try {
                    val plane = img.planes[0]
                    val rowStride = plane.rowStride
                    val pixelStride = plane.pixelStride
                    val rowPadding = rowStride - pixelStride * w
                    val bmp = Bitmap.createBitmap(w + rowPadding / pixelStride, h, Bitmap.Config.ARGB_8888)
                    bmp.copyPixelsFromBuffer(plane.buffer)
                    val cropped = Bitmap.createBitmap(bmp, 0, 0, w, h)
                    out.reset()
                    cropped.compress(Bitmap.CompressFormat.JPEG, 70, out)
                    bmp.recycle()
                    cropped.recycle()
                    sendMediaV2Frame(ws, w, h, out.toByteArray())
                } catch (_: Throwable) {
                } finally {
                    try { img.close() } catch (_: Throwable) {}
                }
            }
            delay(66) // ~15 fps
        }
        return
    }

    // 2. Fallback: Android 11+ AccessibilityService.takeScreenshot() (no MediaProjection dialog, survives reboots).
    val acc = NodunoAccessibilityService.instance
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && acc != null) {
        val out = ByteArrayOutputStream()
        while (currentCoroutineContext().isActive) {
            val curAcc = NodunoAccessibilityService.instance ?: break
            val bmpDef = CompletableDeferred<Bitmap?>()
            curAcc.captureScreenBitmap { bmpDef.complete(it) }
            val bmp = withTimeoutOrNull(3000L) { bmpDef.await() }
            if (bmp != null) {
                try {
                    val tw = (bmp.width / 2).coerceAtLeast(360)
                    val th = (bmp.height / 2).coerceAtLeast(240)
                    val scaled = Bitmap.createScaledBitmap(bmp, tw, th, true)
                    out.reset()
                    scaled.compress(Bitmap.CompressFormat.JPEG, 65, out)
                    if (scaled !== bmp) scaled.recycle()
                    bmp.recycle()
                    sendMediaV2Frame(ws, tw, th, out.toByteArray())
                } catch (_: Throwable) {
                    try { bmp.recycle() } catch (_: Throwable) {}
                }
            }
            delay(650) // ~1.5 fps within Android Accessibility screenshot rate limit
        }
        return
    }

    sendJson(ws, JSONObject().put("kind", "error").put("error", "Enable Noduno Accessibility Service (unattended view) or grant Screen Capture once on the Android device"))
}

internal fun NodunoAgentService.sendMediaV2Frame(ws: WebSocket, w: Int, h: Int, jpeg: ByteArray) {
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

internal fun NodunoAgentService.sendCameraList(ws: WebSocket) {
    val arr = JSONArray()
    if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
        sendJson(ws, JSONObject()
            .put("kind", "error")
            .put("error", "Camera permission not granted on Android device"))
        return
    }
    try {
        val cm = getSystemService(Context.CAMERA_SERVICE) as CameraManager
        for (id in cm.cameraIdList) {
            val label = try {
                val chars = cm.getCameraCharacteristics(id)
                when (chars.get(CameraCharacteristics.LENS_FACING)) {
                    CameraCharacteristics.LENS_FACING_BACK -> "Back camera ($id)"
                    CameraCharacteristics.LENS_FACING_FRONT -> "Front camera ($id)"
                    CameraCharacteristics.LENS_FACING_EXTERNAL -> "External camera ($id)"
                    else -> "Camera $id"
                }
            } catch (_: Throwable) {
                "Camera $id"
            }
            arr.put(JSONObject()
                .put("id", id)
                .put("name", label)
                .put("status", "available"))
        }
    } catch (t: Throwable) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Camera list failed: ${t.message}"))
        return
    }
    sendJson(ws, JSONObject().put("kind", "list").put("devices", arr))
}

@SuppressLint("MissingPermission")
internal suspend fun NodunoAgentService.streamCamera(ws: WebSocket, requestedID: String = "") {
    if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Camera permission not granted on Android device"))
        return
    }
    val cm = getSystemService(Context.CAMERA_SERVICE) as CameraManager
    val camId = when {
        requestedID.isNotBlank() && cm.cameraIdList.contains(requestedID) -> requestedID
        else -> cm.cameraIdList.firstOrNull()
    } ?: run {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "No camera available on this device"))
        return
    }
    val reader = ImageReader.newInstance(640, 480, ImageFormat.JPEG, 2)
    reader.setOnImageAvailableListener({ r ->
        try {
            val img = r.acquireLatestImage() ?: return@setOnImageAvailableListener
            val buf = img.planes[0].buffer
            val bytes = ByteArray(buf.remaining())
            buf.get(bytes)
            img.close()
            sendMediaV2Frame(ws, 640, 480, bytes)
        } catch (_: Throwable) {}
    }, Handler(Looper.getMainLooper()))

    val devDef = CompletableDeferred<CameraDevice?>()
    try {
        cm.openCamera(camId, object : CameraDevice.StateCallback() {
            override fun onOpened(camera: CameraDevice) { devDef.complete(camera) }
            override fun onDisconnected(camera: CameraDevice) { camera.close(); devDef.complete(null) }
            override fun onError(camera: CameraDevice, error: Int) { camera.close(); devDef.complete(null) }
        }, Handler(Looper.getMainLooper()))
    } catch (t: Throwable) {
        reader.close()
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Failed to open camera $camId: ${t.message}"))
        return
    }

    val dev = devDef.await() ?: run {
        reader.close()
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Camera $camId could not be opened"))
        return
    }
    try {
        val req = dev.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
            addTarget(reader.surface)
        }
        @Suppress("DEPRECATION")
        dev.createCaptureSession(listOf(reader.surface), object : CameraCaptureSession.StateCallback() {
            override fun onConfigured(session: CameraCaptureSession) {
                try {
                    session.setRepeatingRequest(req.build(), null, null)
                } catch (_: Throwable) {}
            }
            override fun onConfigureFailed(session: CameraCaptureSession) {
                sendJson(ws, JSONObject().put("kind", "error").put("error", "Camera $camId session configuration failed"))
            }
        }, Handler(Looper.getMainLooper()))
        while (currentCoroutineContext().isActive) {
            delay(500)
        }
    } catch (t: Throwable) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Camera $camId error: ${t.message}"))
    } finally {
        try { dev.close() } catch (_: Throwable) {}
        try { reader.close() } catch (_: Throwable) {}
    }
}

@SuppressLint("MissingPermission")
internal suspend fun NodunoAgentService.streamAudio(ws: WebSocket, requestedRate: Int = 16000) {
    if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "Microphone permission not granted on Android device"))
        return
    }
    val rate = when {
        requestedRate >= 48000 -> 48000
        requestedRate >= 44100 -> 44100
        requestedRate >= 24000 -> 24000
        else -> 16000
    }
    val minBuf = AudioRecord.getMinBufferSize(rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
    if (minBuf <= 0) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "AudioRecord unsupported for $rate Hz"))
        return
    }
    val rec = try {
        AudioRecord(MediaRecorder.AudioSource.MIC, rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, minBuf * 2)
    } catch (t: Throwable) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "AudioRecord init failed: ${t.message}"))
        return
    }
    if (rec.state != AudioRecord.STATE_INITIALIZED) {
        rec.release()
        sendJson(ws, JSONObject().put("kind", "error").put("error", "AudioRecord failed to initialize"))
        return
    }
    rec.startRecording()
    val buf = ByteArray(minBuf)
    try {
        while (currentCoroutineContext().isActive) {
            val n = rec.read(buf, 0, buf.size)
            if (n > 0) {
                var sumSq = 0.0
                val samples = n / 2
                for (i in 0 until samples) {
                    val lo = buf[i * 2].toInt() and 0xFF
                    val hi = buf[i * 2 + 1].toInt()
                    val s = ((hi shl 8) or lo).toShort().toDouble() / 32768.0
                    sumSq += s * s
                }
                val rms = if (samples > 0) kotlin.math.sqrt(sumSq / samples) else 0.0
                val b64 = Base64.encodeToString(buf.copyOf(n), Base64.NO_WRAP)
                sendJson(ws, JSONObject()
                    .put("kind", "audio")
                    .put("format", "pcm16")
                    .put("sample_rate", rate)
                    .put("channels", 1)
                    .put("level", rms)
                    .put("data", b64))
            }
        }
    } catch (_: Throwable) {
    } finally {
        try { rec.stop() } catch (_: Throwable) {}
        try { rec.release() } catch (_: Throwable) {}
    }
}

internal fun NodunoAgentService.startTalkTrack(ws: WebSocket, requestedRate: Int = 24000): AudioTrack? {
    val rate = when {
        requestedRate >= 48000 -> 48000
        requestedRate >= 44100 -> 44100
        requestedRate >= 24000 -> 24000
        else -> 16000
    }
    val minBuf = AudioTrack.getMinBufferSize(rate, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT)
    if (minBuf <= 0) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "AudioTrack unsupported for $rate Hz"))
        return null
    }
    return try {
        val attrs = AudioAttributes.Builder()
            .setUsage(AudioAttributes.USAGE_MEDIA)
            .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
            .build()
        val fmt = AudioFormat.Builder()
            .setSampleRate(rate)
            .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
            .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
            .build()
        val track = AudioTrack.Builder()
            .setAudioAttributes(attrs)
            .setAudioFormat(fmt)
            .setBufferSizeInBytes(minBuf * 4)
            .setTransferMode(AudioTrack.MODE_STREAM)
            .build()
        track.play()
        track
    } catch (t: Throwable) {
        sendJson(ws, JSONObject().put("kind", "error").put("error", "AudioTrack init failed: ${t.message}"))
        null
    }
}

private object AndroidManagedPlayer {
    @Volatile var active = false
    @Volatile var playing = false
    @Volatile var ended = false
    @Volatile var kind = "video"
    @Volatile var source = ""
    @Volatile var title = ""
    @Volatile var mode = "fullscreen_locked"
    @Volatile var keepOpen = true
    @Volatile var loop = false
    @Volatile var volume = 80
    @Volatile var muted = false
    @Volatile var durationSec = 0.0
    @Volatile var player: android.media.MediaPlayer? = null
    @Volatile var videoOverlay: android.view.View? = null
    @Volatile var videoView: android.widget.VideoView? = null

    fun toJson(): JSONObject {
        var pos = 0.0
        var dur = durationSec
        try {
            val vv = videoView
            val mp = player
            if (vv != null && active) {
                pos = vv.currentPosition / 1000.0
                if (vv.duration > 0) dur = vv.duration / 1000.0
            } else if (mp != null && active) {
                pos = mp.currentPosition / 1000.0
                if (mp.duration > 0) dur = mp.duration / 1000.0
            }
        } catch (_: Throwable) {}
        return JSONObject().apply {
            put("active", active)
            put("kind", kind)
            put("source", source)
            put("title", title)
            put("mode", mode)
            put("playing", playing)
            put("ended", ended)
            put("keep_open_at_end", keepOpen)
            put("loop", loop)
            put("volume", volume)
            put("muted", muted)
            put("position_sec", pos)
            put("duration_sec", dur)
        }
    }
}

internal fun NodunoAgentService.handleAndroidMediaOp(op: String, req: JSONObject?): Pair<JSONObject, String?> {
    val mainHandler = Handler(Looper.getMainLooper())
    fun applyVol() {
        val v = if (AndroidManagedPlayer.muted) 0f else (AndroidManagedPlayer.volume.coerceIn(0, 100) / 100f)
        try { AndroidManagedPlayer.player?.setVolume(v, v) } catch (_: Throwable) {}
    }
    fun stopAll() {
        AndroidManagedPlayer.active = false
        AndroidManagedPlayer.playing = false
        AndroidManagedPlayer.ended = false
        val mp = AndroidManagedPlayer.player
        AndroidManagedPlayer.player = null
        try { mp?.stop() } catch (_: Throwable) {}
        try { mp?.release() } catch (_: Throwable) {}
        val ov = AndroidManagedPlayer.videoOverlay
        AndroidManagedPlayer.videoOverlay = null
        AndroidManagedPlayer.videoView = null
        if (ov != null) {
            mainHandler.post {
                try {
                    val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                    wm.removeView(ov)
                } catch (_: Throwable) {}
            }
        }
    }

    return when (op) {
        "media.status" -> AndroidManagedPlayer.toJson() to null
        "media.stop" -> {
            stopAll()
            AndroidManagedPlayer.toJson() to null
        }
        "media.pause" -> {
            if (!AndroidManagedPlayer.active) return AndroidManagedPlayer.toJson() to "no active playback"
            mainHandler.post {
                try { AndroidManagedPlayer.videoView?.pause() } catch (_: Throwable) {}
                try { AndroidManagedPlayer.player?.pause() } catch (_: Throwable) {}
            }
            AndroidManagedPlayer.playing = false
            AndroidManagedPlayer.toJson() to null
        }
        "media.resume" -> {
            if (!AndroidManagedPlayer.active) return AndroidManagedPlayer.toJson() to "no active playback"
            mainHandler.post {
                try { AndroidManagedPlayer.videoView?.start() } catch (_: Throwable) {}
                try { AndroidManagedPlayer.player?.start() } catch (_: Throwable) {}
            }
            AndroidManagedPlayer.playing = true
            AndroidManagedPlayer.ended = false
            AndroidManagedPlayer.toJson() to null
        }
        "media.seek" -> {
            if (!AndroidManagedPlayer.active) return AndroidManagedPlayer.toJson() to "no active playback"
            val absSec = req?.optDouble("seek_sec", 0.0) ?: 0.0
            val deltaSec = req?.optDouble("seek_delta_sec", 0.0) ?: 0.0
            mainHandler.post {
                try {
                    val vv = AndroidManagedPlayer.videoView
                    val mp = AndroidManagedPlayer.player
                    val curMs = vv?.currentPosition ?: mp?.currentPosition ?: 0
                    val targetMs = if (deltaSec != 0.0) (curMs + (deltaSec * 1000).toInt()).coerceAtLeast(0)
                    else (absSec * 1000).toInt().coerceAtLeast(0)
                    vv?.seekTo(targetMs)
                    mp?.seekTo(targetMs)
                } catch (_: Throwable) {}
            }
            AndroidManagedPlayer.toJson() to null
        }
        "media.volume" -> {
            AndroidManagedPlayer.volume = (req?.optInt("volume", 80) ?: 80).coerceIn(0, 100)
            applyVol()
            AndroidManagedPlayer.toJson() to null
        }
        "media.mute" -> {
            AndroidManagedPlayer.muted = req?.optBoolean("muted", false) ?: false
            applyVol()
            AndroidManagedPlayer.toJson() to null
        }
        "media.play" -> {
            val src = req?.optString("source")?.trim() ?: ""
            if (src.isEmpty()) return AndroidManagedPlayer.toJson() to "media source is required"
            stopAll()
            val kind = req?.optString("kind")?.ifBlank { "video" } ?: "video"
            val mode = req?.optString("mode")?.ifBlank { "fullscreen_locked" } ?: "fullscreen_locked"
            val keepOpen = req?.optBoolean("keep_open_at_end", true) ?: true
            val loop = req?.optBoolean("loop", false) ?: false
            val vol = (req?.optInt("volume", 80) ?: 80).coerceIn(0, 100)
            val muted = req?.optBoolean("muted", false) ?: false
            val title = req?.optString("title")?.ifBlank { src.substringAfterLast('/') } ?: src

            AndroidManagedPlayer.kind = kind
            AndroidManagedPlayer.source = src
            AndroidManagedPlayer.title = title
            AndroidManagedPlayer.mode = mode
            AndroidManagedPlayer.keepOpen = keepOpen
            AndroidManagedPlayer.loop = loop
            AndroidManagedPlayer.volume = vol
            AndroidManagedPlayer.muted = muted
            AndroidManagedPlayer.ended = false
            AndroidManagedPlayer.durationSec = 0.0

            val isRemoteURL = src.startsWith("http://") || src.startsWith("https://")
            val localFile = if (!isRemoteURL) File(src) else null
            if (localFile != null && !localFile.exists()) {
                return AndroidManagedPlayer.toJson() to "Media file not found on Android: $src"
            }
            val uri = if (isRemoteURL) Uri.parse(src) else Uri.fromFile(localFile!!)

            if (kind == "audio") {
                try {
                    val mp = android.media.MediaPlayer()
                    mp.setAudioAttributes(
                        AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_MEDIA)
                            .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                            .build()
                    )
                    if (isRemoteURL) {
                        mp.setDataSource(this, uri)
                    } else {
                        mp.setDataSource(localFile!!.absolutePath)
                    }
                    mp.isLooping = loop
                    mp.setOnPreparedListener { p ->
                        AndroidManagedPlayer.durationSec = if (p.duration > 0) p.duration / 1000.0 else 0.0
                        applyVol()
                        p.start()
                        AndroidManagedPlayer.active = true
                        AndroidManagedPlayer.playing = true
                    }
                    mp.setOnCompletionListener {
                        if (!loop) {
                            AndroidManagedPlayer.playing = false
                            AndroidManagedPlayer.ended = true
                            if (!keepOpen) stopAll()
                        }
                    }
                    mp.setOnErrorListener { _, _, _ ->
                        stopAll()
                        true
                    }
                    AndroidManagedPlayer.player = mp
                    AndroidManagedPlayer.active = true
                    AndroidManagedPlayer.playing = true
                    mp.prepareAsync()
                    AndroidManagedPlayer.toJson() to null
                } catch (t: Throwable) {
                    stopAll()
                    AndroidManagedPlayer.toJson() to "Android audio playback failed: ${t.message}"
                }
            } else {
                if (!Settings.canDrawOverlays(this)) {
                    return AndroidManagedPlayer.toJson() to "Grant 'Display over other apps' on Android for managed video playback"
                }
                val started = CompletableDeferred<String?>()
                mainHandler.post {
                    try {
                        val isFullscreen = mode == "fullscreen" || mode == "fullscreen_locked"
                        val isLocked = mode == "fullscreen_locked" || mode == "windowed_locked"
                        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
                        val dm = resources.displayMetrics
                        val box = android.widget.FrameLayout(this).apply {
                            setBackgroundColor(Color.BLACK)
                            if (isLocked) {
                                isFocusable = true
                                isFocusableInTouchMode = true
                                setOnKeyListener { _, keyCode, _ ->
                                    keyCode == android.view.KeyEvent.KEYCODE_BACK || keyCode == android.view.KeyEvent.KEYCODE_ESCAPE
                                }
                            }
                        }
                        val vv = android.widget.VideoView(this).apply {
                            keepScreenOn = true
                            // Ensure SurfaceView actually renders on top of TYPE_APPLICATION_OVERLAY on TVs and phones.
                            setZOrderMediaOverlay(true)
                            setZOrderOnTop(true)
                            layoutParams = android.widget.FrameLayout.LayoutParams(
                                android.widget.FrameLayout.LayoutParams.MATCH_PARENT,
                                android.widget.FrameLayout.LayoutParams.MATCH_PARENT,
                                Gravity.CENTER
                            )
                            setVideoURI(uri)
                            setOnPreparedListener { mp ->
                                AndroidManagedPlayer.player = mp
                                mp.isLooping = loop
                                try {
                                    mp.setScreenOnWhilePlaying(true)
                                    mp.setAudioAttributes(
                                        AudioAttributes.Builder()
                                            .setUsage(AudioAttributes.USAGE_MEDIA)
                                            .setContentType(AudioAttributes.CONTENT_TYPE_MOVIE)
                                            .build()
                                    )
                                } catch (_: Throwable) {}
                                AndroidManagedPlayer.durationSec = if (mp.duration > 0) mp.duration / 1000.0 else 0.0
                                applyVol()
                                start()
                                AndroidManagedPlayer.active = true
                                AndroidManagedPlayer.playing = true
                            }
                            setOnCompletionListener {
                                if (!loop) {
                                    AndroidManagedPlayer.playing = false
                                    AndroidManagedPlayer.ended = true
                                    if (!keepOpen) stopAll()
                                }
                            }
                            setOnErrorListener { _, _, _ ->
                                if (keepOpen) {
                                    AndroidManagedPlayer.playing = false
                                } else {
                                    stopAll()
                                }
                                true
                            }
                        }
                        box.addView(vv)
                        if (!isLocked) {
                            val closeBtn = android.widget.TextView(this).apply {
                                text = "✕"
                                textSize = 18f
                                setTextColor(Color.WHITE)
                                setBackgroundColor(Color.parseColor("#AA000000"))
                                setPadding(22, 10, 22, 10)
                                setOnClickListener { stopAll() }
                            }
                            box.addView(
                                closeBtn,
                                android.widget.FrameLayout.LayoutParams(
                                    android.widget.FrameLayout.LayoutParams.WRAP_CONTENT,
                                    android.widget.FrameLayout.LayoutParams.WRAP_CONTENT,
                                    Gravity.TOP or Gravity.END
                                ).apply { setMargins(0, 12, 12, 0) }
                            )
                        }
                        val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O)
                            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
                        else @Suppress("DEPRECATION") WindowManager.LayoutParams.TYPE_PHONE
                        val flags = if (isFullscreen) {
                            WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON or
                                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or
                                WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS or
                                WindowManager.LayoutParams.FLAG_FULLSCREEN
                        } else {
                            WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON or
                                (if (isLocked) 0 else WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE)
                        }
                        val winW = if (isFullscreen) WindowManager.LayoutParams.MATCH_PARENT else (dm.widthPixels * 0.78).toInt().coerceAtLeast(320)
                        val winH = if (isFullscreen) WindowManager.LayoutParams.MATCH_PARENT else (winW * 9 / 16).coerceAtMost((dm.heightPixels * 0.78).toInt())
                        val lp = WindowManager.LayoutParams(
                            winW,
                            winH,
                            type,
                            flags,
                            PixelFormat.TRANSLUCENT
                        )
                        if (isFullscreen && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                            lp.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
                        }
                        wm.addView(box, lp)
                        if (isLocked) box.requestFocus()
                        AndroidManagedPlayer.videoOverlay = box
                        AndroidManagedPlayer.videoView = vv
                        AndroidManagedPlayer.active = true
                        AndroidManagedPlayer.playing = true
                        started.complete(null)
                    } catch (t: Throwable) {
                        stopAll()
                        started.complete("Android video overlay failed: ${t.message}")
                    }
                }
                val err = runBlocking { withTimeoutOrNull(4000L) { started.await() } }
                AndroidManagedPlayer.toJson() to err
            }
        }
        else -> AndroidManagedPlayer.toJson() to "unsupported media op: $op"
    }
}

