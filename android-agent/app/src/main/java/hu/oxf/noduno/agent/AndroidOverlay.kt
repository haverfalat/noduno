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

internal fun NodunoAgentService.lockJson(): JSONObject = JSONObject().apply {
    put("internet_disabled", lockNet)
    put("screen_locked", lockScreen)
    put("input_locked", lockInput)
    put("monitor_off", lockMonOff)
    put("lock_message", lockMsg)
}

internal fun NodunoAgentService.applyAndroidLock() {
    NodunoAccessibilityService.inputLocked = lockInput || lockMonOff
    Handler(Looper.getMainLooper()).post {
        val needOverlay = lockScreen || lockInput || lockMonOff
        if (needOverlay && Settings.canDrawOverlays(this)) {
            showLockOverlay(
                message = lockMsg.ifBlank { "This device has been locked by your administrator." },
                blackout = lockMonOff,
                transparentInputOnly = lockInput && !lockScreen && !lockMonOff,
            )
        } else {
            clearLockOverlay()
        }
        if (lockMonOff) {
            try {
                val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
                val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)
                if (dpm.isAdminActive(comp)) {
                    dpm.lockNow()
                }
            } catch (_: Throwable) {}
        }
    }
}

@SuppressLint("ClickableViewAccessibility")
internal fun NodunoAgentService.showLockOverlay(message: String, blackout: Boolean = false, transparentInputOnly: Boolean = false) {
    clearLockOverlay()
    try {
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            isClickable = true
            isFocusable = true
            setOnTouchListener { _, _ -> true }
            @Suppress("DEPRECATION")
            systemUiVisibility = (
                android.view.View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY or
                android.view.View.SYSTEM_UI_FLAG_FULLSCREEN or
                android.view.View.SYSTEM_UI_FLAG_HIDE_NAVIGATION or
                android.view.View.SYSTEM_UI_FLAG_LAYOUT_STABLE or
                android.view.View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or
                android.view.View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
            )
            when {
                transparentInputOnly -> setBackgroundColor(Color.TRANSPARENT)
                blackout -> setBackgroundColor(Color.BLACK)
                else -> {
                    setBackgroundColor(Color.parseColor("#0B0F17"))
                    setPadding(48, 48, 48, 48)
                    addView(TextView(context).apply {
                        text = "Screen Locked"
                        textSize = 28f
                        setTextColor(Color.WHITE)
                        gravity = Gravity.CENTER
                        setPadding(0, 0, 0, 14)
                    })
                    addView(TextView(context).apply {
                        text = message
                        textSize = 16f
                        setTextColor(Color.parseColor("#94A3B8"))
                        gravity = Gravity.CENTER
                    })
                }
            }
        }
        val flags = WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or
            WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS or
            WindowManager.LayoutParams.FLAG_FULLSCREEN or
            WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
        val params = WindowManager.LayoutParams(
            WindowManager.LayoutParams.MATCH_PARENT,
            WindowManager.LayoutParams.MATCH_PARENT,
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O)
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
            else
                @Suppress("DEPRECATION") WindowManager.LayoutParams.TYPE_SYSTEM_ALERT,
            flags,
            PixelFormat.TRANSLUCENT
        ).apply {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
            }
        }
        wm.addView(layout, params)
        lockOverlayView = layout
    } catch (_: Throwable) {}
}

internal fun NodunoAgentService.renderDemoBinaryFrame(raw: ByteArray) {
    if (raw.isEmpty()) return
    var offset = 0
    val limit = minOf(raw.size - 1, 64)
    for (i in 0 until limit) {
        if (raw[i] == 0xFF.toByte() && raw[i + 1] == 0xD8.toByte()) {
            offset = i
            break
        }
    }
    val decoded = try {
        BitmapFactory.decodeByteArray(raw, offset, raw.size - offset)
    } catch (_: Throwable) {
        null
    } ?: return

    Handler(Looper.getMainLooper()).post {
        val iv = demoOverlayView ?: run {
            decoded.recycle()
            return@post
        }
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val dm = DisplayMetrics()
        @Suppress("DEPRECATION")
        wm.defaultDisplay.getRealMetrics(dm)
        val finalBmp = if (decoded.width > decoded.height && dm.heightPixels > dm.widthPixels) {
            val m = Matrix().apply { postRotate(90f) }
            val rot = Bitmap.createBitmap(decoded, 0, 0, decoded.width, decoded.height, m, true)
            if (rot !== decoded) decoded.recycle()
            rot
        } else {
            decoded
        }
        iv.setImageBitmap(finalBmp)
    }
}


internal fun NodunoAgentService.clearLockOverlay() {
    lockOverlayView?.let { v ->
        try {
            val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
            wm.removeView(v)
        } catch (_: Throwable) {}
    }
    lockOverlayView = null
}

internal fun NodunoAgentService.startAndroidDemoOverlay(fullscreen: Boolean) {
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

internal fun NodunoAgentService.stopAndroidDemoOverlayUI() {
    demoOverlayView?.let { v ->
        try {
            val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
            wm.removeView(v)
        } catch (_: Throwable) {}
    }
    demoOverlayView = null
}

internal fun NodunoAgentService.stopAndroidDemoOverlay() {
    NodunoAccessibilityService.inputLocked = lockInput
    Handler(Looper.getMainLooper()).post { stopAndroidDemoOverlayUI() }
}

