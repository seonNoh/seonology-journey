package com.seonology.journey.ui.screens

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import coil.compose.AsyncImage
import kotlinx.coroutines.launch
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.data.LocalMedia
import com.seonology.journey.data.local.UploadEntity
import com.seonology.journey.data.local.UploadState
import com.seonology.journey.domain.TimeText
import com.seonology.journey.ui.BestView
import com.seonology.journey.ui.GalleryAxis
import com.seonology.journey.ui.GalleryFilter
import com.seonology.journey.ui.GalleryScope
import com.seonology.journey.ui.components.NoticeBar
import com.seonology.journey.ui.components.Pill
import com.seonology.journey.ui.components.PillRow
import com.seonology.journey.ui.components.Tone
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens
import com.seonology.journey.ui.theme.MonoCaption

/** AI 테마 축 필터(설계서 6.6: 음식·풍경·인물·숙소). */
private val themeScenes = listOf("food" to "음식", "scenery" to "풍경", "portrait" to "인물", "lodging" to "숙소")

/** OpenAPI `Scene` 전체 값의 표시 이름. */
private val sceneLabels = mapOf(
    "food" to "음식", "scenery" to "풍경", "portrait" to "인물", "architecture" to "건축",
    "transit" to "교통", "lodging" to "숙소", "night" to "야경",
)

private fun sceneLabel(value: String?) = value?.let { sceneLabels[it] ?: it }

/**
 * 갤러리(설계서 8.3, Pace Gallery 전시 목록): 진행·예정 / 아카이브 전환, 보기 축 알약,
 * 구역마다 1px 위 구분선과 제목, 원본 비율 2열 무테두리 사진과 아래 캡션, 라이트박스.
 */
