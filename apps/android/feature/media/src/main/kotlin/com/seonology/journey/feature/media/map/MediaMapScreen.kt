package com.seonology.journey.feature.media.map

import android.content.Context
import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import coil3.SingletonImageLoader
import coil3.request.CachePolicy
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.request.allowHardware
import coil3.toBitmap
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.android.gms.maps.CameraUpdateFactory
import com.google.android.gms.maps.model.CameraPosition
import com.google.android.gms.maps.model.LatLng
import com.google.android.gms.maps.model.LatLngBounds
import com.google.maps.android.compose.CameraPositionState
import com.google.maps.android.compose.ComposeMapColorScheme
import com.google.maps.android.compose.GoogleMap
import com.google.maps.android.compose.MapUiSettings
import com.google.maps.android.compose.Marker
import com.google.maps.android.compose.rememberCameraPositionState
import com.google.maps.android.compose.rememberUpdatedMarkerState
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.media.MediaImage
import com.seonology.journey.feature.media.MediaMapKey
import com.seonology.journey.feature.media.MediaNavigation
import com.seonology.journey.feature.media.MediaViewerKey
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.cleanup.OrganizeBar
import com.seonology.journey.feature.media.cleanup.aboveMenu
import com.seonology.journey.feature.media.description
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlin.math.roundToInt
import com.seonology.journey.core.designsystem.R as Design

/** 지도로 보기 */
fun EntryProviderScope<NavKey>.mediaMapEntries(nav: MediaNavigation) {
    entry<MediaMapKey> { key -> MediaMapRoute(key.tripId, nav) }
}

@Composable
private fun MediaMapRoute(
    tripId: String?,
    nav: MediaNavigation,
    viewModel: MediaMapViewModel = hiltViewModel<MediaMapViewModel, MediaMapViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val context = LocalContext.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val drawable = remember(context, nav.mapsEnabled) { nav.mapsEnabled && context.hasPlayServices() }
    val camera = rememberCameraPositionState { position = CameraPosition.fromLatLngZoom(JAPAN, JAPAN_ZOOM) }
    val scope = rememberCoroutineScope()
    MediaMapScreen(
        state = state,
        available = drawable,
        onBack = nav.back,
        onOpen = { nav.navigate(MediaViewerKey(it.id, tripId)) },
        onClose = viewModel::unpick,
        onZoom = { cluster ->
            viewModel.unpick()
            scope.launch { camera.animate(CameraUpdateFactory.newLatLngZoom(LatLng(cluster.lat, cluster.lng), camera.position.zoom + ZOOM_STEP)) }
        },
        map = { PhotoMap(state, camera, viewModel::show, viewModel::pick) },
    )
}

/** 표시할 사진이 없을 때. 특정한 장소를 가리키지 않도록 일본 전체를 보여 준다. */
private val JAPAN = LatLng(36.5, 138.0)
private const val JAPAN_ZOOM = 5f
private const val ONE_PLACE_ZOOM = 14f
private const val ZOOM_STEP = 2f

private fun Context.hasPlayServices(): Boolean = GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(this) !in
    setOf(ConnectionResult.SERVICE_MISSING, ConnectionResult.SERVICE_INVALID, ConnectionResult.SERVICE_DISABLED)

/** [map]은 Google 지도이다. 화면 시험에서는 빈 상자를 넣는다. */
@Composable
internal fun MediaMapScreen(
    state: MediaMapState,
    available: Boolean,
    onBack: () -> Unit,
    onOpen: (MediaItem) -> Unit,
    onClose: () -> Unit,
    onZoom: (MapCluster) -> Unit,
    map: @Composable () -> Unit,
) {
    val c = JourneyTheme.colors
    Column(Modifier.fillMaxSize().background(c.bg)) {
        OrganizeBar(stringResource(R.string.organize_map_title), onBack)
        val notice = when {
            !available -> R.string.organize_map_unavailable
            state.ready && state.start == null -> R.string.organize_map_empty
            state.clusters.local -> R.string.organize_map_saved_only
            else -> null
        }
        if (notice != null) {
            Text(
                stringResource(notice),
                Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 4.dp).background(c.bgWeak, JourneyShape.input)
                    .padding(12.dp).semantics { liveRegion = LiveRegionMode.Polite }.testTag("map-notice"),
                color = c.textSub, style = JourneyType.sub, textAlign = TextAlign.Start,
            )
        }
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val wide = maxWidth >= WIDE
            val half = maxHeight / 2
            val content: @Composable (Modifier) -> Unit = { modifier -> Box(modifier.background(c.bgSoft)) { if (available && state.ready) map() } }
            val picked = state.picked
            if (wide) {
                Row(Modifier.fillMaxSize()) {
                    if (picked != null) Picked(picked, onOpen, onClose, onZoom, Modifier.width(360.dp).fillMaxHeight())
                    content(Modifier.weight(1f).fillMaxHeight())
                }
            } else {
                Column(Modifier.fillMaxSize()) {
                    content(Modifier.weight(1f).fillMaxWidth())
                    if (picked != null) Picked(picked, onOpen, onClose, onZoom, Modifier.fillMaxWidth().heightIn(max = half))
                }
            }
        }
    }
}

private val WIDE = 600.dp

