package hu.oxf.noduno.agent

import android.content.Context
import android.content.Intent
import org.json.JSONObject
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.UUID

object NodunoPrefs {
    private const val PREF = "noduno_agent_prefs"
    private const val APK_NODUNO_ID = 0x4E4F4455 // "NODU"
    private val APK_SIG_MAGIC = "APK Sig Block 42".toByteArray(Charsets.US_ASCII)

    data class EmbeddedConfig(val server: String = "", val token: String = "", val version: String = "")

    @Volatile
    private var embeddedLoaded = false
    @Volatile
    private var embeddedCache = EmbeddedConfig()

    // Held in memory for the lifetime of the process once granted upfront.
    @Volatile
    var mediaProjectionResultCode: Int = 0
    @Volatile
    var mediaProjectionData: Intent? = null

    fun embeddedConfig(ctx: Context): EmbeddedConfig {
        if (embeddedLoaded) return embeddedCache
        synchronized(this) {
            if (embeddedLoaded) return embeddedCache
            embeddedCache = readEmbeddedFromApk(ctx)
            embeddedLoaded = true
            return embeddedCache
        }
    }

    fun embeddedBootstrapToken(ctx: Context): String = embeddedConfig(ctx).token

    private fun readEmbeddedFromApk(ctx: Context): EmbeddedConfig {
        val apkPath = try {
            ctx.applicationInfo?.sourceDir ?: return EmbeddedConfig()
        } catch (_: Throwable) {
            return EmbeddedConfig()
        }
        try {
            RandomAccessFile(apkPath, "r").use { raf ->
                val len = raf.length()
                if (len < 22) return EmbeddedConfig()
                val tailLen = minOf(len, 65557L).toInt()
                val tail = ByteArray(tailLen)
                raf.seek(len - tailLen)
                raf.readFully(tail)

                // Find ZIP End of Central Directory (0x06054b50)
                var cdOffset = -1L
                for (i in tailLen - 22 downTo 0) {
                    if (tail[i] == 0x50.toByte() && tail[i + 1] == 0x4b.toByte() &&
                        tail[i + 2] == 0x05.toByte() && tail[i + 3] == 0x06.toByte()
                    ) {
                        val commentLen = ((tail[i + 20].toInt() and 0xFF) or ((tail[i + 21].toInt() and 0xFF) shl 8))
                        if (i + 22 + commentLen == tailLen) {
                            cdOffset = ByteBuffer.wrap(tail, i + 16, 4).order(ByteOrder.LITTLE_ENDIAN).int.toLong() and 0xFFFFFFFFL
                            break
                        }
                    }
                }
                if (cdOffset < 32 || cdOffset > len) return EmbeddedConfig()

                // Verify APK Signing Block magic right before Central Directory
                val footer = ByteArray(24)
                raf.seek(cdOffset - 24)
                raf.readFully(footer)
                for (i in 0 until 16) {
                    if (footer[8 + i] != APK_SIG_MAGIC[i]) return EmbeddedConfig()
                }
                val blockSize = ByteBuffer.wrap(footer, 0, 8).order(ByteOrder.LITTLE_ENDIAN).long
                if (blockSize < 24 || blockSize + 8 > cdOffset) return EmbeddedConfig()
                val blockStart = cdOffset - blockSize - 8
                val pairsLen = (blockSize - 24).toInt()
                if (pairsLen <= 0 || pairsLen > 4 * 1024 * 1024) return EmbeddedConfig()

                val pairs = ByteArray(pairsLen)
                raf.seek(blockStart + 8)
                raf.readFully(pairs)

                var pos = 0
                while (pos + 12 <= pairsLen) {
                    val pairLen = ByteBuffer.wrap(pairs, pos, 8).order(ByteOrder.LITTLE_ENDIAN).long.toInt()
                    if (pairLen < 4 || pos + 8 + pairLen > pairsLen) break
                    val id = ByteBuffer.wrap(pairs, pos + 8, 4).order(ByteOrder.LITTLE_ENDIAN).int
                    if (id == APK_NODUNO_ID) {
                        val jsonStr = String(pairs, pos + 12, pairLen - 4, Charsets.UTF_8)
                        val obj = JSONObject(jsonStr)
                        return EmbeddedConfig(
                            server = obj.optString("server").trim().trimEnd('/'),
                            token = obj.optString("token").trim(),
                            version = obj.optString("version").trim(),
                        )
                    }
                    pos += 8 + pairLen
                }
            }
        } catch (_: Throwable) {}
        return EmbeddedConfig()
    }

    fun server(ctx: Context): String {
        val saved = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE).getString("server", "")?.trim() ?: ""
        if (saved.isNotEmpty()) return saved
        return embeddedConfig(ctx).server
    }

    fun setServer(ctx: Context, url: String) {
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .edit().putString("server", url.trim().trimEnd('/')).apply()
    }

    fun token(ctx: Context): String =
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .getString("token", "") ?: ""

    fun setToken(ctx: Context, tok: String) {
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .edit().putString("token", tok.trim()).apply()
    }

    fun uid(ctx: Context): String {
        val sp = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
        var u = sp.getString("uid", null)
        if (u.isNullOrBlank()) {
            u = UUID.randomUUID().toString().replace("-", "")
            sp.edit().putString("uid", u).apply()
        }
        return u
    }
}