@Composable
fun GalleryScreen(
    trip: Trip?,
    trips: List<Trip>,
    days: List<TripDay>,
    items: List<LocalMedia>,
    uploads: List<UploadEntity>,
    onLoad: (GalleryScope, GalleryAxis, GalleryFilter) -> Unit,
    onRetryUploads: () -> Unit,
    resolveVideoUrl: suspend (MediaItem) -> String?,
    modifier: Modifier = Modifier,
) {
    var archive by rememberSaveable { mutableStateOf(false) }
    var axis by rememberSaveable { mutableStateOf(GalleryAxis.BY_DAY) }
    var scene by rememberSaveable { mutableStateOf<String?>(null) }
    var query by rememberSaveable { mutableStateOf("") }
    var submitted by rememberSaveable { mutableStateOf<String?>(null) }
    var best by rememberSaveable { mutableStateOf(BestView.BURST) }
    var lightbox by remember { mutableStateOf<MediaItem?>(null) }
    val scope = if (archive) GalleryScope.ARCHIVE else GalleryScope.CURRENT

    LaunchedEffect(scope, axis, scene, submitted, best, trip?.id) {
        onLoad(scope, axis, GalleryFilter(scene = scene, query = submitted, best = best))
    }

    Column(modifier.fillMaxSize().background(JourneyColors.White)) {
        val pending = uploads.count { it.state == UploadState.QUEUED }
        val failed = uploads.count { it.state == UploadState.FAILED }
        if (pending > 0 || failed > 0) {
            NoticeBar(
                listOfNotNull(
                    if (pending > 0) "업로드 대기 ${pending}건" else null,
                    if (failed > 0) "실패 ${failed}건" else null,
                ).joinToString(" · "),
                if (failed > 0) Tone.WARNING else Tone.ACTIVE,
                if (failed > 0) "다시 시도" to onRetryUploads else null,
            )
        }
        ScopeSwitcher(archive) { archive = it }
        PillRow {
            GalleryAxis.entries.forEach { a -> Pill(a.label, axis == a, { axis = a }) }
        }
        if (axis == GalleryAxis.BY_THEME) {
            SearchBox(
                value = query,
                onChange = { query = it },
                onSearch = { submitted = query.trim().ifEmpty { null } },
                onClear = {
                    query = ""
                    submitted = null
                },
            )
            PillRow {
                Pill("전체", scene == null, { scene = null })
                themeScenes.forEach { (value, label) -> Pill(label, scene == value, { scene = value }) }
            }
        }
        if (axis == GalleryAxis.BEST) {
            PillRow {
                Pill("연사 대표 컷", best == BestView.BURST, { best = BestView.BURST })
                Pill("즐겨찾기", best == BestView.FAVORITE, { best = BestView.FAVORITE })
                Pill("하이라이트", best == BestView.HIGHLIGHT, { best = BestView.HIGHLIGHT })
            }
        }
        val tripById = trips.associateBy { it.id }
        val visible = items.filter { m ->
            val t = m.item.tripId?.let { tripById[it] }
            if (archive) t?.status?.value == "completed" else t?.status?.value != "completed"
        }
        val highlight = axis == GalleryAxis.BEST && best == BestView.HIGHLIGHT
        if (visible.isEmpty()) {
            EmptyState(
                when {
                    highlight && archive -> "하이라이트는 진행·예정 여정에서 봅니다"
                    highlight -> "아직 고른 하이라이트가 없습니다"
                    else -> "사진이 없습니다"
                },
            )
            return@Column
        }
        // 하이라이트는 서버가 정한 선별 순서를 그대로 한 구역에 보인다.
        val sections = if (highlight) {
            listOf("하이라이트 ${visible.size}장" to visible.map { it.item })
        } else {
            sectionsFor(visible.map { it.item }, axis, archive, days, tripById)
        }
        LazyColumn(Modifier.fillMaxSize()) {
            sections.forEach { (title, photos) ->
                item(key = "s-$title") {
                    Column(Modifier.padding(top = JourneyDimens.Space24)) {
                        HorizontalDivider(Modifier.padding(horizontal = JourneyDimens.Gutter), thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
                        Text(
                            title,
                            style = MaterialTheme.typography.titleMedium,
                            color = JourneyColors.Text,
                            modifier = Modifier.padding(horizontal = JourneyDimens.Gutter, vertical = 12.dp),
                        )
                    }
                }
                photos.chunked(2).forEachIndexed { index, row ->
                    item(key = "r-$title-$index") {
                        Row(
                            Modifier.fillMaxWidth().padding(horizontal = JourneyDimens.Gutter),
                            horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Gutter),
                            verticalAlignment = Alignment.Top,
                        ) {
                            row.forEach { m -> PhotoTile(m, Modifier.weight(1f)) { lightbox = m } }
                            if (row.size == 1) Spacer(Modifier.weight(1f))
                        }
                    }
                }
            }
            item { Spacer(Modifier.height(JourneyDimens.Space48)) }
        }
    }
    lightbox?.let { Lightbox(it, resolveVideoUrl) { lightbox = null } }
}

private fun sectionsFor(
    items: List<MediaItem>,
    axis: GalleryAxis,
    archive: Boolean,
    days: List<TripDay>,
    trips: Map<String, Trip>,
): List<Pair<String, List<MediaItem>>> {
    val dayById = days.associateBy { it.id }
    val key: (MediaItem) -> String = when {
        archive -> { m -> m.tripId?.let { trips[it]?.title } ?: "여정 미지정" }
        axis == GalleryAxis.BY_PLACE -> { m -> m.placeLabel ?: "장소 미상" }
        axis == GalleryAxis.BY_THEME -> { m -> sceneLabel(m.aiScene?.value) ?: "분류 전" }
        else -> { m ->
            m.dayId?.let { id -> dayById[id]?.let { "Day ${it.dayNumber} · ${TimeText.monthDay(it.travelDate)}" } } ?: "일차 미지정"
        }
    }
    // 온라인 응답과 오프라인 캐시의 순서가 달라도 같은 차례로 보이도록 촬영 시각 오름차순으로 묶는다.
    return items.sortedBy { it.takenAt ?: it.createdAt }.groupBy(key).toList()
}

