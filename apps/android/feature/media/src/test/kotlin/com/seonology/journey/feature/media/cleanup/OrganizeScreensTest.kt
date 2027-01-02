package com.seonology.journey.feature.media.cleanup

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.media.map.MapCluster
import com.seonology.journey.feature.media.map.MapClusters
import com.seonology.journey.feature.media.map.MapBounds
import com.seonology.journey.feature.media.map.MediaMapScreen
import com.seonology.journey.feature.media.map.MediaMapState
import com.seonology.journey.feature.media.map.PickedCluster
import com.seonology.journey.feature.media.photo
import com.seonology.journey.feature.media.trip
import com.seonology.journey.feature.media.uploads.DeviceConditions
import com.seonology.journey.feature.media.uploads.UploadRow
import com.seonology.journey.feature.media.uploads.UploadRows
import com.seonology.journey.feature.media.uploads.UploadSpeed
import com.seonology.journey.feature.media.uploads.UploadsScreen
import com.seonology.journey.feature.media.uploads.UploadsState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 화면에 넣는 자료 */
internal object OrganizeSamples {
    private fun shot(id: String, favorite: Boolean = false, type: MediaType = MediaType.PHOTO, size: Long = 4_200_000) =
        photo(id, favorite = favorite, type = type).copy(takenOn = "2027-01-10", byteSize = size)

    val burst = group(CleanupGroup.Kind.BURST, listOf(shot("cover"), shot("b"), shot("c"), shot("liked", favorite = true)), keep = listOf("cover"))
    val videos = group(CleanupGroup.Kind.LARGE_VIDEO, listOf(shot("v1", type = MediaType.VIDEO, size = 1_400_000_000), shot("v2", type = MediaType.VIDEO, size = 640_000_000)))
    val cleanup = CleanupState(groups = listOf(burst, videos), loading = false, asking = 12, uploads = UploadSummary(3, 1))

    private fun row(uri: String, trip: String?) = ScanItemRow(uri, 1_799_550_000_000, "image/jpeg", 1, null, null, trip, ScanItemRow.ASK)
    val pending = PendingState(
        listOf(PendingGroup(trip("t1", title = "Kyoto"), listOf(row("a", "t1"), row("b", "t1"))), PendingGroup(null, listOf(row("c", null)))),
        listOf(trip("t1", title = "Kyoto")), setOf("a"), loading = false,
    )

    private val items = listOf(
        upload("sending", state = UploadItem.QUEUED, size = 8_000_000, name = "PXL_20270110_010000.jpg").copy(sentBytes = 3_000_000),
        upload("failed", state = UploadItem.FAILED, name = "PXL_20270110_010001.jpg").copy(lastError = "http_400"),
        upload("play", role = UploadRole.PLAYBACK, state = UploadItem.QUEUED, size = 90_000_000, mime = "video/mp4", wifi = true),
        upload("video", state = UploadItem.QUEUED, size = 900_000_000, mime = "video/mp4", wifi = true, charging = true, name = "PXL_20270110_010002.mp4"),
        upload("paused", state = UploadItem.QUEUED, name = "PXL_20270110_010003.jpg").copy(paused = true),
    )
    val device = DeviceConditions(unmetered = false)
    val uploads = UploadSpeed().let { speed ->
        speed.observe(items.map { it.copy(sentBytes = 0) }, 0)
        speed.observe(items, 30_000)
        UploadsState(UploadRows.build(items, device, speed, 31_000), device, loading = false)
    }

    private val cluster = MapCluster("a", 35.0, 139.0, 12, null)
    val map = MediaMapState(ready = true, start = MapBounds(139.0, 35.0, 139.0, 35.0), clusters = MapClusters(listOf(cluster), local = true), picked = PickedCluster(cluster, List(5) { shot("m$it") }, loading = false))

    val request = CleanupRequest(CleanupGroup.Kind.BURST, burst.removable(), phone = 2, withPhone = true, check = PhoneCheck(listOf(PhoneOriginal("b", "u", 4_200_000)), blocked = 1))

    @Composable
    fun Cleanup(state: CleanupState = cleanup, onAsk: (List<CleanupGroup>) -> Unit = {}, onToggle: (CleanupGroup, String) -> Unit = { _, _ -> }, onOpen: (MediaItem) -> Unit = {}) =
        CleanupScreen(state, {}, {}, {}, onToggle, onAsk, onOpen, {}, {})

    @Composable
    fun Uploads(onRetry: (List<UploadRow>) -> Unit = {}, onPause: (List<UploadRow>, Boolean) -> Unit = { _, _ -> }, onMetered: (List<UploadRow>, Boolean) -> Unit = { _, _ -> }, onCancel: (UploadRow) -> Unit = {}, state: UploadsState = uploads, onSendNow: (List<UploadRow>) -> Unit = {}) =
        UploadsScreen(state, {}, onRetry, onPause, onMetered, onCancel, onSendNow)

    @Composable
    fun Pending(onUpload: (String?) -> Unit = {}) = PendingScreen(pending, {}, {}, {}, onUpload, {})

