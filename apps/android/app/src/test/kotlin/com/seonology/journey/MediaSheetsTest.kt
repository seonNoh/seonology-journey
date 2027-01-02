package com.seonology.journey

import androidx.compose.runtime.saveable.SaverScope
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class MediaSheetsTest {
    private fun rebuilt(sheets: MediaSheets) = with(MediaSheets.Saver) { SaverScope { true }.save(sheets) }?.let(MediaSheets.Saver::restore)

    @Test
    fun `접거나 펼쳐서 화면을 다시 만들어도 열린 시트가 남는다`() {
        val sheets = MediaSheets()
        for (sheet in listOf(
            MediaSheet.AddToAlbum(listOf("a", "b"), "t"), MediaSheet.AddToAlbum(listOf("a"), null), MediaSheet.DownloadPhotos(listOf("a", "b")), MediaSheet.DownloadTrip("t"),
            MediaSheet.ShareTrip("t", "겨울 여행"),
        )) {
            sheets.open(sheet)
            assertEquals(sheet, rebuilt(sheets)?.current)
        }
        sheets.close()
        assertNull(rebuilt(sheets)?.current)
    }
}
