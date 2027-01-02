package com.seonology.journey.feature.media.album

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.paging.LoadState
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import androidx.paging.compose.itemKey
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.media.MediaImage
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.description
import com.seonology.journey.feature.media.isVideo

private val IDS = Saver<Set<String>, String>({ it.joinToString(",") }, { text -> text.split(',').filter(String::isNotEmpty).toSet() })

/** 앨범에 넣을 사진을 고른다. 처음에는 앨범의 여행 사진을 보여 준다. */
@Composable
internal fun AddPhotosSheet(viewModel: AlbumViewModel, state: AlbumState, onDismiss: () -> Unit) {
    val trips by viewModel.tripChoices.collectAsStateWithLifecycle()
    val trip by viewModel.pickedTrip.collectAsStateWithLifecycle()
    val uploading by viewModel.uploading.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel) { viewModel.pickFrom(state.tripId) }
    JourneySheet(onDismiss, title = stringResource(R.string.album_add_photos)) {
        AddPhotosBody(
            viewModel.candidates.collectAsLazyPagingItems(), remember(state.items) { state.items.map { it.id }.toSet() }, trips, trip, uploading, viewModel::pickFrom,
        ) {
            onDismiss()
            viewModel.add(it)
        }
    }
}

/** [inAlbum]에 있는 사진은 고를 수 없다. [uploading]은 올리는 중이라 목록에 없는 사진의 수이다. */
@Composable
internal fun AddPhotosBody(
    photos: LazyPagingItems<MediaItem>,
    inAlbum: Set<String>,
    trips: List<TripChoice>,
    trip: String?,
    uploading: Int,
    onTrip: (String?) -> Unit,
    onAdd: (Set<String>) -> Unit,
) {
    var picked by rememberSaveable(stateSaver = IDS) { mutableStateOf(emptySet<String>()) }
    Column(Modifier.testTag("add-photos"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (trips.isNotEmpty()) TripChips(trips, trip, stringResource(R.string.album_all_trips), onTrip)
        if (uploading > 0) Sub(stringResource(R.string.album_uploading, uploading), Modifier.testTag("uploading"))
        if (photos.itemCount == 0) {
            Sub(stringResource(if (photos.loadState.refresh is LoadState.Loading) R.string.album_loading else R.string.album_none_to_add))
        }
        LazyVerticalGrid(
            GridCells.Adaptive(104.dp), Modifier.fillMaxWidth().weight(1f, fill = false).heightIn(max = 480.dp), horizontalArrangement = Arrangement.spacedBy(2.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            items(photos.itemCount, key = photos.itemKey { it.id }) { index ->
                val item = photos[index] ?: return@items
                Candidate(item, item.id in inAlbum, item.id in picked) { picked = if (it) picked + item.id else picked - item.id }
            }
        }
        JourneyButton(
            stringResource(R.string.album_add_count, picked.size), { onAdd(picked) }, Modifier.fillMaxWidth().testTag("add-confirm"), enabled = picked.isNotEmpty(),
        )
    }
}

@Composable
private fun Candidate(item: MediaItem, added: Boolean, picked: Boolean, onChange: (Boolean) -> Unit) {
    val description = item.description()
    val already = stringResource(R.string.album_already_in)
    Box(
        Modifier.aspectRatio(1f).testTag("candidate-${item.id}").toggleable(picked, enabled = !added, role = Role.Checkbox, onValueChange = onChange).semantics {
            contentDescription = description
            if (added) stateDescription = already
        },
    ) {
        MediaImage(item, large = false, {}, Modifier.fillMaxSize().alpha(if (added) 0.4f else 1f))
        if (item.isVideo) Badge(JourneyIcons.PlayFilled, Modifier.align(Alignment.BottomStart))
        if (added || picked) Badge(JourneyIcons.Check, Modifier.align(Alignment.TopEnd), strong = picked)
    }
}

@Composable
private fun Sub(text: String, modifier: Modifier = Modifier) = Text(text, modifier, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