    @Composable
    fun Map() = MediaMapScreen(map, available = true, {}, {}, {}, {}) {}
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class OrganizeScreensTest {
    @get:Rule
    val compose = createComposeRule()

    private fun show(content: @Composable () -> Unit) = compose.setContent { JourneyTestContent(content = content) }

    @Test
    fun `대표와 즐겨찾기에는 선택 표시가 없고 묶음 하나나 전체를 정리한다`() {
        val asked = mutableListOf<List<CleanupGroup>>()
        val toggled = mutableListOf<String>()
        val opened = mutableListOf<String>()
        show { OrganizeSamples.Cleanup(onAsk = { asked += it }, onToggle = { _, id -> toggled += id }, onOpen = { opened += it.id }) }
        compose.onNodeWithTag("pick-cover").assertDoesNotExist()
        compose.onNodeWithTag("pick-liked").assertDoesNotExist()
        compose.onNodeWithTag("pick-b").performClick()
        assertEquals(listOf("b"), toggled)
        assertTrue(opened.isEmpty()) // 선택 표시를 눌러도 크게 보기가 열리지 않는다
        compose.onNodeWithTag("keep-${OrganizeSamples.burst.key}").performClick()
        compose.onNodeWithTag("cleanup-all").performClick()
        assertEquals(listOf(listOf(OrganizeSamples.burst), listOf(OrganizeSamples.burst)), asked)
    }

    @Test
    fun `정리하기 전에 장수와 용량을 보여 주고 백업을 확인하는 동안은 기다린다`() {
        var trashed = 0
        val request = mutableStateOf(OrganizeSamples.request.copy(check = null))
        show { CleanupConfirm(request.value, {}, { trashed++ }, {}) }
        compose.onNodeWithText("2개를 휴지통으로 옮깁니다", substring = true).assertIsDisplayed()
        compose.onNodeWithText("8.4", substring = true).assertExists()
        compose.onNodeWithTag("trash").assertIsNotEnabled()
        compose.onNodeWithTag("phone-only").assertDoesNotExist()
        request.value = OrganizeSamples.request
        compose.onNodeWithText("1개는 보관을 확인하지 못해 남깁니다", substring = true).assertExists()
        compose.onNodeWithTag("phone-only").assertIsEnabled()
        compose.onNodeWithTag("trash").performClick()
        assertEquals(1, trashed)
        request.value = OrganizeSamples.request.copy(withPhone = true, check = PhoneCheck(blocked = 2))
        compose.onNodeWithTag("phone-only").assertDoesNotExist()
        request.value = OrganizeSamples.request.copy(phone = 0, withPhone = false, check = null)
        compose.onNodeWithTag("phone-originals").assertIsNotEnabled()
    }

    @Test
    fun `모바일 데이터와 취소는 확인한 뒤에 실행한다`() {
        val calls = mutableListOf<String>()
        show {
            OrganizeSamples.Uploads(
                onMetered = { rows, allow -> calls += "$allow ${rows.map { it.item.id }}" }, onCancel = { calls += "cancel ${it.item.id}" },
                onRetry = { rows -> calls += "retry ${rows.map { it.item.id }}" },
            )
        }
        compose.onNodeWithTag("allow-metered").performClick()
        assertTrue(calls.isEmpty())
        compose.onNodeWithTag("confirm-ok").performClick()
        compose.onNodeWithTag("retry-failed").performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription("전송 취소, PXL_20270110_010000.jpg")).performClick()
        compose.onNodeWithTag("confirm-cancel").performClick()
        assertEquals(listOf("true [play]", "retry [failed]"), calls)
    }

    @Test
    fun `지금 올리기는 모바일 데이터를 쓸 파일을 확인한 뒤에 실행하고 와이파이에서는 바로 실행한다`() {
        val calls = mutableListOf<String>()
        val state = mutableStateOf(OrganizeSamples.uploads)
        show { OrganizeSamples.Uploads(onMetered = { _, _ -> calls += "metered" }, state = state.value, onSendNow = { rows -> calls += "now ${rows.map { it.item.id }}" }) }
        compose.onNodeWithTag("send-now").performClick()
        assertTrue(calls.isEmpty())
        compose.onNodeWithText("90", substring = true).assertExists() // 허용할 용량
        compose.onNodeWithTag("confirm-ok").performClick()
        state.value = OrganizeSamples.uploads.copy(device = DeviceConditions(unmetered = true))
        compose.onNodeWithTag("send-now").performClick()
        compose.onNodeWithTag("confirm-ok").assertDoesNotExist()
        assertEquals(listOf("now [play]", "now []"), calls)
        state.value = OrganizeSamples.uploads.copy(device = DeviceConditions(online = false))
        compose.onNodeWithTag("send-now").assertDoesNotExist()
    }

    @Test
    fun `확인할 사진은 여행을 고른 뒤에 올린다`() {
        val uploaded = mutableListOf<String?>()
        show { OrganizeSamples.Pending(onUpload = { uploaded += it }) }
        compose.onNodeWithTag("upload").performClick()
        assertTrue(uploaded.isEmpty())
        compose.onNodeWithTag("trip-t1").performClick()
        assertEquals(listOf<String?>("t1"), uploaded)
    }
}

/** 정리할 사진, 확인할 사진, 올리는 중, 사진 지도를 모든 조합으로 찍는다. 지도와 그림 파일은 받지 않으므로 빈 바탕과 아이콘이 나온다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class OrganizeScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private fun shoot(name: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun cleanup() = shoot("organize-cleanup") { OrganizeSamples.Cleanup() }

    @Test
    fun confirm() = shoot("organize-confirm") { Box(Modifier.padding(16.dp)) { CleanupConfirm(OrganizeSamples.request, {}, {}, {}) } }

    @Test
    fun pending() = shoot("organize-pending") { OrganizeSamples.Pending() }

    @Test
    fun uploads() = shoot("organize-uploads") { OrganizeSamples.Uploads() }

    @Test
    fun map() = shoot("organize-map") { OrganizeSamples.Map() }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices() = Devices.ALL
    }
}
