package com.rentflow.scanner.i18n

import android.content.Context
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat
import com.rentflow.scanner.BuildConfig
import java.util.Locale

/** Language of the app. The build lists every values-xx folder, so a new language needs no code. */
object AppLanguage {
    /** Follow the language of the device. */
    const val SYSTEM = ""

    val available: List<String> = BuildConfig.APP_LANGUAGES.split(',')

    fun current(): String = match(AppCompatDelegate.getApplicationLocales().toLanguageTags())

    /** AppCompat stores the choice and reopens the current screen in the new language. */
    fun select(tag: String) = AppCompatDelegate.setApplicationLocales(LocaleListCompat.forLanguageTags(tag))

    internal fun match(tags: String): String {
        val first = tags.substringBefore(',').ifBlank { return SYSTEM }
        return available.firstOrNull { it.equals(first, true) }
            ?: available.firstOrNull { Locale.forLanguageTag(it).language == Locale.forLanguageTag(first).language }
            ?: SYSTEM
    }

    /** A language is always shown in its own words: "Deutsch", "English". */
    fun displayName(tag: String): String = Locale.forLanguageTag(tag).let { locale ->
        locale.getDisplayName(locale).replaceFirstChar { it.titlecase(locale) }
    }

    /** Older versions kept the language themselves and used German when nothing was chosen. */
    internal fun beforeAppCompat(stored: String?, updated: Boolean): String? =
        stored ?: if (updated) "de" else null
}

internal fun Context.wasUpdated(): Boolean = packageManager.getPackageInfo(packageName, 0).let { it.lastUpdateTime > it.firstInstallTime }
