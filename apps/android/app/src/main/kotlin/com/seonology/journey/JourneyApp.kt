package com.seonology.journey

import androidx.compose.animation.ContentTransform
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.navigation3.rememberViewModelStoreNavEntryDecorator
import androidx.navigation3.runtime.NavEntry
import androidx.navigation3.runtime.NavKey
import androidx.navigation3.runtime.entryProvider
import androidx.navigation3.runtime.rememberDecoratedNavEntries
import androidx.navigation3.runtime.rememberNavBackStack
import androidx.navigation3.runtime.rememberSaveableStateHolderNavEntryDecorator
import androidx.navigation3.ui.NavDisplay
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.designsystem.CaptureAction
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyMotion
import com.seonology.journey.feature.ledger.ExpenseEntryKey
import com.seonology.journey.feature.ledger.LedgerNavigation
import com.seonology.journey.feature.ledger.ReceiptCaptureKey
import com.seonology.journey.feature.ledger.ReceiptKey
import com.seonology.journey.feature.ledger.TransactionKey
import com.seonology.journey.feature.ledger.ledgerEntries
import com.seonology.journey.feature.ledger.receipt.ReceiptCaptureRoute
import com.seonology.journey.feature.ledger.receipt.ReceiptNavigation
import com.seonology.journey.feature.ledger.receipt.ReceiptRoute
import com.seonology.journey.feature.media.CaptureKey
import com.seonology.journey.feature.media.CaptureRoute
import com.seonology.journey.feature.media.GalleryKey
import com.seonology.journey.feature.media.GalleryRoute
import com.seonology.journey.feature.media.rememberMediaPicker
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.settings.SettingsRoute
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.TodayRoute
import com.seonology.journey.feature.today.review.ReviewKey
import com.seonology.journey.feature.today.review.ReviewRoute
import com.seonology.journey.feature.trips.TripPlanKey
import com.seonology.journey.feature.trips.TripsNavigation
import com.seonology.journey.feature.trips.tripsEntries
import kotlinx.coroutines.launch
import com.seonology.journey.core.designsystem.R as Design

/** [target]은 알림이나 바로가기로 열었을 때 갈 화면. 이동한 뒤에 [onTargetOpened]를 부른다. */
@Composable
fun JourneyApp(viewModel: AppViewModel, gate: LedgerGate, target: AppTarget?, onTargetOpened: () -> Unit) {
    val status by viewModel.status.collectAsStateWithLifecycle()
    var signingIn by rememberSaveable { mutableStateOf(false) }
    if (status == AuthStatus.SignedOut) {
        LoginRoute(viewModel)
        return
    }
    LaunchedEffect(status) { if (status == AuthStatus.SignedIn) signingIn = false }
    val nav = rememberAppNavigation()
    LaunchedEffect(target) {
        if (target == null) return@LaunchedEffect
        signingIn = false
        nav.open(target, if (target.needsTrip) viewModel.activeTrip() else null)
        onTargetOpened()
    }
    if (signingIn) LoginRoute(viewModel, onClose = { signingIn = false }) else MainRoute(nav, viewModel, gate, onLogin = { signingIn = true })
}

@Composable
private fun rememberAppNavigation(): AppNavigation {
    val tab = rememberSaveable { mutableStateOf(AppTab.TODAY) }
    val stacks = AppTab.entries.associateWith { rememberNavBackStack(it.root) }
    return remember { AppNavigation(tab, stacks) }
}

@Composable
private fun MainRoute(nav: AppNavigation, viewModel: AppViewModel, gate: LedgerGate, onLogin: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val notice by viewModel.notice.collectAsStateWithLifecycle()
    val pick = rememberMediaPicker { viewModel.addMedia(it, nav.tripId) }
    LaunchedEffect(viewModel, context) { viewModel.added.collect { snackbar.showSnackbar(it.message(context)) } }

    val me by viewModel.me.collectAsStateWithLifecycle()
    val captureReceipt = { nav.navigate(ReceiptCaptureKey(nav.tripId)) }

    val actions = listOf(
        CaptureAction("receipt", stringResource(R.string.capture_receipt), JourneyIcons.Receipt, captureReceipt),
        CaptureAction("expense", stringResource(R.string.capture_expense), JourneyIcons.Ledger) { nav.navigate(ExpenseEntryKey(nav.tripId)) },
        CaptureAction("camera", stringResource(Design.string.capture_camera), JourneyIcons.Camera) {
            scope.launch { nav.navigate(CaptureKey(nav.tripId ?: viewModel.activeTrip())) }
        },
        CaptureAction("photos", stringResource(Design.string.capture_photos), JourneyIcons.Photos, pick),
    )
    AppFrame(
        selected = nav.tab, onSelect = nav::select, actions = actions, onLongCapture = captureReceipt, fullScreen = nav.top.fullScreen, snackbar = snackbar,
    ) { frame ->
        val screens = screens(nav, viewModel, gate, me, frame, onLogin)
        val stacks = AppTab.entries.associateWith { tab ->
            rememberDecoratedNavEntries(
                backStack = nav.stacks.getValue(tab),
                entryDecorators = listOf(rememberSaveableStateHolderNavEntryDecorator(), rememberViewModelStoreNavEntryDecorator()),
                entryProvider = { key ->
                    val screen = screens(key)
                    // 같은 여행을 두 메뉴에서 열 수 있으므로 화면의 상태를 메뉴마다 나눈다.
                    NavEntry(key, "${tab.name}:${screen.contentKey}", screen.metadata) {
                        ScreenFrame(key, frame, notice, onLogin, gate) { screen.Content() }
                    }
                },
            )
        }
        NavDisplay(
            // 어느 메뉴의 첫 화면에서든 뒤로 가면 오늘이 나온다.
            entries = if (nav.tab == AppTab.TODAY) stacks.getValue(AppTab.TODAY) else stacks.getValue(AppTab.TODAY) + stacks.getValue(nav.tab),
            transitionSpec = { fade() },
            popTransitionSpec = { fade() },
            onBack = nav::back,
        )
    }
}

