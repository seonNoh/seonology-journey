package com.seonology.journey.feature.media

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.core.media.UploadSummary
import kotlinx.serialization.Serializable
import com.seonology.journey.core.designsystem.R as Design

/** [tripId]가 null이면 모든 여행의 사진. 사진 메뉴의 첫 화면이다. */
@Serializable
data class GalleryKey(val tripId: String? = null) : NavKey

/** [bottomPadding]은 화면 아래에 떠 있는 메뉴의 높이만큼 준다. */
@Composable
fun GalleryRoute(
    tripId: String?,
    modifier: Modifier = Modifier,
    bottomPadding: PaddingValues = PaddingValues(),
    onBack: (() -> Unit)? = null,
    viewModel: GalleryViewModel = hiltViewModel<GalleryViewModel, GalleryViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val context = LocalContext.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val undoable by viewModel.undoable.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val pick = rememberMediaPicker(viewModel::add)
    var opened by rememberSaveable { mutableStateOf<String?>(null) }

    LifecycleResumeEffect(viewModel) {
        viewModel.refreshUrls()
        onPauseOrDispose { }
    }
    LaunchedEffect(viewModel) { viewModel.added.collect { snackbar.showSnackbar(it.message(context)) } }
    val undo = stringResource(Design.string.action_undo)
    val photoDeleted = stringResource(R.string.media_deleted)
    val videoDeleted = stringResource(R.string.media_video_deleted)
    LaunchedEffect(undoable) {
        undoable?.let { if (snackbar.showUndo(if (it.isVideo) videoDeleted else photoDeleted, undo)) viewModel.undo(it.id) }
    }

    Box(modifier.fillMaxSize()) {
        GalleryScreen(
            state = state,
            onFilter = viewModel::change,
            onOpen = { opened = it.id },
            onAdd = pick,
            onRetryUploads = viewModel::retryUploads,
            onReload = viewModel::reload,
            onImageFailed = { viewModel.refreshUrls(failed = true) },
            bottomPadding = bottomPadding,
            onBack = onBack,
        )
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottomPadding))
    }
    opened?.let { id ->
        MediaViewerDialog(
            items = state.items,
            startId = id,
            onClose = { opened = null },
            onFavorite = viewModel::favorite,
            onDelete = {
                opened = null
                viewModel.delete(it)
            },
            playableUrl = viewModel::playableUrl,
            onImageFailed = { viewModel.refreshUrls(failed = true) },
        )
    }
}

/** 기기의 사진 선택기를 연다. 권한이 필요 없다. */
@Composable
fun rememberMediaPicker(onPicked: (List<Uri>) -> Unit): () -> Unit {
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(), onPicked)
    return { launcher.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) }
}

@Composable
fun GalleryScreen(
    state: GalleryState,
    onFilter: ((GalleryFilter) -> GalleryFilter) -> Unit,
    onOpen: (MediaItem) -> Unit,
    onAdd: () -> Unit,
    onRetryUploads: () -> Unit,
    onReload: () -> Unit,
    modifier: Modifier = Modifier,
    onImageFailed: () -> Unit = {},
    bottomPadding: PaddingValues = PaddingValues(),
    onBack: (() -> Unit)? = null,
) {
    BoxWithConstraints(modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        LazyVerticalGrid(
            columns = if (maxWidth < WIDE) GridCells.Fixed(3) else GridCells.Adaptive(160.dp),
            modifier = Modifier.fillMaxSize().testTag("gallery"),
            contentPadding = bottomPadding,
            horizontalArrangement = Arrangement.spacedBy(GAP),
            verticalArrangement = Arrangement.spacedBy(GAP),
        ) {
            full("title") { Title(state.tripTitle ?: stringResource(Design.string.nav_photos), onAdd, onBack) }
            if (state.uploads != UploadSummary()) full("uploads") { Uploads(state.uploads, onRetryUploads) }
            full("filter") { Filters(state, onFilter) }
            state.notice?.let { full("notice") { Notice(it, onReload) } }
            if (state.sections.isEmpty() && state.notice != GalleryNotice.HIGHLIGHT_FAILED) {
                full("empty") { if (state.loading) Loading() else Empty(state.filter, onAdd) }
            }
            state.sections.forEach { section ->
                full("title-${section.key}") { SectionHeader(section.title.text(), Modifier.padding(horizontal = JourneySpace.page).padding(top = 8.dp)) }
                items(section.items, key = { "${section.key}-${it.id}" }, contentType = { "photo" }) { Tile(it, onImageFailed) { onOpen(it) } }
            }
        }
    }
}

