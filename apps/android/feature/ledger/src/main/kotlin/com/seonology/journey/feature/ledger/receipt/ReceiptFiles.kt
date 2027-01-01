package com.seonology.journey.feature.ledger.receipt

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Matrix
import android.graphics.Paint
import android.net.Uri
import androidx.core.graphics.createBitmap
import androidx.exifinterface.media.ExifInterface
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.FileNotFoundException
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import javax.inject.Inject

internal const val JPEG = "image/jpeg"
internal const val PDF = "application/pdf"

/** 휴대폰에 저장한 영수증 한 쪽. PDF는 크기를 모른다. */
data class StoredPage(
    val page: Int,
    val path: String,
    val mimeType: String,
    val byteSize: Long,
    val sha256Hex: String,
    val widthPx: Int? = null,
    val heightPx: Int? = null,
)

/**
 * 보낼 영수증의 파일. `files/receipts/{영수증 번호}/page-{n}.jpg`에 두고 서버의 인식이 끝나면 지운다.
 * 사진은 항상 새 JPEG로 다시 저장하므로 촬영 위치를 포함한 EXIF가 남지 않는다.
 */
class ReceiptFiles @Inject constructor(@param:ApplicationContext private val context: Context) {
    private val root = File(context.filesDir, "receipts")

    fun folder(id: String) = File(root, id)

    /** 읽을 수 없거나 사진도 PDF도 아닌 파일이면 null이다. 앱 카메라가 만든 임시 파일은 읽은 뒤에 지운다. */
    suspend fun import(uri: Uri, id: String, page: Int): StoredPage? = withContext(Dispatchers.IO) {
        try {
            if (context.contentResolver.getType(uri) == PDF) {
                store(id, page, "pdf", PDF) { output -> open(uri).use { it.copyTo(output) } }
            } else {
                val bitmap = decode(uri) ?: return@withContext null
                try {
                    store(id, page, "jpg", JPEG) { bitmap.compress(Bitmap.CompressFormat.JPEG, QUALITY, it) }
                        .copy(widthPx = bitmap.width, heightPx = bitmap.height)
                } finally {
                    bitmap.recycle()
                }
            }
        } catch (_: IOException) {
            null
        } catch (_: SecurityException) {
            null
        } finally {
            uri.temporaryFile(context.cacheDir)?.delete()
        }
    }

    /** 다른 영수증의 쪽을 [id]의 [page]쪽으로 복사한다. 원래 파일은 DB를 바꾼 뒤에 지운다. */
    suspend fun copy(source: StoredPage, id: String, page: Int): StoredPage = withContext(Dispatchers.IO) {
        val from = File(source.path)
        store(id, page, from.extension, source.mimeType) { output -> from.inputStream().use { it.copyTo(output) } }
            .copy(widthPx = source.widthPx, heightPx = source.heightPx)
    }

    suspend fun delete(id: String) = withContext(Dispatchers.IO) { folder(id).deleteRecursively() }

    suspend fun deleteAll() = withContext(Dispatchers.IO) { root.deleteRecursively() }

    /** 대기열에 등록하기 전에 앱이 꺼져서 남은 폴더를 지운다. 지금 촬영하는 폴더를 지우지 않도록 하루가 지난 것만 고른다. */
    suspend fun prune(known: Set<String>, now: Long) = withContext(Dispatchers.IO) {
        root.listFiles().orEmpty()
            .filter { it.name !in known && it.lastModified() < now - TimeUnit.DAYS.toMillis(1) }
            .forEach { it.deleteRecursively() }
    }

    /** 끝까지 쓴 뒤에 이름을 바꾼다. 쓰는 도중에 앱이 꺼져도 잘린 파일을 보내지 않는다. */
    private fun store(id: String, page: Int, extension: String, mimeType: String, write: (OutputStream) -> Unit): StoredPage {
        val target = File(folder(id).apply { mkdirs() }, "page-$page.$extension")
        val temporary = File(target.path + ".tmp")
        try {
            FileOutputStream(temporary).use {
                write(it)
                it.flush()
                it.fd.sync()
            }
            if (!temporary.renameTo(target)) throw IOException("rename")
        } finally {
            temporary.delete()
        }
        return StoredPage(page, target.path, mimeType, target.length(), sha256(target))
    }

    private fun open(uri: Uri): InputStream = context.contentResolver.openInputStream(uri) ?: throw FileNotFoundException()

    private fun decode(uri: Uri): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        open(uri).use { BitmapFactory.decodeStream(it, null, bounds) }
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        val options = BitmapFactory.Options().apply { inSampleSize = sampleSize(maxOf(bounds.outWidth, bounds.outHeight)) }
        val source = open(uri).use { BitmapFactory.decodeStream(it, null, options) } ?: return null
        try {
            val exif = open(uri).use { ExifInterface(it) }
            return upright(source, exif.rotationDegrees, exif.isFlipped)
        } finally {
            source.recycle()
        }
    }

    /** 똑바로 세우고 줄인다. 투명한 부분은 JPEG에서 검게 나오므로 흰 바탕에 그린다. */
    private fun upright(source: Bitmap, degrees: Int, flipped: Boolean): Bitmap {
        val turned = degrees % 180 != 0
        val width = if (turned) source.height else source.width
        val height = if (turned) source.width else source.height
        val (targetWidth, targetHeight) = targetSize(width, height)
        val matrix = Matrix().apply {
            postTranslate(-source.width / 2f, -source.height / 2f)
            if (flipped) postScale(-1f, 1f)
            postRotate(degrees.toFloat())
            postScale(targetWidth / width.toFloat(), targetHeight / height.toFloat())
            postTranslate(targetWidth / 2f, targetHeight / 2f)
        }
        return createBitmap(targetWidth, targetHeight).also {
            Canvas(it).apply {
                drawColor(Color.WHITE)
                drawBitmap(source, matrix, Paint(Paint.FILTER_BITMAP_FLAG))
            }
        }
    }

    companion object {
        const val LONG_SIDE = 2_400
        const val QUALITY = 85

        /** 긴 변을 [LONG_SIDE] 이하로 줄인 크기. 작은 사진은 키우지 않는다. */
        internal fun targetSize(width: Int, height: Int): Pair<Int, Int> {
            val long = maxOf(width, height)
            if (long <= LONG_SIDE) return width to height
            fun scaled(side: Int) = (side.toLong() * LONG_SIDE / long).toInt().coerceAtLeast(1)
            return scaled(width) to scaled(height)
        }

        /** 줄인 뒤에도 긴 변이 [LONG_SIDE] 이상으로 남는 가장 큰 2의 거듭제곱 */
        internal fun sampleSize(long: Int): Int {
            var size = 1
            while (long / (size * 2) >= LONG_SIDE) size *= 2
            return size
        }

        internal fun sha256(file: File): String {
            val digest = MessageDigest.getInstance("SHA-256")
            file.inputStream().use { input ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val read = input.read(buffer)
                    if (read < 0) break
                    digest.update(buffer, 0, read)
                }
            }
            return digest.digest().joinToString("") { "%02x".format(it) }
        }
    }
}
