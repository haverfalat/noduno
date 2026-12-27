package hu.oxf.noduno.agent

import android.os.Environment
import android.util.Base64
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.WebSocket
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.RandomAccessFile
import java.util.concurrent.ConcurrentHashMap
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

internal class ActiveFileUpload(
    val targetFile: File,
    val tempFile: File,
    val total: Long,
    var offset: Long
)

internal class ActiveFileDownload(
    @Volatile var ackDeferred: CompletableDeferred<Long>? = null,
    @Volatile var cancelled: Boolean = false
)

internal val activeFileUploads = ConcurrentHashMap<WebSocket, ActiveFileUpload>()
internal val activeFileDownloads = ConcurrentHashMap<WebSocket, ActiveFileDownload>()

internal fun cleanupFileSession(ws: WebSocket) {
    activeFileUploads.remove(ws)?.let { if (isStagedMedia(it.targetFile.name)) it.tempFile.delete() }
    activeFileDownloads.remove(ws)?.let {
        it.cancelled = true
        it.ackDeferred?.cancel()
    }
}

private fun sendChunkedBytes(
    ws: WebSocket,
    op: String,
    path: String,
    dataSource: ByteArray?,
    file: File?,
    startOffset: Long,
    total: Long
) {
    // Cancel any previous download on this socket.
    activeFileDownloads.remove(ws)?.let {
        it.cancelled = true
        it.ackDeferred?.cancel()
    }
    val dl = ActiveFileDownload()
    activeFileDownloads[ws] = dl
    CoroutineScope(Dispatchers.IO).launch {
        try {
            val chunkSize = 64 * 1024
            var offset = startOffset
            if (file != null) {
                val buf = ByteArray(chunkSize)
                RandomAccessFile(file, "r").use { raf ->
                    raf.seek(startOffset)
                    while (!dl.cancelled && offset < total) {
                        val n = raf.read(buf)
                        if (n <= 0) break
                        val nextOff = offset + n
                        val ackWait = CompletableDeferred<Long>()
                        dl.ackDeferred = ackWait
                        val frame = JSONObject().apply {
                            put("Op", op)
                            put("Path", path)
                            put("Offset", offset)
                            put("Total", total)
                            put("Data", Base64.encodeToString(buf, 0, n, Base64.NO_WRAP))
                            put("Done", false)
                        }
                        if (!sendFileJson(ws, frame)) return@launch
                        val acked = withTimeoutOrNull(30_000L) { ackWait.await() }
                        if (acked == null || acked != nextOff || dl.cancelled) {
                            return@launch
                        }
                        offset = nextOff
                    }
                }
            } else if (dataSource != null) {
                while (!dl.cancelled && offset < total) {
                    val offInt = offset.toInt()
                    val n = (total - offset).coerceAtMost(chunkSize.toLong()).toInt()
                    val nextOff = offset + n
                    val ackWait = CompletableDeferred<Long>()
                    dl.ackDeferred = ackWait
                    val frame = JSONObject().apply {
                        put("Op", op)
                        put("Path", path)
                        put("Offset", offset)
                        put("Total", total)
                        put("Data", Base64.encodeToString(dataSource, offInt, n, Base64.NO_WRAP))
                        put("Done", false)
                    }
                    if (!sendFileJson(ws, frame)) return@launch
                    val acked = withTimeoutOrNull(30_000L) { ackWait.await() }
                    if (acked == null || acked != nextOff || dl.cancelled) {
                        return@launch
                    }
                    offset = nextOff
                }
            }
            if (!dl.cancelled) {
                // Separate final Done=true frame with empty Data and Offset == Total.
                sendFileJson(ws, JSONObject().apply {
                    put("Op", op)
                    put("Path", path)
                    put("Offset", offset)
                    put("Total", total)
                    put("Data", "")
                    put("Done", true)
                })
            }
        } catch (t: Throwable) {
            if (!dl.cancelled) {
                sendFileJson(ws, JSONObject().apply {
                    put("Op", op)
                    put("Error", t.message ?: "download error")
                    put("Done", true)
                })
            }
        } finally {
            activeFileDownloads.remove(ws, dl)
        }
    }
}

