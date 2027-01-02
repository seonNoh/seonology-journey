package com.seonology.journey.feature.media.uploads

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

class OrganizeStringsTest {
    private fun read(folder: String): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings_organize.xml")).getElementsByTagName("string")
        return (0 until nodes.length).associate { nodes.item(it).attributes.getNamedItem("name").nodeValue to nodes.item(it).textContent }
    }

    @Test
    fun `한국어와 일본어의 키와 들어가는 값이 같고 일본어에 한글이 없다`() {
        val korean = read("values")
        val japanese = read("values-ja")
        assertTrue(korean.isNotEmpty())
        assertEquals(korean.keys, japanese.keys)
        val slot = Regex("%\\d\\\$[ds]")
        korean.forEach { (key, text) -> assertEquals(key, slot.findAll(text).map { it.value }.toSet(), slot.findAll(japanese.getValue(key)).map { it.value }.toSet()) }
        assertEquals(emptyMap<String, String>(), japanese.filterValues { text -> text.any { it in '\u1100'..'\u11FF' || it in '\u3130'..'\u318F' || it in '\uAC00'..'\uD7A3' } })
    }
}
