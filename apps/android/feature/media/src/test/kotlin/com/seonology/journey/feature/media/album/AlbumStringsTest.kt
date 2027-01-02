package com.seonology.journey.feature.media.album

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** 앨범, 공유 링크, 내려받기의 문구 */
class AlbumStringsTest {
    private fun read(folder: String): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings_album.xml")).getElementsByTagName("string")
        return (0 until nodes.length).map { nodes.item(it) as Element }.associate { it.getAttribute("name") to it.textContent }
    }

    private val korean = read("values")
    private val japanese = read("values-ja")
    private val hangul = Regex("[\\u1100-\\u11FF\\u3130-\\u318F\\uAC00-\\uD7A3]")
    private val argument = Regex("%\\d\\$[a-z]")

    @Test
    fun `두 언어의 키와 넣는 값이 같다`() {
        assertEquals(korean.keys.toList(), japanese.keys.toList())
        fun arguments(text: String) = argument.findAll(text).map { it.value }.sorted().toList()
        korean.forEach { (key, text) -> assertEquals(arguments(text), arguments(japanese.getValue(key)), key) }
    }

    @Test
    fun `일본어 문구에 한글이 없다`() {
        assertEquals(emptyMap<String, String>(), japanese.filterValues { hangul.containsMatchIn(it) })
        assertTrue(korean.size > 100)
    }

    @Test
    fun `일정 포함의 안내는 정해진 문구를 쓴다`() {
        assertEquals("숙소 외 일반 카드 제목에 적은 내용은 그대로 공개됩니다.", korean["share_plan_hint"])
    }
}