private val WIDE = 600.dp
private val GAP = 2.dp

private fun LazyGridScope.full(key: String, content: @Composable () -> Unit) = item(key = key, span = { GridItemSpan(maxLineSpan) }) { content() }

@Composable
private fun Title(title: String, onAdd: () -> Unit, onBack: (() -> Unit)?) {
    Row(
        Modifier.fillMaxWidth().padding(start = if (onBack == null) JourneySpace.page else 4.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack)
        Text(title, Modifier.weight(1f).semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.titleLg)
        JourneyIconButton(JourneyIcons.Upload, stringResource(R.string.gallery_add), onAdd, Modifier.testTag("gallery-add"))
    }
}

@Composable
private fun Uploads(uploads: UploadSummary, onRetry: () -> Unit) {
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page).semantics { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        if (uploads.waiting > 0) StatusPill(stringResource(R.string.upload_waiting, uploads.waiting), icon = JourneyIcons.CloudUpload)
        if (uploads.failed > 0) {
            StatusPill(stringResource(R.string.upload_failed, uploads.failed), tone = StatusTone.Warning)
            JourneyButton(
                stringResource(R.string.gallery_retry), onRetry, Modifier.testTag("upload-retry"), JourneyButtonStyle.Ghost, icon = JourneyIcons.Refresh,
            )
        }
    }
}

@Composable
private fun Filters(state: GalleryState, onFilter: ((GalleryFilter) -> GalleryFilter) -> Unit) {
    val filter = state.filter
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (!state.single) {
            Chips {
                JourneyChip(stringResource(R.string.gallery_scope_current), filter.scope == GalleryScope.CURRENT, { onFilter { it.copy(scope = GalleryScope.CURRENT) } })
                JourneyChip(stringResource(R.string.gallery_scope_archive), filter.scope == GalleryScope.ARCHIVE, { onFilter { it.copy(scope = GalleryScope.ARCHIVE) } })
            }
        }
        Chips {
            GalleryAxis.entries.forEach { axis -> JourneyChip(stringResource(axis.label()), filter.axis == axis, { onFilter { it.copy(axis = axis) } }) }
        }
        when (filter.axis) {
            GalleryAxis.THEME -> {
                Search(filter.query.orEmpty()) { text -> onFilter { it.copy(query = text.trim().ifEmpty { null }) } }
                Chips {
                    THEMES.forEach { scene ->
                        val label = stringResource(scene?.let(::sceneLabel) ?: R.string.scene_all)
                        JourneyChip(label, filter.scene == scene, { onFilter { it.copy(scene = scene) } })
                    }
                }
            }

            GalleryAxis.BEST -> Chips {
                BestView.entries.forEach { best -> JourneyChip(stringResource(best.label()), filter.best == best, { onFilter { it.copy(best = best) } }) }
            }

            else -> Unit
        }
    }
}

/** 장면 필터. null은 전체이다. */
private val THEMES = listOf(null, "food", "scenery", "portrait", "lodging")

private fun GalleryAxis.label() = when (this) {
    GalleryAxis.DAY -> R.string.gallery_axis_day
    GalleryAxis.PLACE -> R.string.gallery_axis_place
    GalleryAxis.THEME -> R.string.gallery_axis_theme
    GalleryAxis.BEST -> R.string.gallery_axis_best
}

private fun BestView.label() = when (this) {
    BestView.BURST -> R.string.gallery_best_burst
    BestView.FAVORITE -> R.string.gallery_best_favorite
    BestView.HIGHLIGHT -> R.string.gallery_best_highlight
}

