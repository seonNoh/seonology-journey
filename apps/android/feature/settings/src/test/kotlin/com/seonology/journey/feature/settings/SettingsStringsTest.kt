package com.seonology.journey.feature.settings

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** 두 언어의 키와 인자가 같고, 일본어 문구에 한글이 없는지 확인한다. */
class SettingsStringsTest {
    private fun read(folder: String): Map<String, String> {
        val root = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings.xml")).documentElement
        return (0 until root.childNodes.length).mapNotNull { root.childNodes.item(it) as? Element }.associate { it.getAttribute("name") to it.textContent }
    }

    private fun arguments(text: String) = Regex("""%\d\$,?[sd]""").findAll(text).map { it.value }.sorted().toList()

    @Test
    fun `한국어와 일본어의 문구가 짝을 이룬다`() {
        val korean = read("values")
        val japanese = read("values-ja")
        assertTrue("uploads_auto" in korean && "track_mode" in korean)
        assertEquals(korean.keys, japanese.keys)
        assertEquals(korean.mapValues { arguments(it.value) }, japanese.mapValues { arguments(it.value) })
        val hangul = Regex("[\\uAC00-\\uD7A3\\u1100-\\u11FF\\u3130-\\u318F]")
        assertEquals(emptyMap<String, String>(), japanese.filterValues(hangul::containsMatchIn))
        assertEquals(emptyList<String>(), (korean + japanese).filterValues(String::isBlank).keys.toList())
    }
}
