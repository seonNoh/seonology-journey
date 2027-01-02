package com.seonology.journey.feature.media.share

import android.content.ClipData
import android.content.ClipDescription
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.PersistableBundle
import androidx.activity.compose.LocalActivity
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.feature.media.MediaNavigation
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.ShareLinksKey
import kotlinx.coroutines.launch
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import com.seonology.journey.core.designsystem.R as Design

/** 공유 링크의 화면 */
fun EntryProviderScope<NavKey>.shareEntries(nav: MediaNavigation) {
    entry<ShareLinksKey> { ShareLinksRoute(nav.back) }
}

@Composable
internal fun ShareLinksRoute(
    onBack: () -> Unit,
    viewModel: ShareViewModel = hiltViewModel<ShareViewModel, ShareViewModel.Factory>(key = "share-all", creationCallback = { it.create(null) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LifecycleResumeEffect(viewModel) {
        viewModel.load()
        onPauseOrDispose { }
    }
    ShareLinksScreen(state, viewModel::revoke, viewModel::load, onBack)
}

/** 여행이나 앨범의 링크를 만들고 중지하는 시트. 앨범, 여행, 갤러리 화면에서 함께 쓴다. */
@Composable
fun ShareSheet(target: ShareTarget, onDismiss: () -> Unit) {
    val viewModel = hiltViewModel<ShareViewModel, ShareViewModel.Factory>(key = "share-${target.id}", creationCallback = { it.create(target) })
    val state by viewModel.state.collectAsStateWithLifecycle()
    val activity = LocalActivity.current
    LifecycleResumeEffect(viewModel) {
        viewModel.load()
        onPauseOrDispose { }
    }
    // 접거나 돌려서 화면을 다시 만들 때만 주소를 유지한다.
    DisposableEffect(viewModel) { onDispose { if (activity?.isChangingConfigurations != true) viewModel.forget() } }
    JourneySheet(onDismiss, title = stringResource(R.string.share_title)) {
        ShareBody(target, state, viewModel::create, viewModel::revoke, viewModel::load)
    }
}

@Composable
internal fun ShareBody(target: ShareTarget, state: ShareState, onCreate: (ShareOptions) -> Unit, onRevoke: (String) -> Unit, onReload: () -> Unit) {
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).testTag("share"), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        if (state.made != null) Made(state.made) else CreateForm(target, state.busy, onCreate)
        if (state.madeWithoutUrl) Notice(R.string.share_no_url)
        state.failure?.let { Notice(it.text(target)) }
        if (state.stopped) Notice(R.string.share_stopped)
        Column {
            SectionHeader(stringResource(R.string.share_active))
            val links = state.links
            when {
                links == null && state.loadFailure != null -> LoadFailed(state.loadFailure, onReload)
                links == null -> Sub(stringResource(R.string.share_loading))
                links.isEmpty() -> Sub(stringResource(R.string.share_none))
                else -> links.forEach { LinkRow(it, showTitle = false, state.busy, onRevoke) }
            }
        }
    }
}

@Composable
private fun CreateForm(target: ShareTarget, busy: Boolean, onCreate: (ShareOptions) -> Unit) {
    val c = JourneyTheme.colors
    var title by rememberSaveable { mutableStateOf(target.title) }
    var days by rememberSaveable { mutableIntStateOf(ShareOptions.DEFAULT_DAYS) }
    var plan by rememberSaveable { mutableStateOf(false) }
    var original by rememberSaveable { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Sub(stringResource(R.string.share_intro))
        OutlinedTextField(
            value = title, onValueChange = { title = it.take(ShareOptions.MAX_TITLE) }, modifier = Modifier.fillMaxWidth().testTag("share-name"),
            textStyle = JourneyType.body, label = { Text(stringResource(R.string.share_name), style = JourneyType.sub) }, singleLine = true, shape = JourneyShape.input,
        )
        Column {
            Text(stringResource(R.string.share_period), color = c.text, style = JourneyType.bodyStrong)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                ShareOptions.DAYS.forEach { JourneyChip(stringResource(R.string.share_days, it), days == it, { days = it }, Modifier.testTag("share-days-$it")) }
            }
        }
        // 앨범에는 보여 줄 일정이 없다.
        if (target is ShareTarget.Trip) {
            Option(R.string.share_plan, R.string.share_plan_hint, plan, { plan = it }, Modifier.testTag("share-plan"))
        }
        Option(R.string.share_original, R.string.share_original_hint, original, { original = it }, Modifier.testTag("share-original"))
        JourneyButton(
            stringResource(if (busy) R.string.share_creating else R.string.share_create), { onCreate(ShareOptions(title, days, plan, original)) },
            Modifier.fillMaxWidth().testTag("share-create"), icon = JourneyIcons.Share, enabled = title.isNotBlank() && !busy,
        )
    }
}

