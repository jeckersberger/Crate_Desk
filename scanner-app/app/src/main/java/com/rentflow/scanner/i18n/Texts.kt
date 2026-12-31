package com.rentflow.scanner.i18n

import android.content.Context
import android.content.res.Configuration
import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import androidx.core.content.ContextCompat
import java.util.ServiceLoader

/** Where [text] and [quantityText] read from. Unit tests bring their own source, see TestTexts. */
interface TextSource {
    fun text(id: Int, args: Array<out Any?>): String
    fun quantityText(id: Int, count: Int, args: Array<out Any?>): String
}

/** Texts for view models, repositories and workers. Composables use stringResource instead. */
object Texts {
    @Volatile private var source: TextSource? = null

    internal fun current(): TextSource = source ?: requireNotNull(
        ServiceLoader.load(TextSource::class.java, TextSource::class.java.classLoader).firstOrNull(),
    ) { "Texts.install is missing" }.also { source = it }

    /** The chosen app language also counts for work without an open screen. */
    fun install(app: Context) { source = AndroidTexts(lazy { ContextCompat.getContextForLanguage(app) }) }

    /** The open screen always has the right language, also directly after it was changed. */
    fun follow(app: Context, screen: Configuration) {
        val wanted = Configuration(app.resources.configuration).apply { setLocales(screen.locales) }
        source = AndroidTexts(lazy { app.createConfigurationContext(wanted) })
    }

    private class AndroidTexts(context: Lazy<Context>) : TextSource {
        private val resources by lazy { context.value.resources }
        override fun text(id: Int, args: Array<out Any?>): String =
            if (args.isEmpty()) resources.getString(id) else resources.getString(id, *args)
        override fun quantityText(id: Int, count: Int, args: Array<out Any?>): String =
            resources.getQuantityString(id, count, *args)
    }
}

fun text(@StringRes id: Int, vararg args: Any?): String = Texts.current().text(id, args)

fun quantityText(@PluralsRes id: Int, count: Int, vararg args: Any? = arrayOf(count)): String =
    Texts.current().quantityText(id, count, args)
