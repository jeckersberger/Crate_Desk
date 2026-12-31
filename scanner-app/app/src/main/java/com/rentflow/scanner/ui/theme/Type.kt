package com.rentflow.scanner.ui.theme

import androidx.compose.material3.Typography
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

val Typography = Typography(
    headlineLarge = TextStyle(fontSize = 28.sp, fontWeight = FontWeight.Bold),
    headlineMedium = TextStyle(fontSize = 22.sp, fontWeight = FontWeight.SemiBold),
    titleLarge = TextStyle(fontSize = 18.sp, fontWeight = FontWeight.SemiBold),
    // Ohne eigene Farbe: Beide sind Vorgabe für ganze Bereiche (Seite, Dialog) und würden sonst auch in hellen Knöpfen gelten.
    bodyLarge = TextStyle(fontSize = 16.sp),
    bodyMedium = TextStyle(fontSize = 14.sp),
    // Ohne eigene Farbe: Knöpfe und Auswahlfelder geben die zu ihrem Untergrund passende vor.
    labelLarge = TextStyle(fontSize = 16.sp, fontWeight = FontWeight.Medium),
)
