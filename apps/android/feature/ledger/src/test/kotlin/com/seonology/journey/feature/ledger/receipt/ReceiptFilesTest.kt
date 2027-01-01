package com.seonology.journey.feature.ledger.receipt

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.core.net.toUri
import androidx.exifinterface.media.ExifInterface
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ReceiptFilesTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val files = ReceiptFiles(context)
    private val outside = File(context.filesDir, "outside").apply { mkdirs() }

    @After
    fun clean() {
        runBlocking { files.deleteAll() }
        outside.deleteRecursively()
    }

    /** 왼쪽 절반이 빨간 가로 사진 */
    private fun photo(width: Int, height: Int, folder: File = outside) = File(folder, "photo.jpg").apply {
        val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        Canvas(bitmap).apply {
            drawColor(Color.BLUE)
            drawRect(0f, 0f, width / 2f, height.toFloat(), Paint().apply { color = Color.RED })
        }
        outputStream().use { bitmap.compress(Bitmap.CompressFormat.JPEG, 95, it) }
    }

    @Test
    fun `긴 변을 2400으로 줄이고 똑바로 세우며 촬영 위치를 지운다`() = runBlocking {
        val source = photo(3_000, 1_500)
        ExifInterface(source).apply {
            setAttribute(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_ROTATE_90.toString())
            setLatLong(1.5, 2.5)
            setAttribute(ExifInterface.TAG_MAKE, "test")
            saveAttributes()
        }
        assertNotNull(ExifInterface(source).latLong)

        val page = files.import(source.toUri(), "s", 1)!!
        val saved = File(page.path)
        assertEquals(File(context.filesDir, "receipts/s/page-1.jpg"), saved)
        assertEquals(listOf(1_200, 2_400), listOf(page.widthPx, page.heightPx))
        val bitmap = BitmapFactory.decodeFile(page.path)
        assertEquals(1_200 to 2_400, bitmap.width to bitmap.height)
        assertTrue(Color.red(bitmap.getPixel(600, 300)) > 200) // 오른쪽으로 돌리면 왼쪽이 위로 온다
        assertTrue(Color.blue(bitmap.getPixel(600, 2_100)) > 200)

        val exif = ExifInterface(saved)
        assertNull(exif.latLong)
        assertNull(exif.getAttribute(ExifInterface.TAG_MAKE))
        assertEquals(0, exif.rotationDegrees)
        assertEquals(saved.length(), page.byteSize)
        assertEquals(ReceiptFiles.sha256(saved), page.sha256Hex)
        assertTrue(source.exists()) // 갤러리의 원본은 지우지 않는다
    }

    @Test
    fun `앱 카메라의 임시 파일은 저장한 뒤 지운다`() = runBlocking {
        val source = photo(200, 100, context.cacheDir)
        assertNotNull(files.import(source.toUri(), "s", 1))
        assertFalse(source.exists())
    }

    @Test
    fun `사진이 아닌 파일은 저장하지 않고 임시 파일도 남기지 않는다`() = runBlocking {
        val text = File(outside, "note.txt").apply { writeText("x") }
        assertNull(files.import(text.toUri(), "s", 1))
        assertNull(files.import(File(outside, "none.jpg").toUri(), "s", 1))
        assertTrue(files.folder("s").listFiles().orEmpty().isEmpty())
    }

    @Test
    fun `영수증 번호가 다르면 폴더도 다르고 하나만 지운다`() = runBlocking {
        val page = files.import(photo(200, 100).toUri(), "a", 1)!!
        val copy = files.copy(page, "b", 2)
        assertEquals(page.sha256Hex, copy.sha256Hex)
        assertEquals("page-2.jpg", File(copy.path).name)
        files.delete("a")
        assertFalse(files.folder("a").exists())
        assertTrue(File(copy.path).exists())
    }

    @Test
    fun `작은 사진은 키우지 않고, 큰 사진은 필요한 만큼만 읽는다`() {
        assertEquals(1_000 to 800, ReceiptFiles.targetSize(1_000, 800))
        assertEquals(2_400 to 1_800, ReceiptFiles.targetSize(4_000, 3_000))
        assertEquals(1 to 2_400, ReceiptFiles.targetSize(1, 9_000))
        assertEquals(listOf(1, 1, 2, 4), listOf(2_400, 4_799, 4_800, 9_600).map { ReceiptFiles.sampleSize(it) })
    }
}
