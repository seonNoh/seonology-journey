package com.seonology.journey.feature.ledger.receipt

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.seonology.journey.api.model.ReceiptPageImage
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.ledger.R

/** 원본에서 보여 줄 줄. 같은 줄을 다시 눌러도 움직이도록 누를 때마다 [token]을 올린다. */
data class LineFocus(val line: Int, val count: Int, val token: Int)

/** 원본 사진에서의 위치. 인식 결과에는 좌표가 없어 `line / items.length`의 비율로 어림한다. */
internal object OriginalPosition {
    /** [line]이 보이는 칸의 가운데에 오는 스크롤 값. 처음과 끝을 넘지 않는다. */
    fun scrollTop(line: Int, count: Int, content: Int, view: Int): Int {
        if (count <= 0) return 0
        val center = content.toLong() * line.coerceIn(0, count) / count
        return (center - view / 2).coerceIn(0, maxOf(0, content - view).toLong()).toInt()
    }

    /** 폭이 [width]일 때의 높이. 크기를 모르는 쪽은 긴 영수증의 비율로 본다. */
    fun height(page: ReceiptPageImage, width: Int): Int {
        val imageWidth = page.widthPx?.takeIf { it > 0 } ?: 5
        val imageHeight = page.heightPx?.takeIf { page.widthPx != null && it > 0 } ?: 11
        return (width.toLong() * imageHeight / imageWidth).coerceIn(1, MAX_HEIGHT).toInt()
    }

    /** `Constraints`가 표현할 수 있는 높이 */
    private const val MAX_HEIGHT = 30_000L
}

/** 응답에는 파일 형식이 없어 주소의 확장자로 정한다. */
internal val ReceiptPageImage.isPdf: Boolean get() = url.toUri().path.orEmpty().endsWith(".pdf", ignoreCase = true)

/** 사진 한 쪽. 주소가 바뀌어도 다시 받지 않도록 캐시의 키는 영수증 번호와 쪽으로 정한다. */
@Composable
private fun PageImage(receiptId: String, page: ReceiptPageImage, onFailed: () -> Unit, modifier: Modifier) {
    val context = LocalContext.current
    val request = remember(receiptId, page.page, page.url) {
        val key = "receipt:$receiptId:${page.page}"
        ImageRequest.Builder(context).data(page.url).memoryCacheKey(key).diskCacheKey(key).build()
    }
    // 설명은 바깥에서 붙인다
    AsyncImage(request, contentDescription = null, modifier = modifier, onError = { onFailed() }, contentScale = ContentScale.FillBounds)
}

/** 원본에서 [line] 부근만 잘라 [percent]% 크기로 보여 준다. */
@Composable
internal fun OriginalCrop(receiptId: String, page: ReceiptPageImage, line: Int, count: Int, modifier: Modifier = Modifier, percent: Int = 100, onFailed: () -> Unit = {}) {
    val c = JourneyTheme.colors
    Box(modifier.clip(JourneyShape.cell).background(c.bgSoft).clipToBounds(), contentAlignment = Alignment.Center) {
        if (page.isPdf) {
            JourneyIcon(JourneyIcons.Document, contentDescription = null, tint = c.iconSoft)
        } else {
            PageImage(
                receiptId, page, onFailed,
                Modifier.layout { measurable, constraints ->
                    val width = constraints.maxWidth * percent / 100
                    val height = OriginalPosition.height(page, width)
                    val image = measurable.measure(Constraints.fixed(width, height))
                    layout(constraints.maxWidth, constraints.maxHeight) {
                        image.place((constraints.maxWidth - width) / 2, -OriginalPosition.scrollTop(line, count, height, constraints.maxHeight))
                    }
                },
            )
        }
    }
}

/** 원본 전체. [focus]가 바뀌면 그 줄로 스크롤하고 확대한다. 여러 쪽이면 이어서 보여 준다. */
@Composable
internal fun OriginalViewer(receiptId: String, pages: List<ReceiptPageImage>, focus: LineFocus?, onFailed: () -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    var percent by rememberSaveable { mutableIntStateOf(100) }
    val vertical = rememberScrollState()
    val horizontal = rememberScrollState()
    val photos = pages.filterNot { it.isPdf }

    LaunchedEffect(focus) {
        if (focus == null) return@LaunchedEffect
        percent = maxOf(percent, FOCUS_PERCENT)
        repeat(2) { withFrameNanos { } } // 확대한 크기로 다시 배치된 뒤에 움직인다
        horizontal.scrollTo(horizontal.maxValue / 2)
        vertical.animateScrollTo(vertical.topOf(focus))
    }

    Column(modifier.fillMaxSize().testTag("receipt-original")) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
        ) {
            SectionTitle(stringResource(R.string.receipt_original), Modifier.weight(1f))
            if (photos.isNotEmpty()) {
                ZOOMS.forEach { zoom -> JourneyChip(stringResource(R.string.receipt_zoom, zoom), zoom == percent, onClick = { percent = zoom }) }
            }
        }
        if (pages.isEmpty()) {
            EmptyState(stringResource(R.string.receipt_no_original), icon = JourneyIcons.Image)
            return@Column
        }
        if (focus != null && photos.isNotEmpty()) {
            Text(stringResource(R.string.receipt_position_approx), Modifier.padding(horizontal = JourneySpace.page), color = c.textSub, style = JourneyType.sub)
        }
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().background(c.bgWeak)) {
            val width = maxWidth * percent / 100
            Column(Modifier.fillMaxSize().verticalScroll(vertical).horizontalScroll(horizontal), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                for (page in pages) {
                    if (page.isPdf) {
                        JourneyButton(
                            stringResource(R.string.receipt_open_pdf), onClick = { context.openPdf(page.url) },
                            Modifier.padding(JourneySpace.page), JourneyButtonStyle.Secondary, JourneyIcons.ExternalLink,
                        )
                    } else {
                        val label = stringResource(R.string.receipt_original_page, page.page)
                        PageImage(
                            receiptId, page, onFailed,
                            Modifier.width(width).semantics { contentDescription = label }.layout { measurable, constraints ->
                                val height = OriginalPosition.height(page, constraints.maxWidth)
                                val image = measurable.measure(Constraints.fixed(constraints.maxWidth, height))
                                layout(image.width, image.height) { image.place(0, 0) }
                            },
                        )
                    }
                }
            }
        }
    }
}

private fun ScrollState.topOf(focus: LineFocus) = OriginalPosition.scrollTop(focus.line, focus.count, maxValue + viewportSize, viewportSize)

private fun Context.openPdf(url: String) {
    try {
        startActivity(Intent(Intent.ACTION_VIEW, url.toUri()))
    } catch (_: ActivityNotFoundException) {
        // 열 앱이 없는 휴대폰
    }
}

/** 접은 화면의 영수증 조각 높이 */
internal val CropHeight = 180.dp
private const val FOCUS_PERCENT = 150
private val ZOOMS = listOf(100, 150, 200)
