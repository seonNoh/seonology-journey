package com.seonology.journey.feature.media

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

class MediaStringsTest {
    private fun read(folder: String): Map<String, String> {
        val root = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings.xml")).documentElement
        val nodes = root.getElementsByTagName("string")
        return List(nodes.length) { nodes.item(it) as Element }.associate { it.getAttribute("name") to it.textContent }
    }

    private val korean = read("values")
    private val japanese = read("values-ja")

    @Test
    fun `한국어와 일본어의 문구가 짝이 맞고 넣는 값도 같다`() {
        assertEquals(korean.keys, japanese.keys)
        val values = Regex("%\\d\\$[ds]")
        korean.forEach { (name, text) ->
            assertEquals(values.findAll(text).map { it.value }.toSortedSet(), values.findAll(japanese.getValue(name)).map { it.value }.toSortedSet(), name)
        }
    }

    @Test
    fun `일본어 문구에 한글이 없고 한국어 문구에 가나가 없다`() {
        val hangul = Regex("[\\u1100-\\u11FF\\u3130-\\u318F\\uAC00-\\uD7A3]")
        val kana = Regex("[\\u3040-\\u30FF]")
        assertEquals(emptyMap<String, String>(), japanese.filterValues(hangul::containsMatchIn))
        assertEquals(emptyMap<String, String>(), korean.filterValues(kana::containsMatchIn))
        assertTrue(korean.values.none { it.isBlank() })
    }
}
