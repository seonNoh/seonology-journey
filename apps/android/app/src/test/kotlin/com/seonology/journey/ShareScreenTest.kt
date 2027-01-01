package com.seonology.journey

import android.app.Application
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], application = Application::class, qualifiers = Devices.FOLDED)
class ShareScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val photo = Uri.parse("content://share/photo")
    private val document = Uri.parse("content://share/document")
    private var saved = 0

    private fun show(first: ShareState) {
        var state by mutableStateOf(first)
        compose.setContent {
            JourneyTestContent { ShareScreen(state, onChoose = { uri, kind -> state = state.choose(uri, kind) }, onSave = { saved++ }, onClose = {}) }
        }
    }

    @Test
    fun `자동으로 고른 종류를 한 번 눌러 바꾸고 저장한다`() {
        show(ShareState(listOf(ShareItem(photo, "image/jpeg", "IMG_0001.jpg", ShareKind.RECEIPT)), tripTitle = "겨울 온천 여행"))
        compose.onNodeWithTag("share-0-RECEIPT").assertIsSelected()
        compose.onNodeWithText("사진은 「겨울 온천 여행」에 올립니다").assertDoesNotExist()
        compose.onNodeWithTag("share-0-PHOTO").performClick()
        compose.onNodeWithTag("share-0-PHOTO").assertIsSelected()
        compose.onNodeWithText("사진은 「겨울 온천 여행」에 올립니다").assertIsDisplayed()
        compose.onNodeWithTag("share-save").performClick()
        assertEquals(1, saved)
    }

    @Test
    fun `글자를 읽는 동안에는 저장할 수 없다`() {
        show(ShareState(listOf(ShareItem(photo, "image/jpeg"))))
        compose.onNodeWithText("글자를 읽는 중").assertIsDisplayed()
        compose.onNodeWithTag("share-save").assertIsNotEnabled()
        compose.onNodeWithTag("share-0-RECEIPT").performClick()
        compose.onNodeWithTag("share-save").assertIsEnabled()
    }

    @Test
    fun `예약 문서는 저장할 수 없다고 알리고 영수증으로 바꿀 수 있다`() {
        show(ShareState(listOf(ShareItem(document, "application/pdf", "booking.pdf", ShareKind.BOOKING))))
        compose.onNodeWithText("예약 문서는 아직 저장할 수 없습니다", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("share-save").assertIsNotEnabled()
        compose.onNodeWithTag("share-0-RECEIPT").performClick()
        compose.onNodeWithTag("share-save").assertIsEnabled()
    }

    @Test
    fun `장소를 고르면 사진을 올리지 않는다고 알리고 저장할 수 있다`() {
        show(ShareState(listOf(ShareItem(photo, "image/png", "Screenshot_1.png", ShareKind.PHOTO)), tripTitle = "겨울 온천 여행"))
        compose.onNodeWithTag("share-0-PLACE").performClick()
        compose.onNodeWithTag("share-0-PLACE").assertIsSelected()
        compose.onNodeWithText("저장을 누르면 장소를 찾습니다", substring = true).assertIsDisplayed()
        compose.onNodeWithText("사진은 「겨울 온천 여행」에 올립니다").assertDoesNotExist()
        compose.onNodeWithTag("share-save").assertIsEnabled()
    }
}