/** 포스터를 만들지 못해 썸네일이 없는 동영상. 갤러리 타일과 라이트박스에서 동영상 기호 타일로 보인다. */
private fun MediaItem.isVideoWithoutThumb() = mediaType == MediaType.VIDEO && thumbLgUrl == null && thumbSmUrl == null

/** 동영상 기호 타일: 4:3 회색(gray-10) 바탕. 재생 원은 [PlayBadge] 로 겹친다(웹 PhotoGrid 의 video-tile). */
@Composable
private fun VideoSymbolTile(modifier: Modifier = Modifier) {
    Box(modifier.fillMaxWidth().aspectRatio(4f / 3f).background(JourneyColors.Gray10))
}

/**
 * 재생 원: 48dp gray-100 원 가운데 22dp 흰 재생 기호(웹 PhotoGrid 의 video-badge).
 * [onClick] 이 있으면 누를 수 있는 단추가 되고, [enabled] 가 false 면 회색으로 흐리고 누를 수 없다.
 */
@Composable
private fun BoxScope.PlayBadge(enabled: Boolean = true, onClick: (() -> Unit)? = null) {
    val clickable = if (onClick != null && enabled) {
        Modifier.clickable(onClickLabel = "동영상 재생", role = Role.Button, onClick = onClick)
    } else {
        Modifier
    }
    Box(
        Modifier
            .align(Alignment.Center)
            .size(48.dp)
            .clip(CircleShape)
            .background(if (enabled) JourneyColors.Scrim else JourneyColors.Caption)
            .then(clickable),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            Icons.Filled.PlayArrow,
            contentDescription = if (onClick != null) "동영상 재생" else null,
            tint = JourneyColors.OnScrim,
            modifier = Modifier.size(22.dp),
        )
    }
}

/**
 * 원본 비율 무테두리 사진과 아래 캡션(분류·제목·시각).
 * 동영상은 썸네일(없으면 동영상 기호 타일) 가운데에 재생 원을 겹친다.
 */
@Composable
private fun PhotoTile(item: MediaItem, modifier: Modifier, onClick: () -> Unit) {
    val ratio = if ((item.widthPx ?: 0) > 0 && (item.heightPx ?: 0) > 0) item.widthPx!!.toFloat() / item.heightPx!! else 1f
    val video = item.mediaType == MediaType.VIDEO
    Column(modifier.clickable(onClick = onClick).padding(bottom = JourneyDimens.Space24)) {
        Box {
            if (item.isVideoWithoutThumb()) {
                VideoSymbolTile()
            } else {
                AsyncImage(
                    model = item.thumbLgUrl ?: item.thumbSmUrl,
                    contentDescription = item.aiCaption,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxWidth().aspectRatio(ratio).background(JourneyColors.Gray05),
                )
            }
            if (video) PlayBadge()
        }
        Spacer(Modifier.height(JourneyDimens.Space8))
        sceneLabel(item.aiScene?.value)?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = JourneyColors.TextBody) }
        Text(
            item.aiCaption ?: item.placeLabel ?: if (video) "동영상" else "사진",
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.Bold,
            color = JourneyColors.Text,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
        item.takenAt?.let {
            Text(TimeText.hourMinute(it, item.takenTz ?: "Asia/Tokyo") ?: it, style = MonoCaption, color = JourneyColors.TextBody)
        }
    }
}

/**
 * 라이트박스. 배경을 누르면 닫힌다.
 * 동영상은 포스터(없으면 동영상 기호 타일) 위 재생 원을 눌렀을 때만 원본을 외부 앱으로 연다.
 */