/** 고른 묶음의 사진 */
@Composable
private fun Picked(picked: PickedCluster, onOpen: (MediaItem) -> Unit, onClose: () -> Unit, onZoom: (MapCluster) -> Unit, modifier: Modifier) {
    val c = JourneyTheme.colors
    val count = picked.cluster.count
    Column(modifier.background(c.bg).testTag("map-picked")) {
        Row(Modifier.fillMaxWidth().padding(start = JourneySpace.page, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.organize_photos, count), Modifier.weight(1f).semantics { heading() },
                color = c.text, style = JourneyType.bodyStrong,
            )
            if (count > 1) JourneyButton(stringResource(R.string.organize_map_zoom), { onZoom(picked.cluster) }, style = JourneyButtonStyle.Ghost)
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose)
        }
        if (!picked.loading && picked.items.isEmpty()) {
            Text(stringResource(R.string.organize_map_not_received), Modifier.padding(JourneySpace.page), color = c.textSub, style = JourneyType.sub)
        }
        LazyVerticalGrid(
            GridCells.Fixed(3), horizontalArrangement = Arrangement.spacedBy(2.dp), verticalArrangement = Arrangement.spacedBy(2.dp), contentPadding = aboveMenu(),
        ) {
            items(picked.items, key = { it.id }) { item ->
                val description = item.description()
                Box(Modifier.aspectRatio(1f).clickable(role = Role.Button) { onOpen(item) }.semantics { contentDescription = description }) {
                    MediaImage(item, large = false, onFailed = {}, Modifier.fillMaxSize())
                }
            }
        }
    }
}

@Composable
private fun PhotoMap(state: MediaMapState, camera: CameraPositionState, onView: (MapViewport) -> Unit, onPick: (MapCluster) -> Unit) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val density = LocalDensity.current.density
    var loaded by remember { mutableStateOf(false) }

    /** 크게 보기에서 돌아왔을 때 보던 곳을 그대로 둔다. */
    var placed by rememberSaveable { mutableStateOf(false) }

    LaunchedEffect(loaded) {
        if (!loaded) return@LaunchedEffect // CameraUpdateFactory는 지도가 뜬 뒤에만 쓸 수 있다
        val start = state.start
        if (!placed && start != null) {
            val corners = LatLng(start.south, start.west) to LatLng(start.north, start.east)
            camera.move(
                if (corners.first == corners.second) CameraUpdateFactory.newLatLngZoom(corners.first, ONE_PLACE_ZOOM)
                else CameraUpdateFactory.newLatLngBounds(LatLngBounds(corners.first, corners.second), (48 * density).toInt()),
            )
        }
        placed = true
        snapshotFlow { camera.isMoving to camera.position }.filter { (moving, _) -> !moving }.collect { (_, position) ->
            val seen = camera.projection?.visibleRegion?.latLngBounds ?: return@collect
            val bounds = MapBounds(west = seen.southwest.longitude, south = seen.southwest.latitude, east = seen.northeast.longitude, north = seen.northeast.latitude)
            onView(MapViewport(bounds, position.zoom.roundToInt()))
        }
    }

    val thumbs = rememberThumbs(state.clusters.items)
    GoogleMap(
        modifier = Modifier.fillMaxSize(),
        cameraPositionState = camera,
        uiSettings = MapUiSettings(zoomControlsEnabled = false, mapToolbarEnabled = false),
        mapColorScheme = if (c.isDark) ComposeMapColorScheme.DARK else ComposeMapColorScheme.LIGHT,
        onMapLoaded = { loaded = true },
        contentPadding = aboveMenu(bar = state.picked != null), // 사진 목록이 나오면 그 목록이 메뉴의 자리를 차지한다
    ) {
        state.clusters.items.forEach { cluster ->
            key(cluster.mediaId, cluster.lat, cluster.lng) {
                val picked = state.picked?.cluster == cluster
                val thumb = thumbs[cluster.mediaId]
                val icon = remember(cluster.count, thumb, picked, c, density) { ClusterIcon.draw(context, density, c, thumb, cluster.count, picked) }
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(cluster.lat, cluster.lng)),
                    contentDescription = stringResource(R.string.organize_photos, cluster.count),
                    anchor = Offset(0.5f, 0.5f),
                    icon = icon,
                    zIndex = if (picked) 1f else 0f,
                    onClick = {
                        onPick(cluster)
                        true
                    },
                )
            }
        }
    }
}

/** 지도에 그릴 대표 사진. 격자와 같은 디스크 캐시를 쓰므로 인터넷이 없어도 본 적이 있는 사진은 나온다. */
@Composable
private fun rememberThumbs(clusters: List<MapCluster>): Map<String, Bitmap> {
    val context = LocalContext.current
    val made = remember { mutableStateMapOf<String, Bitmap>() }
    LaunchedEffect(clusters) {
        val shown = clusters.mapTo(HashSet()) { it.mediaId }
        made.keys.filter { it !in shown }.forEach(made::remove)
        clusters.filter { it.thumbUrl != null && it.mediaId !in made }.forEach { cluster ->
            launch {
                val request = ImageRequest.Builder(context).data(cluster.thumbUrl).diskCacheKey("${cluster.mediaId}:sm")
                    .memoryCachePolicy(CachePolicy.DISABLED) // 지도에는 소프트웨어 비트맵만 쓸 수 있어 격자의 캐시와 나눈다
                    .allowHardware(false).size(ClusterIcon.THUMB_PIXELS).build()
                val result = SingletonImageLoader.get(context).execute(request)
                if (result is SuccessResult) made[cluster.mediaId] = result.image.toBitmap()
            }
        }
    }
    return made
}
