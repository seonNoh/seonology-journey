package com.seonology.journey.ui

import android.graphics.Bitmap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.seonology.journey.data.remote.ApiFailure
import com.seonology.journey.ui.components.AppHeader
import com.seonology.journey.ui.components.BottomBar
import com.seonology.journey.ui.components.MainTab
import com.seonology.journey.ui.components.NoticeBar
import com.seonology.journey.ui.components.TextAction
import com.seonology.journey.ui.components.Tone
import com.seonology.journey.ui.screens.CaptureScreen
import com.seonology.journey.ui.screens.GalleryScreen
import com.seonology.journey.ui.screens.LoginScreen
import com.seonology.journey.ui.screens.NewTripSheet
import com.seonology.journey.ui.screens.NearbyScreen
import com.seonology.journey.ui.screens.ScheduleScreen
import com.seonology.journey.ui.screens.SettingsScreen
import com.seonology.journey.ui.screens.TripSheet
import com.seonology.journey.ui.theme.JourneyColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** 바깥(인텐트·알림)에서 온 탭 이동 요청. [seq]가 바뀔 때마다 한 번 적용한다. */
data class TabRequest(val tab: MainTab, val seq: Int)

@Composable
fun JourneyApp(vm: AppViewModel, tabRequest: TabRequest? = null) {
    val signedIn by vm.signedIn.collectAsState()
    if (!signedIn) {
        LoginRoute(vm)
    } else {
        MainRoute(vm, tabRequest)
    }
}

@Composable
private fun LoginRoute(vm: AppViewModel) {
    val scope = rememberCoroutineScope()
    val error by vm.loginError.collectAsState()
    var busy by remember { mutableStateOf(false) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        busy = false
        vm.completeLogin(result.data)
    }
    LoginScreen(busy = busy, error = error) { method ->
        busy = true
        scope.launch {
            val intent = vm.loginIntent(method)
            if (intent == null) busy = false else launcher.launch(intent)
        }
    }
}

