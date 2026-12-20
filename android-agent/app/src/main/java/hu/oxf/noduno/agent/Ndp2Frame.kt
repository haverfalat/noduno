package hu.oxf.noduno.agent

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.atomic.AtomicLong

object Ndp2Frame {
    const val MAGIC0: Byte = 'N'.code.toByte()
    const val MAGIC1: Byte = 'D'.code.toByte()
    const val VERSION: Byte = 2
    const val HEADER_SIZE = 24

    const val MSG_DATA: Byte = 1
    const val MSG_PING: Byte = 3
    const val MSG_PONG: Byte = 4
    const val MSG_STREAM_CHUNK: Byte = 8
    const val MSG_FILE_CHUNK: Byte = 9

    const val FLAG_BINARY: Byte = 1 shl 2
    const val FLAG_JSON: Byte = 1 shl 3

    private val seqGen = AtomicLong(1)

    data class Frame(
        val type: Byte,
        val flags: Byte,
        val seq: Long,
        val payload: ByteArray
    )

    fun encodeJson(jsonText: String): ByteArray {
        val payload = jsonText.toByteArray(Charsets.UTF_8)
        return encode(MSG_DATA, FLAG_JSON, seqGen.getAndIncrement(), payload)
    }

    fun encode(type: Byte, flags: Byte, seq: Long, payload: ByteArray): ByteArray {
        val buf = ByteBuffer.allocate(HEADER_SIZE + payload.size).order(ByteOrder.BIG_ENDIAN)
        buf.put(MAGIC0)
        buf.put(MAGIC1)
        buf.put(VERSION)
        buf.put(type)
        buf.put(flags)
        buf.put(0) // errCode
        buf.putInt(0) // msgID
        buf.putLong(seq)
        buf.putInt(payload.size)
        buf.putShort(0) // reserved
        buf.put(payload)
        return buf.array()
    }

    fun decode(raw: ByteArray): Frame? {
        if (raw.size < HEADER_SIZE || raw[0] != MAGIC0 || raw[1] != MAGIC1) {
            return Frame(MSG_DATA, FLAG_JSON, 0, raw)
        }
        val buf = ByteBuffer.wrap(raw).order(ByteOrder.BIG_ENDIAN)
        buf.position(3)
        val type = buf.get()
        val flags = buf.get()
        buf.get() // errCode
        buf.int // msgID
        val seq = buf.long
        val len = buf.int
        buf.short // reserved
        if (len < 0 || HEADER_SIZE + len > raw.size) return null
        val payload = ByteArray(len)
        buf.get(payload)
        return Frame(type, flags, seq, payload)
    }
}
