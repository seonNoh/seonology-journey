package com.seonology.journey.core.media.convert

import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.ByteBuffer
import java.util.Base64

/** 시험용 동영상. H.264 32x32와 AAC, 1초이며 위치와 `udta`가 없다. ffmpeg의 단색 화면과 무음으로 만들었다. */
internal object TestClip {
    /** 실제 장소가 아닌 좌표 */
    const val PLACE = "+12.3456+098.7654/"

    val plain: ByteArray by lazy { Base64.getMimeDecoder().decode(DATA.trimIndent()) }

    fun box(kind: String, vararg body: ByteArray): ByteArray {
        val size = 8 + body.sumOf { it.size }
        val out = ByteArrayOutputStream(size)
        out.write(ByteBuffer.allocate(4).putInt(size).array())
        out.write(kind.toByteArray(Charsets.ISO_8859_1))
        body.forEach(out::write)
        return out.toByteArray()
    }

    fun ints(vararg values: Int): ByteArray = ByteBuffer.allocate(values.size * 4).apply { values.forEach(::putInt) }.array()

    /** 안드로이드 카메라가 쓰는 위치 */
    fun xyz(): ByteArray {
        val text = PLACE.toByteArray()
        return box("udta", box("\u00a9xyz", ByteBuffer.allocate(4).putShort(text.size.toShort()).putShort(0x15c7).array(), text))
    }

    /** iPhone이 쓰는 위치. `moov` 바로 아래의 `meta`에 이름과 값을 따로 적는다. */
    fun apple(key: String = "com.apple.quicktime.location.ISO6709"): ByteArray = box(
        "meta",
        box("hdlr", ints(0, 0), "mdta".toByteArray(), ints(0, 0, 0), ByteArray(1)),
        box("keys", ints(0, 1), box("mdta", key.toByteArray())),
        box("ilst", ByteArray(0).let { ints(8 + 16 + PLACE.length, 1) + box("data", ints(1, 0), PLACE.toByteArray()) }),
    )

    /** `moov`의 끝에 [extra]를 붙인다. 시험용 동영상은 `moov`가 파일의 끝에 있다. */
    fun withInMovie(vararg extra: ByteArray): ByteArray {
        val at = plain.indexOf("moov") - 4
        val movie = plain.copyOfRange(at + 8, plain.size)
        return plain.copyOf(at) + box("moov", movie, *extra)
    }

    fun file(dir: File, name: String, bytes: ByteArray) = File(dir, name).apply { writeBytes(bytes) }

    fun ByteArray.indexOf(text: String): Int {
        val find = text.toByteArray(Charsets.ISO_8859_1)
        return (0..size - find.size).firstOrNull { at -> find.indices.all { this[at + it] == find[it] } } ?: -1
    }

    private const val DATA = """
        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
    """
}
