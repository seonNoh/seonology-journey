package com.seonology.journey.feature.media.cleanup

import android.content.Context
import android.graphics.Bitmap
import android.text.format.DateUtils
import android.util.Size
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.feature.media.R
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import com.seonology.journey.core.designsystem.R as Design

@Composable
internal fun PendingRoute(onBack: () -> Unit, viewModel: PendingViewModel = hiltViewModel()) {
    val resources = LocalResources.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    LaunchedEffect(viewModel) {
        viewModel.events.collect { event ->
            when (event) {
                is PendingEvent.Uploaded -> snackbar.showSnackbar(
                    if (event.failed == 0) resources.getString(R.string.organize_pending_uploaded, event.count)
                    else resources.getString(R.string.organize_pending_uploaded_some, event.count, event.failed),
                )
                is PendingEvent.Excluded -> {
                    val message = resources.getString(R.string.organize_pending_excluded, event.uris.size)
                    if (snackbar.showUndo(message, resources.getString(Design.string.action_undo))) viewModel.undoExclude(event.uris)
                }
            }
        }
    }
    Box(Modifier.fillMaxSize()) {
        PendingScreen(state, onBack, viewModel::toggle, viewModel::pickAll, viewModel::upload, viewModel::exclude)
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** [onUpload]에 null을 넘기면 사진마다 제안하는 여행에 올린다. */
@Composable
internal fun PendingScreen(
    state: PendingState,
    onBack: () -> Unit,
    onToggle: (String) -> Unit,
    onPickAll: (Boolean) -> Unit,
    onUpload: (String?) -> Unit,
    onExclude: () -> Unit,
) {
    var choosing by rememberSaveable { mutableStateOf(false) }
    Column(Modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        OrganizeBar(stringResource(R.string.organize_pending_title), onBack) {
            if (state.groups.isNotEmpty()) {
                val all = state.picked.size == state.all.size
                JourneyButton(
                    stringResource(if (all) R.string.organize_pick_none else R.string.organize_pick_all), { onPickAll(!all) },
                    Modifier.testTag("pick-all"), JourneyButtonStyle.Ghost,
                )
            }
        }
        if (state.groups.isEmpty()) {
            if (!state.loading) EmptyState(stringResource(R.string.organize_pending_empty), icon = JourneyIcons.CheckCircle)
            return@Column
        }
        LazyVerticalGrid(
            GridCells.Adaptive(112.dp), Modifier.weight(1f).fillMaxWidth().testTag("pending"),
            horizontalArrangement = Arrangement.spacedBy(2.dp), verticalArrangement = Arrangement.spacedBy(2.dp), contentPadding = aboveMenu(bar = state.picked.isNotEmpty()),
        ) {
            item(key = "help", span = { GridItemSpan(maxLineSpan) }) {
                Text(
                    stringResource(R.string.organize_pending_help), Modifier.padding(horizontal = JourneySpace.page, vertical = 8.dp),
                    color = JourneyTheme.colors.textSub, style = JourneyType.sub,
                )
            }
            state.groups.forEach { group ->
                item(key = "title-${group.trip?.id}", span = { GridItemSpan(maxLineSpan) }) {
                    SectionHeader(group.trip?.title ?: stringResource(R.string.organize_pending_no_trip), Modifier.padding(horizontal = JourneySpace.page))
                }
                items(group.items, key = { it.uri }, contentType = { "photo" }) { row ->
                    val taken = DateUtils.formatDateTime(LocalContext.current, row.takenAtMs, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME)
                    val type = stringResource(if (row.isVideo) R.string.media_video else R.string.media_photo)
                    Box(Modifier.aspectRatio(1f)) {
                        GalleryThumb(row, Modifier.fillMaxSize())
                        PickMark(
                            row.uri in state.picked, stringResource(R.string.organize_pick, "$type, $taken"), { onToggle(row.uri) },
                            Modifier.testTag("pick-${row.uri}"),
                        )
                    }
                }
            }
        }
        if (state.picked.isNotEmpty()) {
            PickedBar(stringResource(R.string.organize_picked_count, state.picked.size)) {
                JourneyButton(stringResource(R.string.organize_exclude), onExclude, Modifier.testTag("exclude"), JourneyButtonStyle.Secondary, enabled = !state.working)
                JourneyButton(stringResource(R.string.organize_upload), { choosing = true }, Modifier.testTag("upload"), enabled = !state.working)
            }
        }
    }
    if (choosing && state.picked.isNotEmpty()) {
        JourneySheet({ choosing = false }, title = stringResource(R.string.organize_choose_trip)) {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                if (state.suggested) {
                    ListRow(
                        stringResource(R.string.organize_suggested_trip), Modifier.testTag("trip-suggested"), icon = JourneyIcons.Check,
                        onClick = {
                            choosing = false
                            onUpload(null)
                        },
                    )
                }
                state.trips.forEach { trip ->
                    ListRow(
                        trip.title, Modifier.testTag("trip-${trip.id}"), subtitle = TimeText.range(trip.startDate, trip.endDate), icon = JourneyIcons.Trips,
                        onClick = {
                            choosing = false
                            onUpload(trip.id)
                        },
                    )
                }
            }
        }
    }
}

private val ScanItemRow.isVideo get() = mimeType.startsWith("video/")

/** 휴대폰의 사진. 갤러리가 만든 작은 그림을 쓰므로 동영상도 나온다. */
@Composable
private fun GalleryThumb(row: ScanItemRow, modifier: Modifier) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val thumb by produceState<Bitmap?>(null, row.uri) { value = thumbnail(context, row.uri) }
    Box(modifier.background(c.bgSoft), contentAlignment = Alignment.Center) {
        JourneyIcon(if (row.isVideo) JourneyIcons.Video else JourneyIcons.Image, contentDescription = null, tint = c.iconSoft)
        thumb?.let { Image(it.asImageBitmap(), contentDescription = null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
        if (row.isVideo && thumb != null) {
            Box(Modifier.align(Alignment.BottomStart).padding(4.dp).background(c.bg, JourneyShape.pill).padding(4.dp)) {
                JourneyIcon(JourneyIcons.PlayFilled, contentDescription = null, size = 16.dp, tint = c.text)
            }
        }
    }
}

private suspend fun thumbnail(context: Context, uri: String): Bitmap? = withContext(Dispatchers.IO) {
    try {
        context.contentResolver.loadThumbnail(uri.toUri(), Size(THUMB_PIXELS, THUMB_PIXELS), null)
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) { // 지웠거나 볼 권한이 없다
        null
    }
}

private const val THUMB_PIXELS = 384