private fun fade(): ContentTransform = fadeIn(tween(JourneyMotion.SCREEN)) togetherWith fadeOut(tween(JourneyMotion.SCREEN))

/** [me]는 내 식별자. 아직 설정을 받지 못했으면 null이고, 그동안은 영수증의 공개 범위를 바꿀 수 없다. */
private fun screens(
    nav: AppNavigation,
    viewModel: AppViewModel,
    gate: LedgerGate,
    me: String?,
    frame: FrameSpace,
    onLogin: () -> Unit,
): (NavKey) -> NavEntry<NavKey> {
    val trips = TripsNavigation(
        navigate = nav::navigate,
        back = nav::back,
        openGallery = { nav.navigate(GalleryKey(it)) },
        mapsEnabled = BuildConfig.MAPS_ENABLED,
        sharing = viewModel.locationShare.on,
        onSharingChange = { id, on -> if (on) viewModel.locationShare.start(id, liveShareOn = true) else viewModel.locationShare.stop() },
        onTripSelected = viewModel.locationShare::onTripSelected,
        onOpenExpenseEntry = { nav.navigate(ExpenseEntryKey(it)) },
        onOpenTransaction = { nav.navigate(TransactionKey(it)) },
    )
    val ledger = LedgerNavigation(
        navigate = nav::navigate,
        back = nav::back,
        openTrip = { nav.navigate(TripPlanKey(it)) },
        openReview = { nav.navigate(ReviewKey) },
        onHideAmountsChange = viewModel::setHideAmounts,
    )
    val receipt = ReceiptNavigation(
        onBack = nav::back,
        onTransaction = { nav.navigate(TransactionKey(it)) },
        onReceipt = { nav.navigate(ReceiptKey(it)) },
        onCapture = { nav.navigate(ReceiptCaptureKey()) },
        onManual = { nav.navigate(ExpenseEntryKey()) },
    )
    return entryProvider {
        tripsEntries(trips)
        ledgerEntries(ledger)
        entry<TodayKey> {
            TodayRoute(
                onOpenTrip = { nav.navigate(TripPlanKey(it)) },
                onOpenCard = { tripId, cardId -> nav.navigate(TripPlanKey(tripId, cardId)) },
                onOpenTrips = { nav.select(AppTab.TRIPS) },
                onLogin = onLogin,
                onOpenReview = { nav.navigate(ReviewKey) },
            )
        }
        entry<ReviewKey> {
            ReviewRoute(
                onBack = nav::back,
                onOpenReceipt = { nav.navigate(ReceiptKey(it)) },
                onOpenTransaction = { nav.navigate(TransactionKey(it)) },
                onRetake = { nav.navigate(ReceiptCaptureKey(it)) },
                onEnterExpense = { nav.navigate(ExpenseEntryKey(it)) },
            )
        }
        entry<ReceiptCaptureKey> { key -> ReceiptCaptureRoute(key.tripId, onClose = nav::back) }
        entry<ReceiptKey> { key -> ReceiptRoute(key.id, receipt, mySub = me) }
        entry<GalleryKey> { key ->
            GalleryRoute(key.tripId, bottomPadding = PaddingValues(bottom = frame.bottom), onBack = if (key.tripId == null) null else nav::back)
        }
        entry<CaptureKey> { key -> CaptureRoute(key.tripId, onClose = nav::back) }
        entry<SettingsKey> { SettingsRoute(confirmUnlock = gate.confirm) }
    }
}
