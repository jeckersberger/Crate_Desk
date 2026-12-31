package com.rentflow.scanner.i18n

import com.rentflow.scanner.BuildConfig
import com.rentflow.scanner.R
import org.junit.Assert.*
import org.junit.Test
import java.io.File

/** A language is a folder values-xx. These tests stop a build with missing or broken texts. */
class LanguagesTest {
    private val german = LanguageFile.german
    private val translations = LanguageFile.translations()
    private val placeholder = Regex("""%(?:\d+\$)?[a-zA-Z]""")
    private fun String.placeholders() = placeholder.findAll(this).map { it.value }.sorted().toList()

    @Test fun everyLanguageHasExactlyTheGermanTexts() {
        assertTrue(translations.containsKey("values-en"))
        translations.forEach { (folder, language) ->
            assertEquals("$folder: fehlend", emptySet<String>(), german.strings.keys + german.plurals.keys - language.strings.keys - language.plurals.keys)
            assertEquals("$folder: überzählig", emptySet<String>(), language.strings.keys + language.plurals.keys - german.strings.keys - german.plurals.keys)
            assertEquals("$folder: leer", emptyList<String>(), language.strings.filterValues { it.isBlank() }.keys.toList())
        }
    }

    @Test fun placeholdersAreTheSameInEveryLanguage() = translations.forEach { (folder, language) ->
        german.strings.forEach { (name, text) -> assertEquals("$folder/$name", text.placeholders(), language.strings.getValue(name).placeholders()) }
        german.plurals.forEach { (name, forms) ->
            val expected = forms.getValue("other").placeholders()
            assertTrue("$folder/$name: other", "other" in language.plurals.getValue(name))
            language.plurals.getValue(name).values.forEach { assertEquals("$folder/$name", expected, it.placeholders()) }
        }
    }

    @Test fun everyFolderIsOfferedInTheSettings() {
        assertEquals("de", AppLanguage.available.first())
        assertEquals(translations.keys.map { it.removePrefix("values-").replace("-r", "-") }.toSet() + "de", BuildConfig.APP_LANGUAGES.split(',').toSet())
        assertEquals("Deutsch", AppLanguage.displayName("de")); assertEquals("English", AppLanguage.displayName("en"))
    }

    @Test fun choiceFindsTheMatchingLanguage() {
        assertEquals(AppLanguage.SYSTEM, AppLanguage.match(""))
        assertEquals("de", AppLanguage.match("de-AT,en")); assertEquals("en", AppLanguage.match("en"))
        assertEquals(AppLanguage.SYSTEM, AppLanguage.match("xx"))
    }

    /** An update must not switch a German device to its system language; a new installation follows it. */
    @Test fun olderVersionsKeepTheirLanguage() {
        assertEquals("en", AppLanguage.beforeAppCompat("en", updated = true))
        assertEquals("de", AppLanguage.beforeAppCompat(null, updated = true))
        assertNull(AppLanguage.beforeAppCompat(null, updated = false))
    }

    @Test fun textsAndQuantitiesAreFilledIn() {
        assertEquals("Projekt: Open Air", text(R.string.equipment_project, "Open Air"))
        assertEquals("1 Tag gefunden", quantityText(R.plurals.scan_tags_found, 1)); assertEquals("3 Tags gefunden", quantityText(R.plurals.scan_tags_found, 3))
    }

    /** Visible texts belong into the resources. Umlauts and texts given directly to a component give them away. */
    @Test fun noTextIsWrittenIntoTheCode() {
        val literal = Regex(""""(?:[^"\\]|\\.)*"""")
        val shown = Regex("""(?:\bText\(|\berror\(|contentDescription = |label = \{ Text\()"((?:[^"\\$]|\\.)*[A-Za-z]{2,}(?:[^"\\]|\\.)*)"""")
        val names = setOf("CrateDesk", "RFID")
        val found = File("src/main/java").walkTopDown().filter { it.extension == "kt" }.flatMap { file ->
            file.readLines().withIndex().filterNot { (_, line) -> line.trimStart().let { it.startsWith("//") || it.startsWith("*") || it.startsWith("/*") || it.startsWith("@Query") } }
                .filter { (_, line) -> literal.findAll(line).any { hit -> hit.value.any { it in "äöüßÄÖÜ" } } || shown.findAll(line).any { it.groupValues[1] !in names } }
                .map { (number, line) -> "${file.name}:${number + 1} ${line.trim()}" }
        }.toList()
        assertEquals(emptyList<String>(), found)
    }
}