@Composable
private fun Option(@StringRes title: Int, @StringRes hint: Int, checked: Boolean, onChange: (Boolean) -> Unit, modifier: Modifier) {
    val c = JourneyTheme.colors
    Row(
        modifier.fillMaxWidth().heightIn(min = JourneySpace.touch).toggleable(checked, role = Role.Switch, onValueChange = onChange),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(stringResource(title), color = c.text, style = JourneyType.bodyStrong)
            Text(stringResource(hint), color = c.textSub, style = JourneyType.sub)
        }
        Switch(checked, onCheckedChange = null)
    }
}

/** 만든 직후에만 나온다. 주소는 화면에 적지 않고 복사하거나 다른 앱에 넘긴다. */
@Composable
private fun Made(url: ShareUrl) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    var message by remember { mutableStateOf<Int?>(null) }
    JourneyCard(Modifier.fillMaxWidth().testTag("share-made")) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.share_made), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = c.text, style = JourneyType.bodyStrong)
            Sub(stringResource(R.string.share_once))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                JourneyButton(
                    stringResource(R.string.share_copy), {
                        scope.launch {
                            clipboard.setClipEntry(ClipEntry(clip(url)))
                            message = R.string.share_copied
                        }
                    },
                    Modifier.testTag("share-copy"), icon = JourneyIcons.Copy,
                )
                JourneyButton(
                    stringResource(R.string.share_send), { message = if (send(context, url)) null else R.string.share_no_app },
                    Modifier.testTag("share-send"), JourneyButtonStyle.Secondary, icon = JourneyIcons.Share,
                )
            }
            message?.let { Notice(it) }
        }
    }
}

/** 복사한 내용을 화면 아래에 미리 보여 주지 않도록 표시한다(안드로이드 13부터). */
internal fun clip(url: ShareUrl): ClipData = ClipData.newPlainText("", url.reveal()).apply {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        description.extras = PersistableBundle().apply { putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true) }
    }
}

internal fun sendIntent(url: ShareUrl): Intent = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, url.reveal())

private fun send(context: Context, url: ShareUrl) = runCatching { context.startActivity(Intent.createChooser(sendIntent(url), null)) }.isSuccess

/** 여행과 앨범의 링크를 모두 보여 준다. 상대가 만든 링크도 중지할 수 있다. */
@Composable
internal fun ShareLinksScreen(state: ShareState, onRevoke: (String) -> Unit, onReload: () -> Unit, onBack: () -> Unit, now: Instant = Instant.now()) {
    val links = state.links
    val (active, ended) = links.orEmpty().partition { it.status(now) == LinkStatus.ACTIVE }
    LazyColumn(
        Modifier.fillMaxSize().background(JourneyTheme.colors.bg).testTag("shares"), contentPadding = PaddingValues(bottom = LocalFloatingSpace.current),
    ) {
        item("title") {
            Row(Modifier.fillMaxWidth().padding(start = 4.dp, end = JourneySpace.page, top = 8.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack)
                Text(stringResource(R.string.share_title), Modifier.weight(1f).semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.titleLg)
            }
        }
        val page = Modifier.padding(horizontal = JourneySpace.page)
        state.failure?.let { item("failure") { Notice(it.text(null), page) } }
        if (state.stopped) item("stopped") { Notice(R.string.share_stopped, page) }
        when {
            links == null && state.loadFailure != null -> item("failed") { LoadFailed(state.loadFailure, onReload, page) }
            links == null -> item("loading") { Sub(stringResource(R.string.share_loading), page) }
            links.isEmpty() -> item("empty") {
                EmptyState(stringResource(R.string.share_empty), description = stringResource(R.string.share_empty_detail), icon = JourneyIcons.Share)
            }
        }
        if (active.isNotEmpty()) {
            item("active") { SectionHeader(stringResource(R.string.share_active), page) }
            items(active, key = { it.id }) { LinkRow(it, showTitle = true, state.busy, onRevoke, page) }
        }
        if (ended.isNotEmpty()) {
            item("ended") { SectionHeader(stringResource(R.string.share_ended), page) }
            items(ended, key = { it.id }) { LinkRow(it, showTitle = true, state.busy, onRevoke = null, page, now) }
        }
    }
}

