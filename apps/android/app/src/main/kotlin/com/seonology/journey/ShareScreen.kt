package com.seonology.journey

import android.net.Uri
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import com.seonology.journey.core.designsystem.IconTile
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.R as Design

/** 공유받은 파일을 구분한 결과. 저장하기 전에 한 번 눌러 바꿀 수 있다. */
@Composable
fun ShareScreen(state: ShareState, onChoose: (Uri, ShareKind) -> Unit, onSave: () -> Unit, onClose: () -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    Column(modifier.fillMaxSize().background(c.bg).safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose, Modifier.testTag("share-close"))
            Text(stringResource(R.string.share_title), Modifier.weight(1f).semantics { heading() }, color = c.text, style = JourneyType.title)
        }
        LazyColumn(
            Modifier.weight(1f).widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = JourneySpace.page),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            itemsIndexed(state.items) { index, item -> ShareRow(index, item, enabled = !state.saving, onChoose = { onChoose(item.uri, it) }) }
        }
        Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (state.tripTitle != null && state.items.any { it.kind == ShareKind.PHOTO }) {
                Text(stringResource(R.string.share_photo_trip, state.tripTitle), color = c.textSub, style = JourneyType.sub)
            }
            JourneyButton(stringResource(Design.string.action_save), onSave, Modifier.fillMaxWidth().testTag("share-save"), enabled = state.ready)
        }
    }
}

@Composable
private fun ShareRow(index: Int, item: ShareItem, enabled: Boolean, onChoose: (ShareKind) -> Unit) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth().testTag("share-item-$index")) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            when {
                item.mimeType.startsWith("image/") ->
                    AsyncImage(item.uri, contentDescription = null, Modifier.size(56.dp).clip(JourneyShape.input), contentScale = ContentScale.Crop)
                else -> IconTile(if (item.mimeType == ShareKind.PDF) JourneyIcons.Document else JourneyIcons.Video)
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(item.name ?: stringResource(R.string.share_file, index + 1), color = c.text, style = JourneyType.bodyStrong)
                if (item.kind == null) {
                    Text(stringResource(R.string.share_reading), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = c.textSub, style = JourneyType.sub)
                }
            }
        }
        FlowRow(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            ShareKind.choices(item.mimeType).forEach { kind ->
                JourneyChip(stringResource(kind.label), item.kind == kind, { onChoose(kind) }, Modifier.testTag("share-$index-$kind"), enabled = enabled)
            }
        }
        if (item.kind == ShareKind.PLACE) {
            Text(stringResource(R.string.share_place_notice), Modifier.padding(top = 8.dp), color = c.textSub, style = JourneyType.sub)
        }
        if (item.kind == ShareKind.BOOKING) {
            Text(stringResource(R.string.share_booking_later), Modifier.padding(top = 8.dp), color = c.textSub, style = JourneyType.sub)
        }
    }
}

@get:StringRes
private val ShareKind.label: Int
    get() = when (this) {
        ShareKind.RECEIPT -> R.string.share_kind_receipt
        ShareKind.PHOTO -> R.string.share_kind_photo
        ShareKind.PLACE -> R.string.share_kind_place
        ShareKind.BOOKING -> R.string.share_kind_booking
    }