@Composable
private fun Lightbox(item: MediaItem, resolveVideoUrl: suspend (MediaItem) -> String?, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var opening by remember { mutableStateOf(false) }
    val video = item.mediaType == MediaType.VIDEO
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Column(
            Modifier.fillMaxSize().background(JourneyColors.White).clickable(onClick = onDismiss),
            verticalArrangement = Arrangement.Center,
        ) {
            if (video) {
                Box(Modifier.fillMaxWidth().weight(1f, fill = false)) {
                    if (item.isVideoWithoutThumb()) {
                        VideoSymbolTile()
                    } else {
                        AsyncImage(
                            model = item.thumbLgUrl ?: item.thumbSmUrl,
                            contentDescription = item.aiCaption,
                            contentScale = ContentScale.Fit,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    PlayBadge(enabled = !item.originalUrl.isNullOrBlank() && !opening) {
                        opening = true
                        scope.launch {
                            val url = resolveVideoUrl(item)
                            opening = false
                            if (url == null) {
                                Toast.makeText(context, "동영상 주소를 받지 못했습니다", Toast.LENGTH_SHORT).show()
                            } else {
                                openVideo(context, url, item.mimeType)
                            }
                        }
                    }
                }
            } else {
                AsyncImage(
                    model = item.thumbLgUrl ?: item.originalUrl ?: item.thumbSmUrl,
                    contentDescription = item.aiCaption,
                    contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxWidth().weight(1f, fill = false),
                )
            }
            Column(Modifier.padding(JourneyDimens.Gutter)) {
                Text(item.aiCaption ?: if (video) "동영상" else "사진", style = MaterialTheme.typography.titleSmall, color = JourneyColors.Text)
                Text(
                    listOfNotNull(item.placeLabel, item.aiTags.takeIf { it.isNotEmpty() }?.joinToString(" ")).joinToString(" · "),
                    style = MaterialTheme.typography.bodyMedium,
                    color = JourneyColors.Caption,
                )
            }
        }
    }
}

/** 원본 주소를 동영상 MIME 으로 외부 앱에 넘긴다. 받을 앱이 없으면 짧게 안내한다. */
private fun openVideo(context: Context, url: String, mime: String) {
    val type = mime.takeIf { it.startsWith("video/") } ?: "video/*"
    val intent = Intent(Intent.ACTION_VIEW).setDataAndType(Uri.parse(url), type)
    try {
        context.startActivity(intent)
    } catch (e: ActivityNotFoundException) {
        Toast.makeText(context, "동영상을 재생할 앱이 없습니다", Toast.LENGTH_SHORT).show()
    }
}

/**
 * AI 테마 자연어 검색창(Mobilekit .searchbox): 높이 36dp, 1px 선, 왼쪽 36dp 아이콘 칸, 본문 15sp.
 * 검색 키를 누르면 `q`로 벡터 검색을 요청한다.
 */
@Composable
private fun SearchBox(value: String, onChange: (String) -> Unit, onSearch: () -> Unit, onClear: () -> Unit) {
    Box(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Space8)
            .height(JourneyDimens.SearchHeight)
            .border(JourneyDimens.Hairline, JourneyColors.Line, RoundedCornerShape(JourneyDimens.RadiusButton)),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(Modifier.size(JourneyDimens.SearchIconBox), contentAlignment = Alignment.Center) {
            Icon(Icons.Outlined.Search, contentDescription = null, tint = JourneyColors.Caption, modifier = Modifier.size(JourneyDimens.SearchIcon))
        }
        BasicTextField(
            value = value,
            onValueChange = onChange,
            singleLine = true,
            textStyle = MaterialTheme.typography.bodyLarge.copy(color = JourneyColors.Text),
            cursorBrush = SolidColor(JourneyColors.Primary),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { onSearch() }),
            modifier = Modifier.fillMaxWidth().padding(start = JourneyDimens.SearchIconBox, end = JourneyDimens.SearchIconBox),
            decorationBox = { inner ->
                if (value.isEmpty()) Text("사진 내용으로 찾기", style = MaterialTheme.typography.bodyLarge, color = JourneyColors.Caption)
                inner()
            },
        )
        if (value.isNotEmpty()) {
            Box(
                Modifier.align(Alignment.CenterEnd).size(JourneyDimens.SearchIconBox).clickable(onClick = onClear),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Outlined.Close, contentDescription = "지우기", tint = JourneyColors.Caption)
            }
        }
    }
}
