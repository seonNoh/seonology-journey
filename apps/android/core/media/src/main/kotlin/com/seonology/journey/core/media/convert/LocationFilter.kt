package com.seonology.journey.core.media.convert

import android.media.MediaMetadataRetriever
import android.util.Log
import androidx.annotation.OptIn
import androidx.media3.common.Metadata
import androidx.media3.common.util.UnstableApi
import androidx.media3.container.MdtaMetadataEntry
import androidx.media3.container.Mp4OrientationData
import androidx.media3.container.Mp4TimestampData
import androidx.media3.transformer.InAppMp4Muxer
import java.io.EOFException
import java.io.File
import java.io.IOException
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import javax.inject.Inject

/**
 * 새 동영상에 원본의 촬영 위치를 쓰지 않는다. Media3는 원본의 메타데이터를 그대로 옮겨 쓴다.
 *
 * 위치가 들어가는 항목이 카메라마다 다르므로(`©xyz`, `com.apple.quicktime.location.ISO6709`, XMP의 GPS)
 * 위치를 골라 빼지 않고, 재생에 필요한 회전, 시각, 촬영 속도만 남긴다.
 */
@OptIn(UnstableApi::class)
internal object LocationFilter : InAppMp4Muxer.MetadataProvider {
    override fun updateMetadataEntries(metadataEntries: MutableSet<Metadata.Entry>) {
        metadataEntries.retainAll(::keeps)
    }

    private fun keeps(entry: Metadata.Entry) = when (entry) {
        is Mp4OrientationData, is Mp4TimestampData -> true
        is MdtaMetadataEntry -> entry.key == MdtaMetadataEntry.KEY_ANDROID_CAPTURE_FPS
        else -> false
    }
}

/** 만든 동영상에 위치가 없는지 확인한다. 확인하지 못하면 위치가 있는 것으로 본다. */
fun interface LocationCheck {
    fun isClean(video: File): Boolean
}

class Mp4LocationCheck @Inject constructor() : LocationCheck {
    override fun isClean(video: File): Boolean = try {
        !Mp4Location.exists(video) && retrieved(video) == null
    } catch (e: IOException) {
        Log.w("LocationCheck", "동영상의 구조를 읽지 못함", e)
        false
    } catch (e: RuntimeException) {
        Log.w("LocationCheck", "동영상의 정보를 읽지 못함", e)
        false
    }

    private fun retrieved(video: File): String? {
        val retriever = MediaMetadataRetriever()
        try {
            retriever.setDataSource(video.path)
            return retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_LOCATION)
        } finally {
            retriever.release()
        }
    }
}

/** MP4의 상자에서 위치를 찾는다. 서버의 `HasLocation`과 같은 항목을 본다. */
internal object Mp4Location {
    private const val MAX_BYTES = 64L * 1024 * 1024 // 메모리에 올리는 상자의 최대 크기
    private val ROOTS = setOf("moov", "udta", "meta", "uuid")
    private val CONTAINERS = setOf("trak", "mdia", "minf", "stbl", "udta", "meta")
    private val LOCATION_BOXES = setOf("\u00a9xyz", "loci")

    /** 위치를 시간별로 기록한 트랙. GoPro와 360도 카메라가 쓴다. */
    private val LOCATION_TRACKS = setOf("gpmd", "camm")
    private val NAMES = listOf("GPSLatitude", "GPSLongitude", "location.ISO6709").map { it.toByteArray(Charsets.ISO_8859_1) }

    /** 좌표를 해석하지 못해도 위치 상자가 있으면 true이다. 구조를 읽지 못하면 [IOException]을 던진다. */
    fun exists(file: File): Boolean = RandomAccessFile(file, "r").use { input ->
        val size = input.length()
        var offset = 0L
        var movie = false
        while (offset + 8 <= size) {
            input.seek(offset)
            val head = ByteArray(minOf(16, size - offset).toInt()).also(input::readFully)
            val box = box(ByteBuffer.wrap(head), size - offset) ?: throw IOException("상자의 크기가 잘못됨")
            if (box.kind in ROOTS) {
                movie = movie || box.kind == "moov"
                val length = box.length - box.start
                if (length > MAX_BYTES) throw IOException("상자가 너무 큼")
                input.seek(offset + box.start)
                val body = ByteArray(length.toInt()).also(input::readFully)
                if (NAMES.any { body.holds(it) } || search(ByteBuffer.wrap(body), box.kind)) return true
            }
            offset += box.length
        }
        if (!movie) throw EOFException("moov가 없음")
        false
    }

    private class Box(val kind: String, val start: Int, val length: Long)

    /** [head]의 현재 위치에 있는 상자. [remaining]을 넘으면 null이다. */
    private fun box(head: ByteBuffer, remaining: Long): Box? {
        if (head.remaining() < 8) return null
        val at = head.position()
        val kind = String(ByteArray(4) { head.get(at + 4 + it) }, Charsets.ISO_8859_1)
        var start = 8
        val length = when (val short = head.getInt(at).toLong() and 0xffffffffL) {
            0L -> remaining
            1L -> if (head.remaining() < 16) return null else head.getLong(at + 8).also { start = 16 }
            else -> short
        }
        return if (length in start..remaining) Box(kind, start, length) else null
    }

    private fun search(body: ByteBuffer, parent: String): Boolean {
        when (parent) {
            "uuid" -> return false // XMP이다. 이름은 위에서 찾았다
            "stsd" -> if (body.remaining() >= 8) body.position(8) else return false // 버전과 개수
            "meta" -> if (body.remaining() >= 8 && body.getInt(4) != HDLR) body.position(4) // MP4에는 버전이 있고 MOV에는 없다
        }
        while (body.remaining() >= 8) {
            val box = box(body, body.remaining().toLong()) ?: return false // udta의 끝에는 0이 네 개 붙기도 한다
            if (box.kind in LOCATION_BOXES || parent == "stsd" && box.kind in LOCATION_TRACKS) return true
            val end = body.position() + box.length.toInt()
            if (box.kind in CONTAINERS || box.kind == "stsd") {
                val inner = body.duplicate().apply { position(body.position() + box.start).limit(end) }.slice()
                if (search(inner, box.kind)) return true
            }
            body.position(end)
        }
        return false
    }

    private fun ByteArray.holds(name: ByteArray): Boolean {
        for (at in 0..size - name.size) {
            if (this[at] == name[0] && name.indices.all { this[at + it] == name[it] }) return true
        }
        return false
    }

    private const val HDLR = 0x68646c72
}
