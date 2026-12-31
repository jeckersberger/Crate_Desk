package com.rentflow.scanner.ui.theme

import androidx.appcompat.app.AppCompatDelegate
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider

/** Brightness of the app. AppCompat switches the resources, so system bars and screens always match. */
enum class Appearance(val nightMode: Int) {
    SYSTEM(AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM), LIGHT(AppCompatDelegate.MODE_NIGHT_NO), DARK(AppCompatDelegate.MODE_NIGHT_YES);

    fun apply() = AppCompatDelegate.setDefaultNightMode(nightMode)

    companion object {
        fun of(stored: String?): Appearance = entries.firstOrNull { it.name.equals(stored, true) } ?: SYSTEM
    }
}

@Composable
fun RentFlowScannerTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val colors = if (dark) DarkColors else LightColors
    MaterialTheme(colorScheme = colors, typography = Typography) {
        // Without a surrounding surface plain text would fall back to black on the dark background.
        CompositionLocalProvider(LocalContentColor provides colors.onBackground, LocalStatusColors provides if (dark) DarkStatus else LightStatus, content = content)
    }
}