@Composable
private fun MainRoute(vm: AppViewModel, tabRequest: TabRequest?) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var tab by rememberSaveable { mutableStateOf(tabRequest?.tab ?: MainTab.SCHEDULE) }
    var capturing by rememberSaveable { mutableStateOf(false) }
    // 화면 회전 뒤에 같은 요청을 다시 적용하지 않도록 적용한 순번을 보존한다.
    var appliedSeq by rememberSaveable { mutableIntStateOf(tabRequest?.seq ?: -1) }
    LaunchedEffect(tabRequest) {
        if (tabRequest != null && tabRequest.seq != appliedSeq) {
            tab = tabRequest.tab
            capturing = false
            appliedSeq = tabRequest.seq
        }
    }
    var tripSheet by remember { mutableStateOf(false) }
    var newTripSheet by remember { mutableStateOf(false) }

    val trip by vm.selectedTrip.collectAsState()
    val trips by vm.trips.collectAsState()
    val days by vm.days.collectAsState()
    val cards by vm.cards.collectAsState()
    val vouchers by vm.vouchers.collectAsState()
    val online by vm.online.collectAsState()
    val failure by vm.syncFailure.collectAsState()
    val lastSync by vm.lastSyncedAt.collectAsState()
    val syncing by vm.syncing.collectAsState()

    if (capturing) {
        CaptureScreen(newFile = vm::newCaptureFile, onCaptured = { vm.enqueueCapture(it) }, onClose = { capturing = false })
        return
    }

    Column(Modifier.fillMaxSize().background(JourneyColors.White)) {
        Column(Modifier.statusBarsPadding()) {
            AppHeader(
                title = when (tab) {
                    MainTab.SCHEDULE -> trip?.title ?: "Journey"
                    else -> tab.label
                },
                onTitleClick = if (tab == MainTab.SCHEDULE) ({ tripSheet = true }) else null,
                trailing = {
                    if (tab == MainTab.SCHEDULE) TextAction("여정", { tripSheet = true })
                },
            )
            val stamp = lastSync?.let {
                DateTimeFormatter.ofPattern("M.d HH:mm").withZone(ZoneId.systemDefault()).format(Instant.ofEpochMilli(it))
            }
            when {
                !online -> NoticeBar("오프라인 · ${stamp?.let { "$it 동기화 기준" } ?: "저장된 내용 없음"}", Tone.WARNING)
                failure != null && failure != ApiFailure.Unauthorized ->
                    NoticeBar("동기화하지 못했습니다 · ${stamp ?: "-"} 기준", Tone.WARNING, "다시" to { vm.refresh() })
                syncing -> NoticeBar("동기화 중", Tone.ACTIVE)
            }
        }
        Box(Modifier.weight(1f)) {
            when (tab) {
                MainTab.SCHEDULE -> ScheduleScreen(trip, days, cards, vouchers)
                MainTab.NEARBY -> {
                    val here by vm.here.collectAsState()
                    val partner by vm.partner.collectAsState()
                    val sharing by vm.sharing.collectAsState()
                    val thumbs by vm.mapThumbnails.collectAsState()
                    NearbyScreen(
                        trip = trip,
                        cards = cards,
                        days = days,
                        here = here,
                        partner = partner,
                        sharing = sharing,
                        online = online,
                        thumbnails = thumbs,
                        onLocated = vm::loadHere,
                        onSharingChange = vm::setSharing,
                        onSnapshot = { key, bitmap ->
                            scope.launch {
                                val file = withContext(Dispatchers.IO) { saveSnapshot(context.filesDir, key, bitmap) }
                                vm.saveMapThumbnail(key, file)
                            }
                        },
                    )
                }
                MainTab.GALLERY -> {
                    val gallery by vm.gallery.collectAsState()
                    val uploads by vm.uploads.collectAsState()
                    GalleryScreen(trip, trips, days, gallery, uploads, vm::loadGallery, vm::retryUploads, vm::playableVideoUrl)
                }
                MainTab.SETTINGS -> {
                    val me by vm.me.collectAsState()
                    val expenses by vm.expenses.collectAsState()
                    val checklists by vm.checklists.collectAsState()
                    val calendars by vm.calendars.collectAsState()
                    val failedJobs by vm.failedJobs.collectAsState()
                    val settingsFailure by vm.settingsFailure.collectAsState()
                    SettingsScreen(
                        me = me,
                        trip = trip,
                        expenses = expenses,
                        checklists = checklists,
                        calendars = calendars,
                        failedJobs = failedJobs,
                        pushAvailable = vm.pushAvailable,
                        failure = settingsFailure,
                        lastSyncedAt = lastSync,
                        syncing = syncing,
                        onLoad = vm::loadSettings,
                        onToggleChecklist = vm::toggleChecklist,
                        onSyncCalendar = vm::syncCalendar,
                        onPatchCalendar = { target, sync -> vm.patchCalendar(target, sync) },
                        onRetryJob = vm::retryJob,
                        onRefresh = vm::refresh,
                        onSignOut = vm::signOut,
                    )
                }
            }
        }
        BottomBar(selected = tab, onSelect = { tab = it }, onCapture = { capturing = true })
    }

    if (tripSheet) {
        TripSheet(
            trips,
            trip?.id,
            onSelect = { vm.selectTrip(it.id); tripSheet = false },
            onNewTrip = {
                tripSheet = false
                vm.clearTripFormError()
                newTripSheet = true
            },
            onDismiss = { tripSheet = false },
        )
    }
    if (newTripSheet) {
        val tripError by vm.tripFormError.collectAsState()
        NewTripSheet(error = tripError, onSubmit = vm::createTrip, onDismiss = { newTripSheet = false })
    }
}

private fun saveSnapshot(filesDir: File, key: String, bitmap: Bitmap): File {
    val dir = File(filesDir, "maps").apply { mkdirs() }
    val file = File(dir, "$key.png")
    file.outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
    return file
}