private var fileSendFn: ((WebSocket, JSONObject) -> Boolean)? = null

private fun sendFileJson(ws: WebSocket, obj: JSONObject): Boolean {
    val fn = fileSendFn ?: return false
    return fn(ws, obj)
}

internal fun NodunoAgentService.handleFiles(ws: WebSocket, req: JSONObject) {
    fileSendFn = { target, payload ->
        try {
            sendJson(target, payload)
            true
        } catch (_: Throwable) {
            false
        }
    }

    val op = req.optString("Op").ifBlank { req.optString("op") }

    // 1. Handle download acknowledgement frames from Admin client.
    if (op == "ack") {
        val ackOff = req.optLong("Offset", req.optLong("offset", -1L))
        activeFileDownloads[ws]?.ackDeferred?.complete(ackOff)
        return
    }

    // 2. Handle active multi-chunk upload continuation frames.
    val activeUp = activeFileUploads[ws]
    if (activeUp != null && (op.isEmpty() || op == "upload" || op == "cancel")) {
        if (op == "cancel") {
            activeFileUploads.remove(ws)
            try { activeUp.tempFile.delete() } catch (_: Throwable) {}
            return
        }
        val reqOff = req.optLong("Offset", req.optLong("offset", activeUp.offset))
        val isDone = req.optBoolean("Done", req.optBoolean("done", false))
        val dataStr = req.optString("Data").ifBlank { req.optString("data") }
        try {
            if (isDone) {
                if (activeUp.offset != activeUp.total) {
                    activeFileUploads.remove(ws)
                    sendJson(ws, JSONObject().put("Error", "upload incomplete (${activeUp.offset}/${activeUp.total})").put("Done", true))
                    return
                }
                if (activeUp.targetFile.exists()) {
                    activeUp.targetFile.delete()
                }
                if (!activeUp.tempFile.renameTo(activeUp.targetFile)) {
                    activeUp.tempFile.copyTo(activeUp.targetFile, overwrite = true)
                    activeUp.tempFile.delete()
                }
                activeFileUploads.remove(ws)
                sendJson(ws, JSONObject().put("Done", true).put("Path", activeUp.targetFile.absolutePath).put("Offset", activeUp.offset).put("Total", activeUp.total))
                return
            }
            if (reqOff != activeUp.offset) {
                activeFileUploads.remove(ws)
                sendJson(ws, JSONObject().put("Error", "chunk out of order: got $reqOff expected ${activeUp.offset}").put("Done", true))
                return
            }
            val bytes = if (dataStr.isNotBlank()) Base64.decode(dataStr, Base64.DEFAULT) else ByteArray(0)
            if (activeUp.offset + bytes.size > activeUp.total) {
                activeFileUploads.remove(ws)
                sendJson(ws, JSONObject().put("Error", "upload exceeds declared size").put("Done", true))
                return
            }
            RandomAccessFile(activeUp.tempFile, "rw").use { raf ->
                raf.seek(activeUp.offset)
                raf.write(bytes)
            }
            activeUp.offset += bytes.size
            sendJson(ws, JSONObject().put("Offset", activeUp.offset).put("Total", activeUp.total))
        } catch (t: Throwable) {
            activeFileUploads.remove(ws)
            sendJson(ws, JSONObject().put("Error", t.message ?: "upload error").put("Done", true))
        }
        return
    }

    val rawPath = req.optString("Path").ifBlank { req.optString("path") }
    val path = if (op == "upload" && req.optBoolean("media_upload") && isStagedMedia(rawPath)) File(cacheDir, rawPath).absolutePath
        else rawPath.ifBlank { Environment.getExternalStorageDirectory().absolutePath }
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
            "rename", "move" -> {
                val toPath = req.optString("Destination").ifBlank { req.optString("to") }
                if (!f.renameTo(File(toPath))) reply.put("Error", "rename failed")
            }
            "download" -> {
                if (!f.exists() || !f.isFile) {
                    reply.put("Error", "file not found")
                    sendJson(ws, reply)
                    return
                }
                val total = f.length()
                val reqOff = req.optLong("Offset", 0L)
                if (reqOff < 0L || reqOff > total) {
                    reply.put("Error", "invalid offset")
                    sendJson(ws, reply)
                    return
                }
                sendChunkedBytes(ws, "download", f.absolutePath, null, f, reqOff, total)
                return
            }
            "download-zip" -> {
                val pathsArr = req.optJSONArray("Paths")
                val baos = ByteArrayOutputStream()
                ZipOutputStream(baos).use { zos ->
                    fun addEntry(file: File, prefix: String) {
                        val name = if (prefix.isEmpty()) file.name else "$prefix/${file.name}"
                        if (file.isDirectory) {
                            (file.listFiles() ?: emptyArray()).forEach { addEntry(it, name) }
                        } else if (file.isFile) {
                            zos.putNextEntry(ZipEntry(name))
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
                sendChunkedBytes(ws, "download-zip", f.absolutePath, zipBytes, null, 0L, zipBytes.size.toLong())
                return
            }
            "upload" -> {
                val total = req.optLong("Total", req.optLong("total", -1L))
                val reqOff = req.optLong("Offset", req.optLong("offset", 0L))
                val dataStr = req.optString("Data").ifBlank { req.optString("data") }
                val done = req.optBoolean("Done", req.optBoolean("done", false))
                f.parentFile?.mkdirs()

                // Legacy single-frame upload (if caller passed Data inline with Done=true).
                if (dataStr.isNotBlank() && done && total <= 0L) {
                    val bytes = Base64.decode(dataStr, Base64.DEFAULT)
                    val off = if (reqOff < 0L) 0L else reqOff
                    if (off == 0L && f.exists()) f.delete()
                    RandomAccessFile(f, "rw").use { raf ->
                        raf.seek(off)
                        raf.write(bytes)
                    }
                    reply.put("Path", f.absolutePath).put("Total", f.length())
                    sendJson(ws, reply)
                    return
                }

                // Standard Noduno resumable upload handshake (supports Offset == -1).
                val tempFile = File(f.parentFile, ".noduno-upload-${f.name}.part")
                val startOff = when {
                    reqOff == -1L -> if (tempFile.exists() && tempFile.length() <= total) tempFile.length() else {
                        if (tempFile.exists()) tempFile.delete()
                        0L
                    }
                    reqOff == 0L -> {
                        if (tempFile.exists()) tempFile.delete()
                        0L
                    }
                    reqOff > 0L -> if (tempFile.exists() && tempFile.length() == reqOff) reqOff else {
                        reply.put("Error", "resume offset differs from staged size ${if (tempFile.exists()) tempFile.length() else 0L}")
                        sendJson(ws, reply)
                        return
                    }
                    else -> {
                        reply.put("Error", "invalid offset: $reqOff")
                        sendJson(ws, reply)
                        return
                    }
                }
                if (total < 0L) {
                    reply.put("Error", "missing upload total size")
                    sendJson(ws, reply)
                    return
                }
                if (!tempFile.exists()) {
                    tempFile.createNewFile()
                }
                activeFileUploads[ws] = ActiveFileUpload(f, tempFile, total, startOff)
                // Reply with ChunkSize omitted (0) so Admin uses compatible JSON chunk + ACK mode.
                sendJson(ws, JSONObject().put("Offset", startOff).put("Total", total))
                return
            }
            else -> reply.put("Error", "unsupported file op: $op")
        }
    } catch (t: Throwable) {
        reply.put("Error", t.message ?: "file error")
    }
    sendJson(ws, reply)
}
