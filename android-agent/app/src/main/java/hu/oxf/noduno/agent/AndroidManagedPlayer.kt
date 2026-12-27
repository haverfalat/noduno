package hu.oxf.noduno.agent

import android.content.Context
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.SurfaceTexture
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.Gravity
import android.view.MotionEvent
import android.view.Surface
import android.view.TextureView
import android.view.WindowManager
import android.widget.FrameLayout
import android.widget.TextView
import okhttp3.WebSocket
import org.json.JSONObject
import java.io.File
import java.util.concurrent.FutureTask
import java.util.concurrent.TimeUnit

internal fun isStagedMedia(path: String) = Regex("noduno-media-[a-f0-9]{32}\\.[a-zA-Z0-9]{1,12}").matches(path)

private val main = Handler(Looper.getMainLooper())
private var current: ManagedPlayer? = null

internal fun cleanupMediaSession(socket: WebSocket) {
    main.post { current?.takeIf { it.owner === socket }?.close() }
}

internal fun NodunoAgentService.handleAndroidMediaOp(socket: WebSocket?, op: String, req: JSONObject?): Pair<JSONObject, String?> {
    val action = FutureTask {
        val args = req ?: JSONObject()
        val id = args.optString("controller")
        val previous = current
        if (op == "media.prepare" || op == "media.play") {
            if (op == "media.prepare") {
                require(id.isNotEmpty()) { "Missing playback ID" }
                require(previous == null || previous.id == id) { "Another player is active" }
            }
            previous?.close()
            val player = ManagedPlayer(this, args, if (op == "media.prepare") socket else null)
            current = player
            try {
                player.load()
            } catch (e: Exception) {
                player.close()
                throw e
            }
        } else if (previous != null) {
            require(id.isBlank() || previous.id == id) { "Player changed" }
            previous.command(op, args)
        } else {
            require(op == "media.status" || op == "media.stop") { "No active player" }
        }
        current?.status() ?: JSONObject().put("active", false)
    }
    return try {
        if (Looper.myLooper() == main.looper) action.run() else main.post(action)
        action.get(6, TimeUnit.SECONDS) to null
    } catch (e: Exception) {
        action.cancel(false)
        val message = (e.cause as? IllegalArgumentException)?.message
        JSONObject() to (message ?: "Unable to open or control media on Android")
    }
}

private class ManagedPlayer(val context: Context, val args: JSONObject, val owner: WebSocket?) {
    private var waiting = owner != null
    val id = args.optString("controller")
    private val video = args.optString("kind") != "audio"
    private val mode = args.optString("mode", "fullscreen_locked")
    private val full = mode == "fullscreen_locked" || mode == "fullscreen"
    private val player = MediaPlayer()
    private val wm = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
    private var overlay: FrameLayout? = null
    private var surface: Surface? = null
    private var textureView: TextureView? = null
    private var volume = args.optInt("volume", 80).coerceIn(0, 100)
    private var muted = args.optBoolean("muted")
    private var ready = false
    private var ended = false
    private var staged: File? = null
    private val waitForFile = object : Runnable {
        override fun run() {
            if (current !== this@ManagedPlayer) return
            val file = staged ?: return
            if (file.isFile) runCatching { open(file.absolutePath) }.onFailure { close() }
            else main.postDelayed(this, 200)
        }
    }
    private val timeout = Runnable { if (current === this && (waiting || !ready)) close() }

    fun close() {
        if (current !== this) return
        current = null
        main.removeCallbacks(timeout)
        main.removeCallbacks(waitForFile)
        player.release()
        surface?.release()
        overlay?.let { runCatching { wm.removeView(it) } }
        staged?.delete()
    }

    private fun setVolume() {
        val gain = if (muted) 0f else volume / 100f
        player.setVolume(gain, gain)
    }

    fun load() {
        val src = args.optString("source").trim()
        require(src.isNotEmpty()) { "Missing media source" }
        if (video) {
            require(Settings.canDrawOverlays(context)) { "Allow display over other apps for video" }
            if (full) showWindow()
        }
        main.postDelayed(timeout, 90000)
        if (args.optBoolean("media_upload")) {
            require(waiting && isStagedMedia(src)) { "Invalid media upload" }
            val file = File(context.cacheDir, src)
            require(!file.exists()) { "Media upload already exists" }
            staged = file
            main.post(waitForFile)
        } else open(src)
    }

