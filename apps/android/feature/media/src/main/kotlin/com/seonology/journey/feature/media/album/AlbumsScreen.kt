package com.seonology.journey.feature.media.album

import android.content.res.Resources
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.IconTile
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.feature.media.AlbumKey
import com.seonology.journey.feature.media.AlbumsKey
import com.seonology.journey.feature.media.MediaImage
import com.seonology.journey.feature.media.MediaNavigation
import com.seonology.journey.feature.media.MediaViewerKey
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.ShareLinksKey
import com.seonology.journey.core.designsystem.R as Design

/** 앨범의 화면 */
fun EntryProviderScope<NavKey>.albumEntries(nav: MediaNavigation) {
    entry<AlbumsKey> { key -> AlbumsRoute(key.tripId, onOpen = { nav.navigate(AlbumKey(it)) }, onShares = { nav.navigate(ShareLinksKey) }, nav.back) }
    entry<AlbumKey> { key -> AlbumRoute(key.id, onOpen = { nav.navigate(MediaViewerKey(it, albumId = key.id)) }, nav.back) }
}

@Composable
internal fun AlbumsRoute(
    tripId: String?,
    onOpen: (String) -> Unit,
    onShares: () -> Unit,
    onBack: () -> Unit,
    viewModel: AlbumsViewModel = hiltViewModel<AlbumsViewModel, AlbumsViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel) { viewModel.opened.collect(onOpen) }
    LifecycleResumeEffect(viewModel) {
        viewModel.refresh()
        onPauseOrDispose { }
    }
    AlbumsScreen(
        state, onOpen, onCreate = { title, trip -> viewModel.create(title, trip ?: tripId) }, onShares, onBack, onDismiss = viewModel::dismiss,
        askTrip = tripId == null, onImageFailed = { viewModel.refresh(failed = true) },
    )
}

/** [askTrip]이면 앨범을 만들 때 여행을 고른다. 여행에서 열었으면 그 여행에 넣는다. */
@Composable
internal fun AlbumsScreen(
    state: AlbumsState,
    onOpen: (String) -> Unit,
    onCreate: (String, String?) -> Unit,
    onShares: () -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    onDismiss: (AlbumProblem) -> Unit = {},
    askTrip: Boolean = true,
    onImageFailed: () -> Unit = {},
) {
    var creating by rememberSaveable { mutableStateOf(false) }
    LazyVerticalGrid(
        columns = GridCells.Adaptive(160.dp), modifier = modifier.fillMaxSize().background(JourneyTheme.colors.bg).testTag("albums"),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(16.dp),
        contentPadding = PaddingValues(start = JourneySpace.page, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current),
    ) {
        full("title") {
            Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack)
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.album_list), Modifier.semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.titleLg)
                    state.tripTitle?.let { Text(it, color = JourneyTheme.colors.textSub, style = JourneyType.sub) }
                }
                JourneyIconButton(JourneyIcons.Share, stringResource(R.string.share_title), onShares, Modifier.testTag("albums-shares"))
                JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.album_create), { creating = true }, Modifier.testTag("album-create"))
            }
        }
        state.problems.forEach { full("problem-${it.opId}") { ProblemCard(it, onDismiss, onChooseTitle = { _, _ -> }) } }
        when {
            state.loading -> full("loading") { Text(stringResource(R.string.album_loading), color = JourneyTheme.colors.textSub, style = JourneyType.sub) }
            state.tiles.isEmpty() -> full("empty") {
                EmptyState(
                    stringResource(R.string.album_empty), description = stringResource(R.string.album_empty_detail), icon = JourneyIcons.Photos,
                    actionLabel = stringResource(R.string.album_create), onAction = { creating = true },
                )
            }
        }
        items(state.tiles, key = { it.id }) { Tile(it, onImageFailed) { onOpen(it.id) } }
    }
    if (creating) {
        JourneySheet({ creating = false }, title = stringResource(R.string.album_create)) {
            AlbumForm(if (askTrip) state.trips else emptyList()) { title, trip ->
                creating = false
                onCreate(title, trip)
            }
        }
    }
}

internal fun LazyGridScope.full(key: String, content: @Composable () -> Unit) = item(key = key, span = { GridItemSpan(maxLineSpan) }) { content() }

