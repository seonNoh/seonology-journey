package com.seonology.journey.core.media.motion

import android.content.Context
import android.net.Uri
import androidx.exifinterface.media.ExifInterface
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.w3c.dom.Element
import org.w3c.dom.Node
import org.xml.sax.InputSource
import java.io.EOFException
import java.io.File
import java.io.FileInputStream
import java.io.FileNotFoundException
import java.io.IOException
import java.io.StringReader
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import javax.inject.Inject
import javax.xml.parsers.DocumentBuilderFactory

/** 모션 포토의 사진 뒤에 붙은 동영상의 구간 */
data class MotionClip(val offset: Long, val length: Long)

/**
 * 모션 포토의 XMP를 읽는다. 사진 뒤의 파일은 `Container:Directory`에 적힌 순서대로 붙어 있으므로 파일의 끝에서부터 센다.
 * [형식](https://developer.android.com/media/platform/motion-photo-format)
 */
internal object MotionPhotoXmp {
    private const val CAMERA = "http://ns.google.com/photos/1.0/camera/"
    private const val CONTAINER = "http://ns.google.com/photos/1.0/container/"
    private const val ITEM = "http://ns.google.com/photos/1.0/container/item/"

    /** 모션 포토가 아니거나 구간이 파일을 벗어나면 null이다. */
    fun clip(xmp: String, fileSize: Long): MotionClip? {
        if ("<!DOCTYPE" in xmp) return null // XMP에는 없다. 외부 파일을 읽게 하는 내용을 막는다
        val root = try {
            DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }.newDocumentBuilder()
                .parse(InputSource(StringReader(xmp.trim { it.isWhitespace() || it == '\u0000' || it == '\uFEFF' }))).documentElement
        } catch (_: Exception) { // 해석기마다 던지는 예외가 다르다
            return null
        }
        val elements = root.all()
        if (elements.none { it.value(CAMERA, "MotionPhoto") == "1" }) return null
        // li에 바로 적는 파일과 Container:Item으로 감싼 파일이 있다.
        val items = elements.filter { it.value(ITEM, "Semantic") != null && it.parentNode?.namespaceURI != CONTAINER }
            .ifEmpty { elements.filter { it.namespaceURI == CONTAINER && it.localName == "Item" } }
        val index = items.indexOfFirst { it.value(ITEM, "Semantic") == "MotionPhoto" }
        if (index < 0) return null
        val lengths = items.drop(index).map { it.value(ITEM, "Length")?.toLongOrNull()?.takeIf { size -> size >= 0 } ?: return null }
        val length = lengths.first()
        val offset = fileSize - lengths.sum()
        return if (length > 0 && offset > 0) MotionClip(offset, length) else null
    }

    private fun Element.all(): List<Element> = buildList {
        add(this@all)
        children().forEach { addAll(it.all()) }
    }

    private fun Node.children(): List<Element> = (0 until childNodes.length).mapNotNull { childNodes.item(it) as? Element }

    /** XMP의 값은 속성이나 하위 요소로 적는다. */
    private fun Element.value(namespace: String, name: String): String? =
        if (hasAttributeNS(namespace, name)) getAttributeNS(namespace, name).trim()
        else children().firstOrNull { it.namespaceURI == namespace && it.localName == name }?.textContent?.trim()
}

/** 갤러리의 모션 포토에서 동영상을 꺼낸다. 원본은 읽기만 한다. */
class MotionPhotos @Inject constructor(@param:ApplicationContext private val context: Context) {
    /** 모션 포토가 아니면 null이다. 원본을 등록할 때 `is_motion_photo`를 정하는 데에도 쓴다. */
    suspend fun find(photo: Uri): MotionClip? = withContext(Dispatchers.IO) {
        try {
            read(photo) { input, size ->
                val xmp = ExifInterface(input).getAttributeBytes(ExifInterface.TAG_XMP) ?: return@read null
                MotionPhotoXmp.clip(String(xmp, Charsets.UTF_8), size)
            }?.takeIf { clip -> read(photo) { input, _ -> isMp4(input.channelAt(clip.offset)) } }
        } catch (_: IOException) {
            null
        }
    }

    /** [clip]을 [target]에 복사한다. 복사한 파일에는 위치가 남아 있을 수 있으므로 그대로 올리지 않는다. */
    suspend fun copy(photo: Uri, clip: MotionClip, target: File) = withContext(Dispatchers.IO) {
        read(photo) { input, _ ->
            val from = input.channelAt(clip.offset)
            target.outputStream().channel.use { to ->
                var copied = 0L
                while (copied < clip.length) {
                    val moved = to.transferFrom(from, copied, clip.length - copied)
                    if (moved <= 0) throw EOFException("모션 포토가 잘림")
                    copied += moved
                }
            }
        }
    }

    private fun <T> read(photo: Uri, block: (FileInputStream, Long) -> T): T {
        val file = context.contentResolver.openFileDescriptor(photo, "r") ?: throw FileNotFoundException("원본을 열 수 없음")
        return file.use { FileInputStream(it.fileDescriptor).use { input -> block(input, it.statSize) } }
    }

    private fun FileInputStream.channelAt(offset: Long): FileChannel = channel.position(offset)

    /** XMP를 남긴 채 동영상만 지운 파일이 있으므로 실제 내용을 확인한다. */
    private fun isMp4(channel: FileChannel): Boolean {
        val head = ByteBuffer.allocate(8)
        while (head.hasRemaining()) if (channel.read(head) < 0) return false
        return String(head.array(), 4, 4, Charsets.ISO_8859_1) == "ftyp"
    }
}
