package com.rentflow.scanner.i18n

import com.rentflow.scanner.R
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** One language folder, read straight from the resource files. */
class LanguageFile(folder: File) {
    val strings = mutableMapOf<String, String>()
    val plurals = mutableMapOf<String, Map<String, String>>()

    init {
        folder.listFiles { file -> file.extension == "xml" }.orEmpty().sorted().forEach { file ->
            val root = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).documentElement
            root.children().forEach { entry ->
                val name = entry.getAttribute("name")
                when (entry.tagName) {
                    "string" -> check(strings.put(name, entry.textContent.unescaped()) == null) { "$name doppelt in ${file.path}" }
                    "plurals" -> plurals[name] = entry.children().associate { it.getAttribute("quantity") to it.textContent.unescaped() }
                }
            }
        }
    }

    private fun Element.children() = (0 until childNodes.length).mapNotNull { childNodes.item(it) as? Element }

    /** Same rules as aapt: outer quotes keep blanks, backslashes escape. */
    private fun String.unescaped(): String =
        (if (length > 1 && startsWith('"') && endsWith('"')) substring(1, lastIndex) else trim().replace(Regex("\\s+"), " "))
            .replace(Regex("""\\(.)""")) { if (it.groupValues[1] == "n") "\n" else it.groupValues[1] }

    companion object {
        val resources = File("src/main/res")
        val german by lazy { LanguageFile(File(resources, "values")) }
        fun translations(): Map<String, LanguageFile> = resources.listFiles { file ->
            file.isDirectory && file.name.startsWith("values-") && file.listFiles().orEmpty().any { it.name.startsWith("strings") }
        }.orEmpty().associate { it.name to LanguageFile(it) }
    }
}

/** Unit tests see the German texts; loaded through META-INF/services. */
class TestTexts : TextSource {
    private val names = R.string::class.java.fields.associate { it.getInt(null) to it.name }
    private val pluralNames = R.plurals::class.java.fields.associate { it.getInt(null) to it.name }

    override fun text(id: Int, args: Array<out Any?>): String =
        LanguageFile.german.strings.getValue(names.getValue(id)).let { if (args.isEmpty()) it else it.format(*args) }

    override fun quantityText(id: Int, count: Int, args: Array<out Any?>): String =
        LanguageFile.german.plurals.getValue(pluralNames.getValue(id)).let { it[if (count == 1) "one" else "other"]!! }.format(*args)
}
