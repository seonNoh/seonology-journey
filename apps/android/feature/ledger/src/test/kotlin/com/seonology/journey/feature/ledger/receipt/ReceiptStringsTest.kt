package com.seonology.journey.feature.ledger.receipt

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** Gradle은 모듈 폴더에서 시험을 실행한다. */
class ReceiptStringsTest {
    private fun strings(folder: String): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings_receipt.xml")).getElementsByTagName("string")
        return (0 until nodes.length).map { nodes.item(it) as Element }.associate { it.getAttribute("name") to it.textContent }
    }

    private val ko = strings("values")
    private val ja = strings("values-ja")

    @Test
    fun `한국어와 일본어의 키와 인자가 같다`() {
        assertEquals(ko.keys, ja.keys)
        val argument = Regex("""%(\d\$)?[ds%]""")
        for ((key, text) in ko) assertEquals(argument.findAll(text).map { it.value }.toList(), argument.findAll(ja.getValue(key)).map { it.value }.toList(), key)
    }

    @Test
    fun `코드에서 쓰는 문구가 모두 있고 쓰지 않는 문구는 없다`() {
        val source = File("src/main/kotlin/com/seonology/journey/feature/ledger/receipt").walk().filter { it.extension == "kt" }.joinToString("\n") { it.readText() }
        val used = Regex("""R\.string\.(receipt_\w+)""").findAll(source).map { it.groupValues[1] }.toSet()
        assertEquals(used, ko.keys)
    }

    @Test
    fun `번역하지 않은 문구가 없다`() {
        val hangul = Regex("""[\uac00-\ud7a3]""")
        assertTrue(ja.values.none { hangul.containsMatchIn(it) })
        assertTrue((ko.values + ja.values).none { it.isBlank() })
    }
}
