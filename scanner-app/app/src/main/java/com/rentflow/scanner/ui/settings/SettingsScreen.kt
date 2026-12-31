package com.rentflow.scanner.ui.settings

import com.rentflow.scanner.ui.components.BackButton
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.components.ButtonRow
import com.rentflow.scanner.ui.components.ScreenTitle
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.BuildConfig
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.service.DownloadState
import com.rentflow.scanner.data.service.UpdateCheck
import com.rentflow.scanner.i18n.AppLanguage
import com.rentflow.scanner.ui.theme.Appearance
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.components.UpdateBanner

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    onBack: () -> Unit,
    viewModel: SettingsViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()
    androidx.activity.compose.BackHandler(enabled = state.isSaving) {}

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.settings_title)) },
                navigationIcon = {
                    BackButton { if (!state.isSaving) onBack() }
                },
            )
        },
    ) { padding ->
        Column(modifier = Modifier.fillMaxSize().padding(padding).padding(16.dp).verticalScroll(rememberScrollState())) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = state.serverUrl,
                    onValueChange = viewModel::onServerUrlChange,
                    label = { Text(stringResource(R.string.settings_server_url)) },
                    modifier = Modifier.weight(1f),
                    singleLine = true,
                )
                Spacer(Modifier.width(8.dp))
                IconButton(onClick = viewModel::checkConnection) {
                    when (state.connectionStatus) {
                        ConnectionStatus.CHECKING -> CircularProgressIndicator(modifier = Modifier.size(24.dp), strokeWidth = 2.dp)
                        ConnectionStatus.CONNECTED -> Icon(Icons.Default.CheckCircle, contentDescription = stringResource(R.string.settings_connected), tint = Success)
                        ConnectionStatus.FAILED -> Icon(Icons.Default.Cancel, contentDescription = stringResource(R.string.settings_not_connected), tint = com.rentflow.scanner.ui.theme.Error)
                        ConnectionStatus.UNKNOWN -> Icon(Icons.Default.Wifi, contentDescription = stringResource(R.string.settings_check_connection), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
            if (state.connectionStatus == ConnectionStatus.FAILED) Text(stringResource(R.string.no_connection_server_check_wi_fi), color = MaterialTheme.colorScheme.error)
            Text(stringResource(R.string.settings_server_hint), style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(16.dp))
            Text(stringResource(R.string.settings_language), style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(8.dp))
            ButtonRow {
                val chosen = AppLanguage.current()
                (listOf(AppLanguage.SYSTEM) + AppLanguage.available).forEach { tag ->
                    FilterChip(
                        selected = chosen == tag,
                        onClick = { AppLanguage.select(tag) },
                        enabled = !state.isSaving,
                        label = { Text(if (tag == AppLanguage.SYSTEM) stringResource(R.string.settings_language_system) else AppLanguage.displayName(tag)) },
                    )
                }
            }
            Spacer(Modifier.height(24.dp))
            Text(stringResource(R.string.settings_appearance), style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(8.dp))
            ButtonRow {
                Appearance.entries.forEach { choice ->
                    FilterChip(
                        selected = state.appearance == choice,
                        onClick = { viewModel.onAppearanceChange(choice) },
                        enabled = !state.isSaving,
                        label = { Text(stringResource(when (choice) {
                            Appearance.SYSTEM -> R.string.appearance_system
                            Appearance.LIGHT -> R.string.appearance_light
                            Appearance.DARK -> R.string.appearance_dark
                        })) },
                    )
                }
            }
            Spacer(Modifier.height(24.dp))
            Text(stringResource(R.string.settings_scan_mode), style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(8.dp))
            ButtonRow {
                FilterChip(
                    selected = state.scanMode == SettingsDataStore.SCAN_MODE_BARCODE,
                    onClick = { viewModel.onScanModeChange(SettingsDataStore.SCAN_MODE_BARCODE) },
                    label = { Text(stringResource(R.string.barcode)) },
                    leadingIcon = {
                        Icon(Icons.Default.QrCodeScanner, contentDescription = null, modifier = Modifier.size(18.dp))
                    },
                )
                FilterChip(
                    selected = state.scanMode == SettingsDataStore.SCAN_MODE_RFID,
                    onClick = { viewModel.onScanModeChange(SettingsDataStore.SCAN_MODE_RFID) },
                    label = { Text("RFID") },
                    leadingIcon = {
                        Icon(Icons.Default.Sensors, contentDescription = null, modifier = Modifier.size(18.dp))
                    },
                )
            }
            Spacer(Modifier.height(24.dp))
            Text(stringResource(R.string.settings_logout_timeout), style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(8.dp))
            ButtonRow {
                listOf(15, 30, 60, 120, 480).forEach { minutes ->
                    FilterChip(
                        selected = state.logoutTimeoutMinutes == minutes,
                        onClick = { viewModel.onLogoutTimeoutChange(minutes) },
                        label = {
                            Text(if (minutes < 60) stringResource(R.string.settings_minutes, minutes)
                                 else stringResource(R.string.settings_hours, minutes / 60))
                        },
                    )
                }
            }
            Spacer(Modifier.height(24.dp))
            // Über dem Knopf: darunter läge die Meldung auf dem Gerät außerhalb des Bildes.
            if (state.isSaving) Text(stringResource(R.string.saving_settings))
            state.saveError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (state.saved) Text(stringResource(R.string.saved), color = Success)
            Button(
                onClick = viewModel::save,
                enabled = !state.isSaving,
                modifier = Modifier.mainButton(),
            ) {
                Text(stringResource(R.string.settings_save))
            }

            Spacer(Modifier.height(32.dp))
            HorizontalDivider()
            Spacer(Modifier.height(16.dp))

            // Version & Update
            Text(stringResource(R.string.settings_version), style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(8.dp))
            Text(
                "v${BuildConfig.VERSION_NAME} (Build ${BuildConfig.VERSION_CODE})",
                style = MaterialTheme.typography.bodyLarge,
                color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.7f),
            )
            Spacer(Modifier.height(12.dp))

            state.updateInfo?.let { info ->
                UpdateBanner(
                    updateInfo = info,
                    onUpdate = { viewModel.downloadUpdate() },
                )
            }

            // Download state feedback
            when (state.downloadState) {
                DownloadState.DOWNLOADING -> {
                    Spacer(Modifier.height(8.dp))
                    Row {
                        CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                        Spacer(Modifier.width(8.dp))
                        Text(stringResource(R.string.update_downloading), color = MaterialTheme.colorScheme.primary)
                    }
                }
                DownloadState.INSTALLING -> {
                    Spacer(Modifier.height(8.dp))
                    Text(stringResource(R.string.update_installing), color = Success)
                }
                DownloadState.FAILED -> {
                    Spacer(Modifier.height(8.dp))
                    Text(state.updateError ?: stringResource(R.string.update_failed), color = MaterialTheme.colorScheme.error)
                }
                DownloadState.IDLE -> {}
            }

            when (val check = state.updateCheck) {
                UpdateCheck.Current -> Text(stringResource(R.string.update_current), color = Success)
                is UpdateCheck.Failed -> Text(check.reason, color = MaterialTheme.colorScheme.error)
                is UpdateCheck.Available, null -> {}
            }
            Spacer(Modifier.height(12.dp))

            OutlinedButton(
                onClick = { viewModel.checkForUpdate() },
                modifier = Modifier.mainButton(),
                enabled = !state.isCheckingUpdate && state.downloadState != DownloadState.DOWNLOADING,
            ) {
                if (state.isCheckingUpdate) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.width(8.dp))
                }
                Text(
                    if (state.isCheckingUpdate) stringResource(R.string.settings_checking)
                    else stringResource(R.string.settings_check_update)
                )
            }
        }
    }
}
