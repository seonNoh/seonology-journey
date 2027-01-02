package com.seonology.journey

import android.content.Context
import android.content.Intent
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.core.content.edit
import androidx.sqlite.SQLiteDriver
import androidx.sqlite.driver.AndroidSQLiteDriver
import androidx.test.core.app.ActivityScenario
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.core.database.DriverModule
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.TrackBatchRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.database.VisitBatchRow
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.media.UploadSettings
import com.seonology.journey.core.notify.NotificationTarget
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.feature.settings.UploadCounts
import dagger.hilt.android.testing.BindValue
import dagger.hilt.android.testing.HiltAndroidRule
import dagger.hilt.android.testing.HiltAndroidTest
import dagger.hilt.android.testing.HiltTestApplication
import dagger.hilt.android.testing.UninstallModules
import java.io.File
import javax.inject.Inject
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * 실제 Hilt 구성으로 앱을 연다. SQLite만 JVM에서 도는 것으로 바꾼다.
 * 네트워크는 열리지 않는 프록시로 막아 운영 서버에 요청하지 않는다.
 */
@HiltAndroidTest
@UninstallModules(DriverModule::class)
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], application = HiltTestApplication::class, qualifiers = Devices.FOLDED)
class AppStartTest {
    @get:Rule(order = 0)
    val hilt = HiltAndroidRule(this)

    @get:Rule(order = 1)
    val compose = createEmptyComposeRule()

    @BindValue
    @JvmField
    val driver: SQLiteDriver = AndroidSQLiteDriver()

    @Inject
    lateinit var runtime: AppRuntime

    @Inject
    lateinit var steps: SessionStepsImpl

    @Inject
    lateinit var db: JourneyDatabase

    @Inject
    lateinit var uploads: QueuedUploads

    @Inject
    lateinit var lock: LedgerLockController

    @Inject
    lateinit var settings: UploadSettings

    private val context: Context = RuntimeEnvironment.getApplication()
    private val proxies = listOf("http.proxyHost" to "127.0.0.1", "http.proxyPort" to "9", "https.proxyHost" to "127.0.0.1", "https.proxyPort" to "9")

    @Before
    fun prepare() {
        proxies.forEach { (name, value) -> System.setProperty(name, value) }
        WorkManagerTestInitHelper.initializeTestWorkManager(context)
    }

    @After
    fun restore() = proxies.forEach { (name, _) -> System.clearProperty(name) }

    /** 읽을 수 없는 로그인 상태를 넣으면 자료는 그대로 보여 주고 다시 로그인을 요청한다. */
    private fun expiredLogin() {
        val _ = context.getSharedPreferences("journey_auth", Context.MODE_PRIVATE).edit().putString("auth_state", "AAAA").commit()
    }

    private fun open(intent: Intent = Intent(context, MainActivity::class.java)): ActivityScenario<MainActivity> {
        hilt.inject()
        runtime.start()
        return ActivityScenario.launch(intent)
    }

    private fun waitFor(text: String) = compose.waitUntil(20_000) { compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty() }

    @Test
    fun `로그인하지 않았으면 로그인 화면만 보인다`() {
        open().use {
            compose.onNodeWithTag("login-certificate").assertIsDisplayed()
            compose.onNodeWithTag("login-password").assertIsDisplayed()
            compose.onNodeWithTag("nav-bar").assertDoesNotExist()
        }
    }

    @Test
    fun `로그인이 만료돼도 메뉴 다섯 개와 설정을 모두 열 수 있다`() {
        expiredLogin()
        open().use {
            waitFor("다시 로그인이 필요합니다")
            for ((tab, shown) in listOf("여행" to "새 여행", "사진" to "사진", "장소" to "다시 갈 곳", "가계부" to "최근 거래", "오늘" to "다음 일정")) {
                compose.onNode(hasText(tab) and hasClickAction() and isTab).performClick()
                waitFor(shown)
                compose.onNode(hasText(tab) and isTab).assertIsSelected()
            }
            compose.onNode(hasText("설정") and isTab).assertDoesNotExist()
            compose.onNodeWithTag("today-settings").performClick()
            waitFor("로그아웃")
            compose.onNode(hasText("오늘") and isTab).assertIsSelected()
            // 끝까지 올려도 떠 있는 막대가 줄의 가운데를 가릴 수 있어 좌표로 누르지 않는다.
            compose.onNodeWithTag("open-zones").performSemanticsAction(SemanticsActions.OnClick)
            compose.waitUntil(20_000) { compose.onAllNodes(hasTestTag("zones")).fetchSemanticsNodes().isNotEmpty() }
            it.onActivity { activity -> activity.onBackPressedDispatcher.onBackPressed() }
            waitFor("로그아웃")
            compose.onNodeWithTag("settings-back").performScrollTo().performClick()
            waitFor("다음 일정")
        }
    }

