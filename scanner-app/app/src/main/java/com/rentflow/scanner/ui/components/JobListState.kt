package com.rentflow.scanner.ui.components

import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R

/** Shows loading, failure and "nothing there" as three different things. */
@Composable
internal fun JobListState(empty: Boolean, loading: Boolean, error: String?, emptyText: String, retry: () -> Unit) {
    Column {
        when {
            loading -> CircularProgressIndicator(modifier = Modifier.padding(16.dp))
            error != null -> {
                Text(error, color = MaterialTheme.colorScheme.error)
                OutlinedButton(onClick = retry, modifier = Modifier.mainButton()) { Text(stringResource(R.string.retry)) }
            }
            empty -> Text(emptyText, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
