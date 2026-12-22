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

internal fun NodunoAgentService.checkForAndroidUpdate(force: Boolean = false): String {
    return checkForAndroidUpdateStatic(this, http, force) { ver ->
        lastNotifiedUpdateVersion = ver
    }
}

internal fun checkForAndroidUpdateStatic(
    ctx: Context,
    http: OkHttpClient,
    force: Boolean = false,
    onNotified: ((String) -> Unit)? = null
): String {
    val server = NodunoPrefs.server(ctx).trimEnd('/')
    if (server.isEmpty()) return "Server URL not configured"
    val token = NodunoPrefs.token(ctx).trim()
    val arch = if (Build.SUPPORTED_ABIS.any { it.contains("arm64") }) "arm64" else "amd64"
    val manifestBuilder = Request.Builder()
        .url("$server/agent/update/android/$arch")
        .get()
    if (token.isNotEmpty()) {
        manifestBuilder.header("Authorization", "Bearer $token")
    }
    val manifestReq = manifestBuilder.build()
    val manifestBody = http.newCall(manifestReq).execute().use { resp ->
        if (!resp.isSuccessful) return "Update check failed (HTTP ${resp.code})"
        resp.body?.string() ?: return "Empty update manifest"
    }
    val obj = JSONObject(manifestBody)
    val remoteVer = (obj.optString("Version").ifBlank { obj.optString("version") }).trim()
    val expectedSha = (obj.optString("SHA256").ifBlank { obj.optString("sha256") }).trim().lowercase()
    val relPath = (obj.optString("Path").ifBlank { obj.optString("path") }).trim()
    if (remoteVer.isEmpty() || relPath.isEmpty()) return "No Android update published on server"
    if (remoteVer.removePrefix("v") == BuildConfig.VERSION_NAME.removePrefix("v")) {
        return "Already up to date (v${BuildConfig.VERSION_NAME})"
    }
    if (!force && ctx is NodunoAgentService && remoteVer == ctx.lastNotifiedUpdateVersion) {
        return "Update v$remoteVer already notified"
    }

    val dlBuilder = Request.Builder()
        .url(if (relPath.startsWith("http")) relPath else "$server$relPath")
        .get()
    if (token.isNotEmpty()) {
        dlBuilder.header("Authorization", "Bearer $token")
    }
    val dlReq = dlBuilder.build()
    val apkFile = File(ctx.cacheDir, "noduno-update.apk")
    http.newCall(dlReq).execute().use { resp ->
        if (!resp.isSuccessful) return "Download failed (HTTP ${resp.code})"
        val stream = resp.body?.byteStream() ?: return "Empty download stream"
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
                return "SHA-256 checksum mismatch"
            }
        }
    }
    onNotified?.invoke(remoteVer)

    // Silent install if Device Owner, otherwise launch installer (when forced) or post notification.
    val dpm = ctx.getSystemService(Context.DEVICE_POLICY_SERVICE) as android.app.admin.DevicePolicyManager
    if (dpm.isDeviceOwnerApp(ctx.packageName)) {
        installApkSilentlyStatic(ctx, apkFile)
        return "Installing v$remoteVer silently..."
    }

    val apkUri = androidx.core.content.FileProvider.getUriForFile(ctx, "${ctx.packageName}.fileprovider", apkFile)
    val installIntent = Intent(Intent.ACTION_VIEW).apply {
        setDataAndType(apkUri, "application/vnd.android.package-archive")
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION)
    }
    if (force) {
        try {
            ctx.startActivity(installIntent)
            return "Launching installer for v$remoteVer..."
        } catch (_: Throwable) {}
    }
    val pi = android.app.PendingIntent.getActivity(
        ctx,
        9002,
        installIntent,
        android.app.PendingIntent.FLAG_UPDATE_CURRENT or android.app.PendingIntent.FLAG_IMMUTABLE
    )
    val nm = ctx.getSystemService(NotificationManager::class.java)
    val chan = "noduno_updates"
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm.getNotificationChannel(chan) == null) {
        nm.createNotificationChannel(NotificationChannel(chan, "Noduno Updates", NotificationManager.IMPORTANCE_HIGH))
    }
    val notif = NotificationCompat.Builder(ctx, chan)
        .setSmallIcon(R.drawable.ic_noduno)
        .setContentTitle("Noduno Agent update ready (v$remoteVer)")
        .setContentText("Tap to install the latest version.")
        .setPriority(NotificationCompat.PRIORITY_HIGH)
        .setAutoCancel(true)
        .setContentIntent(pi)
        .build()
    nm.notify(9002, notif)
    return "Update v$remoteVer ready (tap notification)"
}

internal fun installApkSilentlyStatic(ctx: Context, apkFile: File) {
    val pi = ctx.packageManager.packageInstaller
    val params = android.content.pm.PackageInstaller.SessionParams(
        android.content.pm.PackageInstaller.SessionParams.MODE_FULL_INSTALL
    )
    val sessionId = pi.createSession(params)
    pi.openSession(sessionId).use { session ->
        session.openWrite("noduno-update.apk", 0, apkFile.length()).use { out ->
            apkFile.inputStream().use { it.copyTo(out) }
            session.fsync(out)
        }
        val intent = Intent(ctx, BootReceiver::class.java)
        val pending = android.app.PendingIntent.getBroadcast(
            ctx,
            sessionId,
            intent,
            android.app.PendingIntent.FLAG_UPDATE_CURRENT or android.app.PendingIntent.FLAG_IMMUTABLE
        )
        session.commit(pending.intentSender)
    }
}
