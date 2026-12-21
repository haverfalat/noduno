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

internal fun NodunoAgentService.handleFiles(ws: WebSocket, req: JSONObject) {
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