    @Test
    fun `알림을 누르면 여행을 열고 뒤로 가면 여행 목록이 나온다`() {
        expiredLogin()
        val intent = Intent(context, MainActivity::class.java)
            .putExtra(NotificationTarget.EXTRA_TAB, NotificationTarget.TAB_SCHEDULE).putExtra(NotificationTarget.EXTRA_TRIP, "missing")
        open(intent).use { activity ->
            waitFor("여행을 찾을 수 없습니다")
            activity.onActivity { it.onBackPressedDispatcher.onBackPressed() }
            waitFor("새 여행")
        }
    }

    @Test
    fun `바로가기로 열면 지출 입력이 나오고 뒤로 가면 오늘이 나온다`() {
        expiredLogin()
        open(Intent(context, MainActivity::class.java).putExtra(AppShortcut.EXTRA, AppShortcut.EXPENSE.id)).use { activity ->
            waitFor("지출 입력")
            activity.onActivity { it.onBackPressedDispatcher.onBackPressed() }
            waitFor("다음 일정")
        }
    }

    @Test
    fun `사진의 바로가기로 새 화면을 모두 열고 돌아온다`() {
        expiredLogin()
        open().use { activity ->
            waitFor("다시 로그인이 필요합니다")
            compose.onNode(hasText("사진") and hasClickAction() and isTab).performClick()
            for ((link, screen) in listOf("앨범" to "albums", "지도" to "map-notice", "정리할 사진" to "cleanup", "올리는 중" to "uploads", "공유 링크" to "shares")) {
                compose.waitUntil(20_000) { compose.onAllNodes(hasText(link) and hasClickAction()).fetchSemanticsNodes().isNotEmpty() }
                compose.onNode(hasText(link) and hasClickAction()).performSemanticsAction(SemanticsActions.OnClick)
                compose.waitUntil("$link 화면", 20_000) { compose.onAllNodes(hasTestTag(screen)).fetchSemanticsNodes().isNotEmpty() }
                activity.onActivity { it.onBackPressedDispatcher.onBackPressed() }
            }
            compose.waitUntil(20_000) { compose.onAllNodes(hasTestTag("gallery")).fetchSemanticsNodes().isNotEmpty() }
        }
    }

    @Test
    fun `로그아웃하면 대기열과 파일을 모두 지운다`() = runBlocking {
        hilt.inject()
        db.outbox().save(OutboxEntry(opId = "1", entity = "trip", entityId = "a", method = "PATCH", path = "trips/a", createdAt = 1))
        db.receiptUploads().save(ReceiptUploadRow(id = "r", request = "{}", createKey = "c", submitKey = "s", createdAt = 1))
        db.visitBatches().save(VisitBatchRow(id = "v", body = "{}", count = 3, createdAt = 1))
        db.uploads().save(UploadItem("u", "m", "original", "content://x/1", "{}", 1, needsWifi = false, needsCharging = false, createdAt = 1))
        db.trackBatches().save(TrackBatchRow(id = "b1", tripId = "t", body = "{}", createdAt = 1))
        db.trackBatches().save(TrackBatchRow(id = "b2", tripId = "t", body = "{}", state = TrackBatchRow.FAILED, createdAt = 1))
        assertEquals(UploadCounts(waiting = 1, receipts = 1, visits = 3, tracks = 1, failedTracks = 1), uploads.counts().first())
        settings.setPhotosWifiOnly(true)
        lock.unlock()
        val files = listOf("uploads/a.jpg", "vouchers/b.pdf", "receipts/r/page-1.jpg", "areas/jp-01.topojson").map { File(context.filesDir, it) } +
            listOf("convert/m.part", "downloads/plan.json").map { File(context.noBackupFilesDir, it) } + File(context.cacheDir, "playback/0.exo")
        files.forEach { it.parentFile!!.mkdirs(); it.writeText("x") }
        fun convertJobs() = context.getSharedPreferences("journey_convert", Context.MODE_PRIVATE)
        convertJobs().edit(commit = true) { putString("x", "x") }
        steps.clearForOtherPerson()
        assertEquals(0, db.outbox().observeWaiting().first())
        assertEquals(UploadCounts(), uploads.counts().first())
        assertFalse("다음 사람에게 잠금이 풀린 채로 넘어가지 않는다", lock.unlocked.value)
        files.forEach { assertFalse(it.path, it.exists()) }
        assertEquals(emptyMap<String, Any>(), convertJobs().all)
        assertEquals(UploadPreferences(), settings.state.value)
    }

    private companion object {
        val isTab = androidx.compose.ui.test.SemanticsMatcher.expectValue(androidx.compose.ui.semantics.SemanticsProperties.Role, androidx.compose.ui.semantics.Role.Tab)
    }
}
