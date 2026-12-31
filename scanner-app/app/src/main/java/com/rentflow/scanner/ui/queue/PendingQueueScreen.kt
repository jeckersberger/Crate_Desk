package com.rentflow.scanner.ui.queue

import androidx.compose.ui.text.style.TextAlign
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.components.ButtonRow
import com.rentflow.scanner.ui.components.ScreenTitle
import com.rentflow.scanner.ui.components.BackButton
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.db.owner
import com.rentflow.scanner.data.db.rejectedByServer
import com.rentflow.scanner.data.db.shownReason
import com.rentflow.scanner.ui.components.displayMoment
import com.rentflow.scanner.ui.theme.*

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PendingQueueScreen(
    onBack: () -> Unit,
    viewModel: PendingQueueViewModel = hiltViewModel(),
) {
    val scans by viewModel.pendingScans.collectAsState()
    val unownedCount by viewModel.unownedCount.collectAsState()
    val message by viewModel.message.collectAsState()
    val reviewSummary = pluralStringResource(R.plurals.old_scans_without_account, unownedCount, unownedCount)

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.offline_queue)) },
                navigationIcon = {
                    BackButton(onBack)
                },
                actions = {
                    if (scans.isNotEmpty()) {
                        Badge(
                            containerColor = MaterialTheme.colorScheme.primary,
                            contentColor = MaterialTheme.colorScheme.onPrimary,
                            modifier = Modifier.padding(end = 16.dp),
                        ) {
                            Text("${scans.size}")
                        }
                    }
                },
            )
        },
        bottomBar = {
            if (scans.isNotEmpty()) {
                Surface(tonalElevation = 3.dp) {
                    Button(
                        onClick = { viewModel.retryAll() },
                        modifier = Modifier.padding(16.dp).mainButton(),
                    ) {
                        Icon(
                            Icons.Default.Replay,
                            contentDescription = null,
                            modifier = Modifier.padding(end = 8.dp),
                        )
                        Text(stringResource(R.string.retry_all), color = MaterialTheme.colorScheme.onPrimary)
                    }
                }
            }
        },
    ) { padding ->
        if (scans.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding),
                contentAlignment = Alignment.Center,
            ) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Icon(
                        Icons.Default.CloudDone,
                        contentDescription = null,
                        modifier = Modifier.size(72.dp),
                        tint = Success,
                    )
                    Spacer(Modifier.height(16.dp))
                    Text(
                        if (unownedCount > 0) reviewSummary else stringResource(R.string.no_pending_scans),
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.padding(horizontal = 24.dp),
                    )
                    message?.let { Text(it, color = Error, textAlign = TextAlign.Center, modifier = Modifier.padding(24.dp)) }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (unownedCount > 0) {
                    item { Text(reviewSummary, style = MaterialTheme.typography.bodySmall, color = Warning) }
                }
                message?.let { text -> item { Text(text, color = Error) } }
                items(scans, key = { it.id }) { scan ->
                    PendingScanItem(
                        scan = scan,
                        onRetry = { viewModel.retryItem(scan.id) },
                        onDelete = { viewModel.deleteItem(scan.id) },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PendingScanItem(
    scan: PendingScanEntity,
    onRetry: () -> Unit,
    onDelete: () -> Unit,
) {
    val isFailed = scan.failed
    val rejected = scan.rejectedByServer()
    val removable = !scan.attempted || rejected
    var confirmDelete by remember { mutableStateOf(false) }
    if (confirmDelete) AlertDialog(
        onDismissRequest = { confirmDelete = false },
        title = { Text(stringResource(R.string.remove_entry)) },
        text = { Text(if (rejected) stringResource(R.string.server_rejected_booking_no_stock_changed)
            else stringResource(R.string.scan_not_sent_yet_it_removed)) },
        confirmButton = { TextButton(onClick = { confirmDelete = false; onDelete() }) { Text(stringResource(R.string.remove), color = Error) } },
        dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text(stringResource(R.string.back)) } },
    )

    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = if (isFailed) Error.copy(alpha = 0.12f) else MaterialTheme.colorScheme.surfaceContainerHighest,
        ),
        border = if (isFailed) {
            CardDefaults.outlinedCardBorder().copy(
                width = 1.dp,
                brush = androidx.compose.ui.graphics.SolidColor(Error),
            )
        } else {
            null
        },
    ) {
        Column(modifier = Modifier.padding(16.dp)) {
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                // Barcode
                Text(
                    scan.barcode,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    color = if (isFailed) Error else MaterialTheme.colorScheme.onSurface,
                )
                // Status chip
                val statusLabel = when {
                    rejected -> stringResource(R.string.rejected)
                    scan.attempted -> stringResource(R.string.sent_result_open)
                    isFailed -> stringResource(R.string.check_needed)
                    else -> stringResource(R.string.not_sent_yet)
                }
                val statusColor = if (isFailed) Error else Warning
                Surface(
                    color = statusColor.copy(alpha = 0.15f),
                    shape = MaterialTheme.shapes.small,
                ) {
                    Text(
                        statusLabel,
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                        style = MaterialTheme.typography.labelSmall,
                        color = statusColor,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }

            Spacer(Modifier.height(8.dp))

            // Scan type & timestamp row
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(
                        Icons.Default.QrCodeScanner,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Spacer(Modifier.width(4.dp))
                    Text(
                        when (scan.scanType) {
                            "checkout", "out" -> stringResource(R.string.issue)
                            "checkin", "in" -> stringResource(R.string.return_2)
                            "inventory_scan", "inventory" -> stringResource(R.string.nav_inventory)
                            else -> stringResource(R.string.scan)
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Text(
                    displayMoment(scan.timestamp),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            scan.reviewReason?.let(::shownReason)?.let { reason ->
                Spacer(Modifier.height(8.dp))
                Text(reason, style = MaterialTheme.typography.bodySmall, color = Error)
            }

            // Retry count
            if (scan.retryCount > 0) {
                Spacer(Modifier.height(4.dp))
                Text(
                    stringResource(R.string.attempts, scan.retryCount),
                    style = MaterialTheme.typography.bodySmall,
                    color = if (isFailed) Error else Warning,
                )
            }

            Spacer(Modifier.height(12.dp))

            // Action buttons
            ButtonRow(Modifier.fillMaxWidth(), end = true) {
                if (removable) OutlinedButton(
                    modifier = Modifier.heightIn(min = 56.dp),
                    onClick = { confirmDelete = true },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = Error),
                ) {
                    Icon(
                        Icons.Default.Delete,
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                    Spacer(Modifier.width(4.dp))
                    Text(stringResource(R.string.remove))
                }
                Button(
                    modifier = Modifier.heightIn(min = 56.dp),
                    onClick = onRetry,
                    enabled = scan.owner() != null,
                ) {
                    Icon(
                        Icons.Default.Replay,
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                        tint = MaterialTheme.colorScheme.onPrimary,
                    )
                    Spacer(Modifier.width(4.dp))
                    Text(stringResource(R.string.retry), color = MaterialTheme.colorScheme.onPrimary)
                }
            }
        }
    }
}
