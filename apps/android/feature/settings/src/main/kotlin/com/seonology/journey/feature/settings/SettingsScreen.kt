package com.seonology.journey.feature.settings

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.provider.Settings
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.app.ActivityCompat
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import kotlinx.serialization.Serializable
import com.seonology.journey.core.designsystem.R as Design

@Serializable
data object SettingsKey : NavKey

/** 사람이 창을 보고 누르기에는 짧은 시간(밀리초) */
private const val SILENT_MS = 400L

/**
 * [confirmUnlock]은 가계부 잠금을 끄기 전에 부른다. `:app`이 본인 확인을 마친 뒤에 넘겨받은 함수를 실행한다.
 * [onBack]은 메뉴에 설정이 없는 좁은 화면에서만 넘긴다. [onOpenZones]는 기록 제외 구역, [onOpenHistory]는 지난 기록 가져오기를 연다.
 */
@Composable
fun SettingsRoute(
    modifier: Modifier = Modifier,
    viewModel: SettingsViewModel = hiltViewModel(),
    confirmUnlock: (onConfirmed: () -> Unit) -> Unit = { it() },
    onBack: (() -> Unit)? = null,
    onOpenZones: (() -> Unit)? = null,
    onOpenHistory: (() -> Unit)? = null,
) {
    val context = LocalContext.current
    val activity = LocalActivity.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    var permissions by remember { mutableStateOf(emptyMap<PermissionKind, PermissionState>()) }
    var asking by rememberSaveable { mutableStateOf<PermissionKind?>(null) }
    var askedAt by rememberSaveable { mutableLongStateOf(0) }
    // 권한을 허용한 뒤에 이어서 켤 기능. 허용하지 않으면 잊는다. 나중에 다른 일로 허용했을 때 저절로 켜지면 안 된다.
    var wantsUpload by rememberSaveable { mutableStateOf(false) }
    var wantsTrack by rememberSaveable { mutableStateOf<UserSettings.TrackMode?>(null) }

    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { result ->
        // 두 번 거부하면 시스템이 창을 띄우지 않고 바로 거부한다. 그때는 앱의 설정 화면에서 허용하게 한다.
        val silent = activity != null && SystemClock.elapsedRealtime() - askedAt < SILENT_MS && result.isNotEmpty() &&
            result.none { (name, granted) -> granted || ActivityCompat.shouldShowRequestPermissionRationale(activity, name) }
        if (silent) {
            asking?.let { context.openSettings(it) }
        } else {
            if (wantsUpload) viewModel.setAutoUpload(true)
            wantsTrack?.let { if (Permissions.of(context).state(PermissionKind.LOCATION) == PermissionState.Granted) viewModel.setTrackMode(it) else viewModel.trackDenied() }
        }
        asking = null
        wantsUpload = false
        wantsTrack = null
        viewModel.permissionsChanged()
    }
    fun request(kind: PermissionKind) {
        val names = Permissions.of(context).names(kind)
        if (names.isEmpty()) {
            context.openSettings(kind)
        } else {
            asking = kind
            askedAt = SystemClock.elapsedRealtime()
            launcher.launch(names.toTypedArray())
        }
    }

    // 시스템의 설정 화면이나 웹에서 돌아왔을 때도 새 상태를 읽는다.
    LifecycleResumeEffect(viewModel) {
        val current = Permissions.of(context)
        permissions = PermissionKind.entries.associateWith(current::state)
        viewModel.permissionsChanged()
        viewModel.reload()
        onPauseOrDispose { }
    }
    val resources = LocalResources.current
    LaunchedEffect(viewModel, resources) { viewModel.messages.collect { snackbar.showSnackbar(resources.getString(it)) } }

    val confirm by rememberUpdatedState(confirmUnlock)
    val actions = remember(viewModel) {
        object : SettingsActions by viewModel {
            override fun setLedgerLock(on: Boolean) = if (on) viewModel.setLedgerLock(true) else confirm { viewModel.setLedgerLock(false) }
        }
    }

    Box(modifier.fillMaxSize()) {
        SettingsScreen(
            state = state,
            permissions = permissions,
            actions = actions,
            onLanguage = {
                viewModel.setLocale(it)
                if (AppLanguage.apply(context, it)) activity?.recreate()
            },
            onConnectCalendar = { context.openWeb("${viewModel.config.webBase}/settings") },
            onRequestPermission = ::request,
            onRequestAutoUpload = {
                wantsUpload = true
                request(PermissionKind.PHOTOS)
            },
            onRequestTrack = {
                wantsTrack = it
                request(PermissionKind.LOCATION)
            },
            onBack = onBack,
            onOpenZones = onOpenZones,
            onOpenHistory = onOpenHistory,
        )
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

private fun Context.openWeb(url: String) = try {
    CustomTabsIntent.Builder().build().launchUrl(this, url.toUri())
} catch (_: ActivityNotFoundException) {
    // 브라우저가 없는 기기
}

private fun Context.openSettings(kind: PermissionKind) {
    val intent = if (kind == PermissionKind.NOTIFICATIONS) {
        Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
    } else {
        Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:$packageName".toUri())
    }
    startActivity(if (this is Activity) intent else intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
}

@Composable
fun SettingsScreen(
    state: SettingsState,
    permissions: Map<PermissionKind, PermissionState>,
    actions: SettingsActions,
    modifier: Modifier = Modifier,
    onLanguage: (AppLanguage) -> Unit = {},
    onConnectCalendar: () -> Unit = {},
    onRequestPermission: (PermissionKind) -> Unit = {},
    onRequestAutoUpload: () -> Unit = {},
    onRequestTrack: (UserSettings.TrackMode) -> Unit = {},
    onBack: (() -> Unit)? = null,
    onOpenZones: (() -> Unit)? = null,
    onOpenHistory: (() -> Unit)? = null,
) {
    var choosingTrip by rememberSaveable { mutableStateOf(false) }
    var showingLicenses by rememberSaveable { mutableStateOf(false) }
    var explaining by rememberSaveable { mutableStateOf(false) }
    var explainingPhotos by rememberSaveable { mutableStateOf(false) }
    val photos = permissions[PermissionKind.PHOTOS] == PermissionState.Granted

    Box(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = JourneySpace.section).testTag("settings"),
            verticalArrangement = Arrangement.spacedBy(JourneySpace.section),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (onBack != null) {
                    JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, Modifier.testTag("settings-back"), tint = JourneyTheme.colors.text)
                }
                Text(stringResource(R.string.settings_title), Modifier.semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.titleLg)
            }
            AccountSection(state.account, actions::askSignOut)
            LanguageSection(onLanguage)
            ThemeSection(state.theme, actions::setTheme)
            AmountsSection(state.hideAmounts, actions::setHideAmounts)
            LedgerLockSection(state.ledgerLock, actions::setLedgerLock)
            NotifySection(state.notify, state.push, actions)
            UploadSection(state.uploads, photos, actions) { on -> if (on && !photos) explainingPhotos = true else actions.setAutoUpload(on) }
            TrackSection(
                state.track, state.trips, permissions, onAllowAlways = { explaining = true },
            ) { if (it == UserSettings.TrackMode.OFF || permissions[PermissionKind.LOCATION] == PermissionState.Granted) actions.setTrackMode(it) else onRequestTrack(it) }
            PermissionSection(permissions) { if (it == PermissionKind.BACKGROUND_LOCATION) explaining = true else onRequestPermission(it) }
            PlacesSection(onOpenZones, onOpenHistory)
            TripSection(state.trip) { choosingTrip = true }
            CalendarSection(state.calendar, state.trip != null, actions, onConnectCalendar)
            JobsSection(state.jobs, actions)
            TrashSection(state.trash, actions::restoreTrip)
            SyncSection(state.lastSyncAt, state.syncing, state.waiting, actions::syncNow)
            AboutSection(state.version) { showingLicenses = true }
        }
    }

    state.signOut?.let { SignOutDialog(it, actions) }
    if (choosingTrip) {
        TripSheet(state.trips, state.tripId, onDismiss = { choosingTrip = false }) {
            choosingTrip = false
            actions.selectTrip(it)
        }
    }
    if (showingLicenses) LicenseSheet { showingLicenses = false }
    if (explainingPhotos) {
        ConfirmDialog(
            title = stringResource(R.string.uploads_auto),
            confirmLabel = stringResource(R.string.permission_continue),
            onConfirm = {
                explainingPhotos = false
                onRequestAutoUpload()
            },
            onDismiss = { explainingPhotos = false },
            message = stringResource(R.string.uploads_auto_dialog),
        )
    }
    if (explaining) {
        // 시스템의 위치 설정으로 넘어가기 전에 쓰임을 먼저 알린다.
        ConfirmDialog(
            title = stringResource(R.string.permission_background),
            confirmLabel = stringResource(R.string.permission_continue),
            onConfirm = {
                explaining = false
                onRequestPermission(PermissionKind.BACKGROUND_LOCATION)
            },
            onDismiss = { explaining = false },
            message = stringResource(R.string.permission_background_dialog),
        )
    }
}