    private fun open(src: String) {
        player.setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA)
            .setContentType(if (video) AudioAttributes.CONTENT_TYPE_MOVIE else AudioAttributes.CONTENT_TYPE_MUSIC).build())
        if (src.startsWith("https://", true) || src.startsWith("http://", true)) {
            player.setDataSource(src)
        } else {
            val file = File(src)
            require(file.isFile && file.canRead()) { "Media file missing or unreadable" }
            file.inputStream().use { player.setDataSource(it.fd) }
        }
        player.isLooping = args.optBoolean("loop")
        player.setOnVideoSizeChangedListener { _, _, _ -> resize() }
        player.setOnErrorListener { _, _, _ -> close(); true }
        player.setOnCompletionListener {
            if (current === this && !player.isLooping) {
                ended = true
                if (!args.optBoolean("keep_open_at_end")) close()
            }
        }
        player.setOnPreparedListener {
            if (current === this) {
                ready = true
                setVolume()
                if (!waiting) runCatching { resume() }.onFailure { close() }
            }
        }
        player.prepareAsync()
    }

    private fun resume() {
        require(ready) { "Player not ready" }
        if (video && overlay == null) showWindow()
        waiting = false
        if (ended) player.seekTo(0)
        ended = false
        if (!video || surface != null) player.start()
    }

    fun command(op: String, req: JSONObject) {
        when (op) {
            "media.status" -> if (waiting) {
                main.removeCallbacks(timeout)
                main.postDelayed(timeout, 90000)
            }
            "media.stop" -> close()
            "media.pause" -> if (ready && player.isPlaying) player.pause()
            "media.resume" -> resume()
            "media.volume" -> { volume = req.optInt("volume").coerceIn(0, 100); setVolume() }
            "media.mute" -> { muted = req.optBoolean("muted"); setVolume() }
            "media.seek" -> {
                val delta = req.optDouble("seek_delta_sec", 0.0)
                val target = if (delta != 0.0) player.currentPosition + delta * 1000 else req.optDouble("seek_sec", 0.0) * 1000
                player.seekTo(target.toLong().coerceAtLeast(0), MediaPlayer.SEEK_CLOSEST)
                ended = false
            }
        }
    }

    fun status() = JSONObject().apply {
        put("active", true)
        put("controller", id)
        put("ready", ready)
        put("playing", ready && player.isPlaying)
        put("ended", ended)
        put("volume", volume)
        put("muted", muted)
        put("duration_sec", if (ready) player.duration.coerceAtLeast(0) / 1000.0 else 0.0)
        put("position_sec", if (ready) player.currentPosition / 1000.0 else 0.0)
    }

    private fun resize() {
        val view = textureView ?: return
        val width = player.videoWidth
        val height = player.videoHeight
        if (width <= 0 || height <= 0 || view.width == 0 || view.height == 0) return
        val ratio = width.toFloat() * view.height / (height * view.width)
        val matrix = android.graphics.Matrix()
        matrix.setScale(minOf(ratio, 1f), minOf(1f / ratio, 1f), view.width / 2f, view.height / 2f)
        view.setTransform(matrix)
    }

    private fun showWindow() {
        val dm = context.resources.displayMetrics
        val w = if (full) -1 else (dm.widthPixels * 0.78).toInt()
        val h = if (full) -1 else minOf(w * 9 / 16, (dm.heightPixels * 0.78).toInt())
        val flags = WindowManager.LayoutParams.FLAG_HARDWARE_ACCELERATED or WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON or
            (if (full) WindowManager.LayoutParams.FLAG_FULLSCREEN else WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE)
        val params = WindowManager.LayoutParams(w, h, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, flags, PixelFormat.OPAQUE)
        val box = FrameLayout(context).apply { setBackgroundColor(Color.BLACK) }
        val view = TextureView(context)
        textureView = view
        view.surfaceTextureListener = object : TextureView.SurfaceTextureListener {
            override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) {
                if (current !== this@ManagedPlayer) return
                surface = Surface(texture)
                player.setSurface(surface)
                if (ready) resize()
                if (ready && !waiting) runCatching { player.start() }.onFailure { close() }
            }
            override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, w: Int, h: Int) { if (current === this@ManagedPlayer && ready) resize() }
            override fun onSurfaceTextureUpdated(texture: SurfaceTexture) {}
            override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
                if (current === this@ManagedPlayer) player.setSurface(null)
                surface?.release()
                surface = null
                return true
            }
        }
        box.addView(view, FrameLayout.LayoutParams(-1, -1))
        if (full) {
            box.isFocusableInTouchMode = true
            box.setOnKeyListener { _, _, _ -> true }
            box.setOnTouchListener { _, _ -> true }
        } else {
            var dx = 0f
            var dy = 0f
            box.setOnTouchListener { _, e ->
                when (e.action) {
                    MotionEvent.ACTION_DOWN -> { dx = params.x - e.rawX; dy = params.y - e.rawY }
                    MotionEvent.ACTION_MOVE -> {
                        params.x = (e.rawX + dx).toInt()
                        params.y = (e.rawY + dy).toInt()
                        wm.updateViewLayout(box, params)
                    }
                }
                true
            }
            val close = TextView(context).apply {
                text = "Close"
                setBackgroundColor(Color.BLACK)
                setTextColor(Color.WHITE)
                setPadding(24, 16, 24, 16)
                setOnClickListener { close() }
            }
            box.addView(close, FrameLayout.LayoutParams(-2, -2, Gravity.TOP or Gravity.END))
        }
        wm.addView(box, params)
        overlay = box
        if (full) box.requestFocus()
    }
}
