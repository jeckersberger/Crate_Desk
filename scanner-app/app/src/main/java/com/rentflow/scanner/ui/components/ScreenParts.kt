package com.rentflow.scanner.ui.components

import androidx.compose.ui.unit.Dp
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.Scaffold
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.CloudOff
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.theme.Warning

/** Full width and high enough for gloves; grows with the font size instead of cutting the text off. */
fun Modifier.mainButton(): Modifier = fillMaxWidth().heightIn(min = 56.dp)

/** From this font size on two things next to each other no longer fit a 5 inch screen. */
@Composable
fun largeText(): Boolean = LocalDensity.current.fontScale > 1.15f

/** The bar keeps its height at every font size, so a long title gets a second, smaller line there. */
@Composable
fun ScreenTitle(text: String) {
    if (!largeText()) Text(text, maxLines = 1, overflow = TextOverflow.Ellipsis)
    else Text(text, style = MaterialTheme.typography.titleMedium.copy(fontSize = with(LocalDensity.current) { 20.dp.toSp() },
        lineHeight = with(LocalDensity.current) { 26.dp.toSp() }), maxLines = 2, overflow = TextOverflow.Ellipsis)
}

/** Title bar and scrolling content, the same frame for every list of work steps. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorkScreen(title: String, onBack: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    Scaffold(topBar = { TopAppBar(title = { ScreenTitle(title) }, navigationIcon = { BackButton(onBack) }) }) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp), content = content)
    }
}

/** Buttons and choices that move to the next line instead of being cut off. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ButtonRow(modifier: Modifier = Modifier, end: Boolean = false, content: @Composable () -> Unit) {
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp, if (end) Alignment.End else Alignment.Start)) { content() }
}

/** Two halves, one below the other with large text. */
@Composable
fun SideBySide(first: @Composable (Modifier) -> Unit, second: @Composable (Modifier) -> Unit) {
    if (largeText()) Column(verticalArrangement = Arrangement.spacedBy(8.dp)) { first(Modifier.fillMaxWidth()); second(Modifier.fillMaxWidth()) }
    else Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) { first(Modifier.weight(1f)); second(Modifier.weight(1f)) }
}

@Composable
fun numberFieldWidth(): Dp = 120.dp * LocalDensity.current.fontScale.coerceIn(1f, 1.4f)

@Composable
fun BackButton(onBack: () -> Unit) {
    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.back)) }
}

/** Says that a kept list is shown and how old it is; shows nothing while the list comes from the server. */
@Composable
fun CachedNotice(savedAt: Long?, onReload: (() -> Unit)?) {
    if (savedAt == null) return
    Card(colors = CardDefaults.cardColors(containerColor = Warning.copy(alpha = 0.15f)), modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(Icons.Default.CloudOff, contentDescription = null, tint = Warning)
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.cached_notice, displayMoment(savedAt)))
                if (onReload != null) TextButton(onClick = onReload) { Text(stringResource(R.string.load_again)) }
            }
        }
    }
}
