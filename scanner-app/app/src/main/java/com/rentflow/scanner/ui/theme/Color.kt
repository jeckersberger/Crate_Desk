package com.rentflow.scanner.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color

/** The same blue and the same greys as the web interface. */
internal val BrandBlue = Color(0xFF0070F3)

internal val DarkColors = darkColorScheme(
    primary = Color(0xFF5AA9FF), onPrimary = Color(0xFF06182E),
    primaryContainer = Color(0xFF0B3A73), onPrimaryContainer = Color(0xFFD6E8FF),
    secondary = Color(0xFFA9B2C0), onSecondary = Color(0xFF10151D),
    secondaryContainer = Color(0xFF263449), onSecondaryContainer = Color(0xFFE8EBF0),
    tertiary = Color(0xFFB7A3FF), onTertiary = Color(0xFF1C1240),
    background = Color(0xFF0E1116), onBackground = Color(0xFFE8EBF0),
    surface = Color(0xFF0E1116), onSurface = Color(0xFFE8EBF0),
    surfaceVariant = Color(0xFF242A35), onSurfaceVariant = Color(0xFFA9B2C0),
    surfaceContainerLowest = Color(0xFF0B0E12), surfaceContainerLow = Color(0xFF161A21),
    surfaceContainer = Color(0xFF161A21), surfaceContainerHigh = Color(0xFF1C212A), surfaceContainerHighest = Color(0xFF1C212A),
    outline = Color(0xFF6B7686), outlineVariant = Color(0xFF2A303B),
    error = Color(0xFFFB8593), onError = Color(0xFF3B0710),
    errorContainer = Color(0xFF5A1420), onErrorContainer = Color(0xFFFFD9DE),
)

internal val LightColors = lightColorScheme(
    primary = Color(0xFF005BC4), onPrimary = Color.White,
    primaryContainer = Color(0xFFDCEBFF), onPrimaryContainer = Color(0xFF003A7D),
    secondary = Color(0xFF56606F), onSecondary = Color.White,
    secondaryContainer = Color(0xFFDCEBFF), onSecondaryContainer = Color(0xFF10151D),
    tertiary = Color(0xFF5B3FC4), onTertiary = Color.White,
    background = Color(0xFFF3F5F8), onBackground = Color(0xFF10151D),
    surface = Color(0xFFF3F5F8), onSurface = Color(0xFF10151D),
    surfaceVariant = Color(0xFFEAEEF3), onSurfaceVariant = Color(0xFF56606F),
    surfaceContainerLowest = Color.White, surfaceContainerLow = Color.White,
    surfaceContainer = Color.White, surfaceContainerHigh = Color.White, surfaceContainerHighest = Color.White,
    outline = Color(0xFF7A8494), outlineVariant = Color(0xFFD5DAE2),
    error = Color(0xFFB91C1C), onError = Color.White,
    errorContainer = Color(0xFFFDE3E3), onErrorContainer = Color(0xFF7F1212),
)

/** Meanings Material has no colour for; readable as text on the background of the same scheme. */
internal data class StatusColors(val success: Color, val warning: Color)
internal val DarkStatus = StatusColors(success = Color(0xFF34D399), warning = Color(0xFFFBBF24))
internal val LightStatus = StatusColors(success = Color(0xFF047857), warning = Color(0xFF92500A))
internal val LocalStatusColors = staticCompositionLocalOf { DarkStatus }

val Success: Color @Composable @ReadOnlyComposable get() = LocalStatusColors.current.success
val Warning: Color @Composable @ReadOnlyComposable get() = LocalStatusColors.current.warning
val Error: Color @Composable @ReadOnlyComposable get() = MaterialTheme.colorScheme.error
