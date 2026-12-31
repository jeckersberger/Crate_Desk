package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R

/** Page switch; stays hidden while everything fits on one page. */
@Composable
fun Pager(page: Int, hasNext: Boolean, enabled: Boolean, load: (Int) -> Unit) {
    if (page <= 1 && !hasNext) return
    ButtonRow {
        TextButton(onClick = { load(page - 1) }, enabled = enabled && page > 1) { Text(stringResource(R.string.previous)) }
        Text(stringResource(R.string.page, page), Modifier.padding(horizontal = 8.dp, vertical = 12.dp))
        TextButton(onClick = { load(page + 1) }, enabled = enabled && hasNext) { Text(stringResource(R.string.next)) }
    }
}

/** The number keyboard also offers dot, comma and space; quantities are whole numbers. */
fun digitsOnly(text: String): String = text.filter { it in '0'..'9' }