/** [onRevoke]가 null이면 이미 끝난 링크이다. */
@Composable
private fun LinkRow(
    link: ShareLink,
    showTitle: Boolean,
    busy: Boolean,
    onRevoke: ((String) -> Unit)?,
    modifier: Modifier = Modifier,
    now: Instant = Instant.now(),
) {
    val c = JourneyTheme.colors
    var asking by rememberSaveable(link.id) { mutableStateOf(false) }
    Column(modifier.fillMaxWidth().padding(vertical = 8.dp).testTag("link-${link.id}"), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        val until = stringResource(R.string.share_until, dateTime(link.expiresAt))
        Text(if (showTitle) link.title else until, color = c.text, style = JourneyType.bodyStrong)
        val kind = stringResource(if (link.kind == ShareLink.Kind.TRIP) R.string.share_kind_trip else R.string.share_kind_album)
        Sub(listOfNotNull(kind.takeIf { showTitle }, until.takeIf { showTitle }, stringResource(R.string.share_views, link.viewCount)).joinToString(" · "))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            if (link.includePlan) StatusPill(stringResource(R.string.share_plan))
            if (link.allowOriginal) StatusPill(stringResource(R.string.share_original))
            when (link.status(now)) {
                LinkStatus.REVOKED -> StatusPill(stringResource(R.string.share_state_revoked))
                LinkStatus.EXPIRED -> StatusPill(stringResource(R.string.share_state_expired))
                LinkStatus.ACTIVE -> Unit
            }
            if (onRevoke != null) {
                JourneyButton(stringResource(R.string.share_stop), { asking = true }, Modifier.testTag("share-stop"), JourneyButtonStyle.Ghost, enabled = !busy)
            }
        }
    }
    if (asking && onRevoke != null) {
        ConfirmDialog(
            title = stringResource(R.string.share_stop_title), confirmLabel = stringResource(R.string.share_stop),
            onConfirm = {
                asking = false
                onRevoke(link.id)
            },
            onDismiss = { asking = false }, message = stringResource(R.string.share_stop_message), destructive = true,
        )
    }
}

@Composable
private fun LoadFailed(failure: ShareFailure, onReload: () -> Unit, modifier: Modifier = Modifier) = Column(modifier.fillMaxWidth()) {
    Notice(failure.text(null))
    JourneyButton(stringResource(R.string.album_retry), onReload, style = JourneyButtonStyle.Ghost, icon = JourneyIcons.Refresh)
}

@StringRes
private fun ShareFailure.text(target: ShareTarget?): Int = when (this) {
    ShareFailure.OFFLINE -> R.string.share_offline
    ShareFailure.UNSENT -> if (target is ShareTarget.Trip) R.string.share_unsent_trip else R.string.share_unsent_album
    ShareFailure.GONE -> R.string.share_gone
    ShareFailure.SERVER -> R.string.share_server
}

private val DATE_TIME = DateTimeFormatter.ofPattern("yyyy.M.d HH:mm")

/** 만료 시각은 휴대폰의 시간대로 표시한다. */
private fun dateTime(iso: String): String =
    runCatching { OffsetDateTime.parse(iso).atZoneSameInstant(ZoneId.systemDefault()).format(DATE_TIME) }.getOrDefault(iso)

@Composable
private fun Notice(@StringRes text: Int, modifier: Modifier = Modifier) =
    Text(stringResource(text), modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = JourneyTheme.colors.text, style = JourneyType.sub)

@Composable
private fun Sub(text: String, modifier: Modifier = Modifier) = Text(text, modifier, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
