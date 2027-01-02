package com.seonology.journey.feature.media.cleanup

import androidx.core.net.toUri
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.UploadItem
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.FileNotFoundException
import java.security.MessageDigest

/** 휴대폰의 원본은 되살릴 수 없으므로 조건 하나라도 모자라면 지우지 않는다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PhoneOriginalsTest {
    private val db = memoryDatabase()
    private val api = FakeMediaApi()
    private val files = mutableMapOf<String, String>()
    private val originals = PhoneOriginals(db.uploads(), db.scanItems(), api) { uri -> (files[uri.toString()] ?: throw FileNotFoundException()).byteInputStream() }

    @After
    fun close() = db.close()

    private fun sha(text: String) = MessageDigest.getInstance("SHA-256").digest(text.toByteArray()).joinToString("") { "%02x".format(it) }
    private fun uri(number: Int, kind: String = "images") = "content://media/external_primary/$kind/media/$number"

    @Test
    fun `네 조건을 모두 만족해야 지울 수 있다`() {
        val sent = upload("m")
        assertTrue(PhoneOriginalRule.allows(sent, detail("m")))

        assertFalse("백업 전", PhoneOriginalRule.allows(sent, detail("m", backedUpAt = null)))
        ProcessingStatus.entries.filter { it != ProcessingStatus.READY }.forEach {
            assertFalse("$it", PhoneOriginalRule.allows(sent, detail("m", processing = it)))
        }
        OriginalState.entries.filter { it != OriginalState.STORED }.forEach { assertFalse("$it", PhoneOriginalRule.allows(sent, detail("m", original = it))) }
        listOf(UploadItem.QUEUED, UploadItem.FAILED).forEach { assertFalse(it, PhoneOriginalRule.allows(upload("m", state = it), detail("m"))) }
    }

    @Test
    fun `다른 사진이나 다른 내용의 파일은 지우지 않는다`() {
        assertFalse(PhoneOriginalRule.allows(upload("m", role = UploadRole.PLAYBACK), detail("m")))
        assertFalse(PhoneOriginalRule.allows(upload("m"), detail("x")))
        assertFalse(PhoneOriginalRule.allows(upload("m", sha = "1"), detail("m", sha = "2")))
        assertFalse(PhoneOriginalRule.allows(upload("m").copy(request = "깨진 값"), detail("m")))
    }

    @Test
    fun `서버와 휴대폰을 모두 확인한 원본만 고른다`() = runBlocking {
        val good = sha("그대로")
        suspend fun sent(id: String, number: Int, content: String?) {
            db.uploads().save(upload(id, uri = uri(number), sha = good))
            content?.let { files[uri(number)] = it }
        }
        sent("ok", 1, "그대로")
        sent("edited", 2, "편집함")
        sent("deleted", 3, null)
        sent("not-backed-up", 4, "그대로")
        sent("offline", 5, "그대로")
        db.uploads().save(upload("copy", uri = "file:///data/uploads/a.jpg", sha = good))
        db.uploads().save(upload("waiting", uri = uri(6), sha = good, state = UploadItem.QUEUED))
        api.onMedia = { id ->
            if (id == "offline") throw java.io.IOException()
            detail(id, sha = good, backedUpAt = if (id == "not-backed-up") null else "2027-01-11T00:00:00Z")
        }

        val check = originals.check(listOf("ok", "edited", "deleted", "not-backed-up", "offline", "copy", "waiting", "web"))
        assertEquals(listOf(PhoneOriginal("ok", uri(1), 100)), check.ready)
        assertEquals(4, check.blocked)
        // 이 휴대폰의 갤러리에서 올리지 않은 사진은 서버에 묻지 않는다.
        assertEquals(setOf("ok", "edited", "deleted", "not-backed-up", "offline"), api.asked.toSet())
    }

    @Test
    fun `갤러리의 사진과 동영상 주소만 받는다`() {
        assertTrue(PhoneOriginals.isGallery(uri(1).toUri()))
        assertTrue(PhoneOriginals.isGallery(uri(1, "video").toUri()))
        listOf(
            "file:///sdcard/a.jpg", "content://media/picker/0/com.android.providers.media.photopicker/media/1", "content://media/external_primary/file/1",
            "content://other/external_primary/images/media/1", "content://media/external_primary/images/media",
        ).forEach { assertFalse(it, PhoneOriginals.isGallery(it.toUri())) }
    }

    @Test
    fun `지운 원본은 자동 올리기의 기록에서도 뺀다`() = runBlocking {
        db.scanItems().save(listOf(ScanItemRow(uri(1), 1, "image/jpeg", 1, null, null, "t1", ScanItemRow.UPLOAD)))
        originals.forget(listOf(uri(1)))
        assertNull(db.scanItems().find(uri(1)))
    }
}