@Composable
private fun Tile(tile: AlbumTile, onImageFailed: () -> Unit, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    Column(
        Modifier.clip(JourneyShape.card).clickable(role = Role.Button, onClick = onClick).testTag("album-${tile.id}"),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Cover(tile.cover, large = false, onImageFailed, Modifier.fillMaxWidth().aspectRatio(1f).clip(JourneyShape.card))
        Column(Modifier.padding(start = 4.dp, end = 4.dp, bottom = 8.dp)) {
            Text(tile.title, color = c.text, style = JourneyType.bodyStrong)
            Text(stringResource(R.string.album_count, tile.count), color = c.textSub, style = JourneyType.sub)
        }
    }
}

/** 표지. 사진이 없는 앨범은 아이콘으로 표시한다. */
@Composable
internal fun Cover(item: MediaItem?, large: Boolean, onImageFailed: () -> Unit, modifier: Modifier) {
    if (item != null) {
        MediaImage(item, large, onImageFailed, modifier)
    } else {
        Box(modifier.background(JourneyTheme.colors.bgWeak), contentAlignment = Alignment.Center) { IconTile(JourneyIcons.Photos) }
    }
}

/** 이름과 여행. [trips]가 비었으면 여행을 묻지 않는다. */
@Composable
internal fun AlbumForm(trips: List<TripChoice>, initial: String = "", onSave: (String, String?) -> Unit) {
    var title by rememberSaveable { mutableStateOf(initial) }
    var trip by rememberSaveable { mutableStateOf<String?>(null) }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        OutlinedTextField(
            value = title, onValueChange = { title = it.take(MAX_TITLE) }, modifier = Modifier.fillMaxWidth().testTag("album-name"), textStyle = JourneyType.body,
            label = { Text(stringResource(R.string.album_name), style = JourneyType.sub) }, singleLine = true, shape = JourneyShape.input,
        )
        if (trips.isNotEmpty()) TripChips(trips, trip, stringResource(R.string.album_no_trip)) { trip = it }
        JourneyButton(
            stringResource(Design.string.action_save), { onSave(title, trip) }, Modifier.fillMaxWidth().testTag("album-save"), enabled = title.isNotBlank(),
        )
    }
}

private const val MAX_TITLE = 100

/** 여행을 고르는 줄. [none]은 여행을 고르지 않는 칩의 이름이다. */
@Composable
internal fun TripChips(trips: List<TripChoice>, selected: String?, none: String, onSelect: (String?) -> Unit) {
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        JourneyChip(none, selected == null, { onSelect(null) })
        trips.forEach { JourneyChip(it.title, selected == it.id, { onSelect(it.id) }) }
    }
}

/**
 * 고른 사진을 앨범에 넣는 시트. 갤러리의 여러 장 선택과 크게 보기에서 쓴다.
 * [onDone]에는 화면에 띄울 안내를 넘긴다. [tripId]는 새 앨범을 넣을 여행이다.
 */
@Composable
fun AddToAlbumSheet(mediaIds: List<String>, onDone: (String) -> Unit, onDismiss: () -> Unit, tripId: String? = null) {
    val viewModel = hiltViewModel<AddToAlbumViewModel>()
    val state by viewModel.state.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    LaunchedEffect(viewModel) { viewModel.done.collect { onDone(it.message(resources)) } }
    JourneySheet(onDismiss, title = stringResource(R.string.album_add_to)) {
        AddToAlbumBody(state, onAdd = { viewModel.add(it, mediaIds) }, onCreate = { viewModel.create(it, tripId, mediaIds) })
    }
}

@Composable
internal fun AddToAlbumBody(state: AddToAlbumState, onAdd: (String) -> Unit, onCreate: (String) -> Unit) {
    var creating by rememberSaveable { mutableStateOf(false) }
    if (creating) {
        AlbumForm(emptyList()) { title, _ -> onCreate(title) }
        return
    }
    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 480.dp).testTag("add-to-album")) {
        item("create") { ListRow(stringResource(R.string.album_create), Modifier.testTag("add-to-new"), icon = JourneyIcons.Plus, onClick = { creating = true }) }
        items(state.tiles, key = { it.id }) { tile ->
            ListRow(
                tile.title, Modifier.testTag("add-to-${tile.id}"), subtitle = stringResource(R.string.album_count, tile.count),
                leading = { Cover(tile.cover, large = false, {}, Modifier.size(40.dp).clip(JourneyShape.input)) }, onClick = { onAdd(tile.id) },
            )
        }
    }
}

/** 올리는 중이라 넣지 못한 사진이 있으면 함께 알린다. */
internal fun AddResult.message(resources: Resources): String = listOfNotNull(
    when {
        added > 0 -> resources.getString(R.string.album_added, added)
        already > 0 -> resources.getString(R.string.album_already)
        else -> null
    },
    if (uploading > 0) resources.getString(R.string.album_uploading, uploading) else null,
).joinToString("\n")
