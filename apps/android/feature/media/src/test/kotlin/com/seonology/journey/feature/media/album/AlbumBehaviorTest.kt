package com.seonology.journey.feature.media.album

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.paging.PagingData
import androidx.paging.compose.collectAsLazyPagingItems
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class AlbumBehaviorTest {
    @get:Rule
    val compose = createComposeRule()

    private val items = listOf("a", "b", "c").map { photo(it, caption = "설명 $it") }
    private var state by mutableStateOf(AlbumState(loading = false, id = "album", title = "교토", items = items, cover = items[0]))
    private var fold by mutableStateOf(JourneyFold())
    private val log = mutableListOf<String>()

    private fun show() = compose.setContent {
        JourneyTestContent {
            AlbumScreen(
                state,
                AlbumActions(
                    onOpen = { log += "open $it" }, onPanel = { log += "panel $it" }, onEdit = { log += "edit $it" }, onToggle = { log += "toggle $it" },
                    onMove = { log += "move $it" }, onCancel = { log += "cancel" }, onFinish = { log += "finish" }, onDismiss = { log += "dismiss ${it.opId}" },
                ),
                fold,
            )
        }
    }

    @Test
    fun `사진을 누르면 크게 보고 길게 누르면 그 사진을 고른 채 편집한다`() {
        show()
        compose.onNodeWithTag("photo-b").performClick()
        compose.onNodeWithTag("photo-c").performTouchInput { longClick() }
        compose.onNodeWithTag("album-share").performClick()
        assertEquals(listOf("open b", "edit c", "panel SHARE"), log)
    }

    @Test
    fun `순서를 바꾼 뒤 취소하면 먼저 묻는다`() {
        state = state.copy(draft = AlbumDraft(listOf("a", "b", "c")))
        show()
        compose.onNodeWithTag("remove").assertIsNotEnabled()
        compose.onNodeWithTag("photo-a").performClick()
        compose.onNodeWithTag("edit-cancel").performClick()
        assertEquals(listOf("toggle a", "cancel"), log)

        log.clear()
        state = state.copy(draft = AlbumDraft(listOf("a", "b", "c"), listOf("b", "a", "c"), setOf("a", "b")))
        compose.onNodeWithText("2장 선택").assertIsDisplayed()
        compose.onNodeWithTag("set-cover").assertIsNotEnabled() // 표지는 한 장만 고른다
        compose.onNodeWithTag("move-last").performClick()
        compose.onNodeWithTag("edit-cancel").performClick()
        assertEquals(listOf("move LAST"), log)
        compose.onNodeWithTag("confirm-ok").performClick()
        assertEquals(listOf("move LAST", "cancel"), log)
    }

    @Test
    fun `상대가 먼저 고쳤으면 최신 순서와 함께 안내한다`() {
        state = state.copy(problem = AlbumProblem("op", "album", AlbumProblem.Kind.CHANGED))
        show()
        compose.onNodeWithText("지금 보이는 최신 순서에서 사진을 다시 골라 주세요", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("problem-ok").performClick()
        assertEquals(listOf("dismiss op"), log)
    }

    @Test
    @Config(qualifiers = Devices.UNFOLDED)
    fun `책처럼 접으면 왼쪽은 표지와 목록이고 오른쪽은 고른 사진이다`() {
        fold = JourneyFold(FoldPosture.BOOK, Rect(1_100f, 0f, 1_105f, 2_362f))
        show()
        val middle = compose.onNodeWithTag("album").getUnclippedBoundsInRoot().right
        assertTrue(compose.onNodeWithTag("album-cover").getUnclippedBoundsInRoot().right <= middle)
        assertTrue(compose.onNodeWithTag("photo-c").getUnclippedBoundsInRoot().right <= middle)
        assertTrue(compose.onNodeWithTag("album-photo").getUnclippedBoundsInRoot().left >= middle)
        compose.onNodeWithText("1 / 3").assertIsDisplayed()
        compose.onNodeWithTag("photo-previous").assertIsNotEnabled()

        compose.onNodeWithTag("photo-c").performClick() // 화면을 옮기지 않고 오른쪽만 바꾼다
        compose.onNodeWithText("설명 c").assertIsDisplayed()
        compose.onNodeWithTag("photo-next").assertIsNotEnabled()
        compose.onNodeWithTag("photo-previous").performClick()
        compose.onNodeWithText("설명 b").assertIsDisplayed()
        assertTrue(log.isEmpty())

        // 펼쳤다가 다시 접어도 고른 사진이 그대로이다.
        fold = JourneyFold()
        compose.onNodeWithTag("album-photo").assertDoesNotExist()
        fold = JourneyFold(FoldPosture.BOOK, Rect(1_100f, 0f, 1_105f, 2_362f))
        compose.onNodeWithText("설명 b").assertIsDisplayed()
        compose.onNodeWithTag("album-photo-open").performClick()
        assertEquals(listOf("open b"), log)

        // 오른쪽에 보이던 사진이 앨범에서 빠지면 첫 사진을 보여 준다.
        state = state.copy(items = items - items[1])
        compose.onNodeWithText("설명 a").assertIsDisplayed()
    }

    @Test
    fun `이미 앨범에 있는 사진은 고를 수 없고 올리는 중인 사진을 안내한다`() {
        var added: Set<String>? = null
        val pages = MutableStateFlow(PagingData.from(items)) // 값을 들고 있는 흐름이면 첫 화면에 바로 나온다
        compose.setContent { JourneyTestContent { AddPhotosBody(pages.collectAsLazyPagingItems(), setOf("a"), emptyList(), null, uploading = 2, {}) { added = it } } }
        compose.onNodeWithText("올리는 중인 2장은 올리기가 끝난 뒤 추가할 수 있습니다").assertIsDisplayed()
        compose.onNodeWithTag("candidate-a").assertIsNotEnabled()
        compose.onNodeWithTag("add-confirm").assertIsNotEnabled()
        compose.onNodeWithTag("candidate-c").assertIsEnabled().performClick()
        compose.onNodeWithTag("add-confirm").performClick()
        assertEquals(setOf("c"), added)
    }

    @Test
    fun `목록에서 이름과 여행을 정해 앨범을 만든다`() {
        val made = mutableListOf<Pair<String, String?>>()
        val albums = AlbumsState(false, tiles = listOf(AlbumTile("x", "교토", 3, null)), trips = listOf(TripChoice("t1", "겨울 여행")))
        compose.setContent { JourneyTestContent { AlbumsScreen(albums, { log += it }, { title, trip -> made += title to trip }, {}, {}) } }
        compose.onNodeWithTag("album-x").performClick()
        compose.onNodeWithTag("album-create").performClick()
        compose.onNodeWithTag("album-save").assertIsNotEnabled()
        compose.onNodeWithTag("album-name").performTextInput("벚꽃")
        compose.onNodeWithText("겨울 여행").performClick()
        compose.onNodeWithTag("album-save").performClick()
        assertEquals(listOf("x"), log)
        assertEquals(listOf<Pair<String, String?>>("벚꽃" to "t1"), made)
    }
}
