package com.seonology.journey

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.setValue
import com.seonology.journey.feature.media.album.AddToAlbumSheet
import com.seonology.journey.feature.media.download.DownloadSheet
import com.seonology.journey.feature.media.download.DownloadTarget
import com.seonology.journey.feature.media.share.ShareSheet
import com.seonology.journey.feature.media.share.ShareTarget

/** 사진과 여행에서 여는 시트 */
sealed interface MediaSheet {
    /** [tripId]는 새 앨범을 넣을 여행 */
    data class AddToAlbum(val ids: List<String>, val tripId: String?) : MediaSheet
    data class DownloadPhotos(val ids: List<String>) : MediaSheet
    data class DownloadTrip(val id: String) : MediaSheet
    data class ShareTrip(val id: String, val title: String) : MediaSheet
}

/** 시트는 한 번에 하나만 나온다. 접거나 펼쳐서 화면을 다시 만들어도 열려 있던 시트가 남는다. */
@Stable
class MediaSheets(initial: MediaSheet? = null) {
    var current by mutableStateOf(initial)
        private set

    fun open(sheet: MediaSheet) {
        current = sheet
    }

    fun close() {
        current = null
    }

    companion object {
        val Saver = listSaver<MediaSheets, String>(
            save = {
                when (val sheet = it.current) {
                    null -> emptyList()
                    is MediaSheet.AddToAlbum -> listOf("album", sheet.tripId.orEmpty()) + sheet.ids
                    is MediaSheet.DownloadPhotos -> listOf("photos") + sheet.ids
                    is MediaSheet.DownloadTrip -> listOf("trip", sheet.id)
                    is MediaSheet.ShareTrip -> listOf("share", sheet.id, sheet.title)
                }
            },
            restore = {
                MediaSheets(
                    when (it.first()) {
                        "album" -> MediaSheet.AddToAlbum(it.drop(2), it[1].ifEmpty { null })
                        "photos" -> MediaSheet.DownloadPhotos(it.drop(1))
                        "trip" -> MediaSheet.DownloadTrip(it[1])
                        else -> MediaSheet.ShareTrip(it[1], it[2])
                    },
                )
            },
        )
    }
}

/** [onMessage]에는 시트를 닫은 뒤 화면에 띄울 안내가 온다. */
@Composable
fun MediaSheetHost(sheets: MediaSheets, onMessage: (String) -> Unit) {
    when (val sheet = sheets.current) {
        null -> Unit
        is MediaSheet.AddToAlbum -> AddToAlbumSheet(
            sheet.ids,
            onDone = {
                sheets.close()
                onMessage(it)
            },
            onDismiss = sheets::close, tripId = sheet.tripId,
        )
        is MediaSheet.DownloadPhotos -> DownloadSheet(DownloadTarget.Photos(sheet.ids), onDismiss = sheets::close)
        is MediaSheet.DownloadTrip -> DownloadSheet(DownloadTarget.Trip(sheet.id), onDismiss = sheets::close)
        is MediaSheet.ShareTrip -> ShareSheet(ShareTarget.Trip(sheet.id, sheet.title), onDismiss = sheets::close)
    }
}