@Composable
private fun Chips(content: @Composable () -> Unit) {
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) { content() }
}

/** 자판의 검색 버튼을 누를 때 찾는다. */
@Composable
private fun Search(submitted: String, onSearch: (String) -> Unit) {
    var text by rememberSaveable(submitted) { mutableStateOf(submitted) }
    val keyboard = LocalSoftwareKeyboardController.current
    OutlinedTextField(
        value = text,
        onValueChange = { text = it },
        modifier = Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 4.dp).testTag("gallery-search"),
        textStyle = JourneyType.body,
        placeholder = { Text(stringResource(R.string.gallery_search_hint), style = JourneyType.body) },
        leadingIcon = { JourneyIcon(JourneyIcons.Search, contentDescription = null, size = 20.dp) },
        trailingIcon = if (text.isEmpty()) {
            null
        } else {
            {
                JourneyIconButton(
                    JourneyIcons.Close, stringResource(R.string.gallery_search_clear),
                    onClick = {
                        text = ""
                        onSearch("")
                    },
                )
            }
        },
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(
            onSearch = {
                keyboard?.hide()
                onSearch(text)
            },
        ),
        singleLine = true,
        shape = JourneyShape.input,
    )
}

@Composable
private fun Notice(notice: GalleryNotice, onReload: () -> Unit) {
    val c = JourneyTheme.colors
    Column(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp).background(c.bgWeak, JourneyShape.input)
            .padding(horizontal = 12.dp, vertical = 8.dp).semantics { liveRegion = LiveRegionMode.Polite },
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIcon(JourneyIcons.CloudOff, contentDescription = null, size = 20.dp, tint = c.textSub)
            val text = if (notice == GalleryNotice.SEARCH_OFFLINE) R.string.gallery_search_offline else R.string.gallery_highlight_failed
            Text(stringResource(text), color = c.text, style = JourneyType.sub)
        }
        JourneyButton(stringResource(R.string.gallery_retry), onReload, Modifier.align(Alignment.End), JourneyButtonStyle.Ghost)
    }
}

@Composable
private fun Loading() {
    val label = stringResource(R.string.gallery_loading)
    Box(Modifier.fillMaxWidth().heightIn(min = 160.dp), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(Modifier.semantics { contentDescription = label })
    }
}

@Composable
private fun Empty(filter: GalleryFilter, onAdd: () -> Unit) {
    val title = when {
        filter.searching -> R.string.gallery_empty_search
        filter.highlights -> R.string.gallery_empty_highlight
        filter.axis == GalleryAxis.BEST && filter.best == BestView.FAVORITE -> R.string.gallery_empty_favorite
        else -> R.string.gallery_empty
    }
    val addable = title == R.string.gallery_empty
    EmptyState(
        stringResource(title), icon = JourneyIcons.Photos,
        actionLabel = if (addable) stringResource(R.string.gallery_add) else null, onAction = if (addable) onAdd else null,
    )
}

@Composable
private fun Tile(item: MediaItem, onImageFailed: () -> Unit, onClick: () -> Unit) {
    val description = item.description()
    Box(Modifier.aspectRatio(1f).clickable(role = Role.Button, onClick = onClick).semantics { contentDescription = description }) {
        MediaImage(item, large = false, onImageFailed, Modifier.fillMaxSize())
        if (item.isVideo) Badge(JourneyIcons.PlayFilled, Modifier.align(Alignment.BottomStart))
        if (item.isFavorite) Badge(JourneyIcons.HeartFilled, Modifier.align(Alignment.BottomEnd))
    }
}

/** 어떤 사진 위에서도 보이도록 바탕을 깐 아이콘 */
@Composable
private fun Badge(icon: Int, modifier: Modifier) {
    val c = JourneyTheme.colors
    Box(modifier.padding(4.dp).size(24.dp).background(c.bg, JourneyShape.pill), contentAlignment = Alignment.Center) {
        JourneyIcon(icon, contentDescription = null, size = 16.dp, tint = c.text)
    }
}
