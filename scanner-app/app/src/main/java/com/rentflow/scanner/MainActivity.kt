package com.rentflow.scanner

import android.os.Bundle
import android.view.KeyEvent
import androidx.appcompat.app.AppCompatActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import com.rentflow.scanner.data.api.ScannerApi
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.AuthRepository
import com.rentflow.scanner.data.repository.DeviceQuestions
import com.rentflow.scanner.data.service.FindMyScannerService
import com.rentflow.scanner.data.service.FindMyScannerWorker
import com.rentflow.scanner.data.service.refreshScannerPresence
import com.rentflow.scanner.data.service.scannerDeviceRegistration
import com.rentflow.scanner.data.service.LockState
import com.rentflow.scanner.data.service.SessionTimeoutManager
import com.rentflow.scanner.i18n.AppLanguage
import com.rentflow.scanner.i18n.Texts
import com.rentflow.scanner.i18n.wasUpdated
import com.rentflow.scanner.ui.components.DeviceChoiceDialog
import com.rentflow.scanner.ui.findme.FindMeOverlay
import com.rentflow.scanner.ui.navigation.AppNavigation
import com.rentflow.scanner.ui.theme.RentFlowScannerTheme
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import javax.inject.Inject

@AndroidEntryPoint
class MainActivity : AppCompatActivity() {
    @Inject lateinit var authRepository: AuthRepository
    @Inject lateinit var findMyScannerService: FindMyScannerService
    @Inject lateinit var sessionTimeoutManager: SessionTimeoutManager
    @Inject @com.rentflow.scanner.data.hardware.DeviceScanner lateinit var hardwareScanner: HardwareScanner
    @Inject lateinit var triggerOverride: com.rentflow.scanner.data.hardware.ScannerTriggerOverride
    @Inject lateinit var settingsDataStore: SettingsDataStore
    @Inject lateinit var scannerApi: ScannerApi
    @Inject lateinit var requestedUpdate: com.rentflow.scanner.data.service.RequestedUpdate

    private var isRfidScanning = false
    private val triggerHold = com.rentflow.scanner.data.hardware.TriggerHold(lifecycleScope) { if (it) triggerPressed() else triggerReleased() }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Texts.follow(applicationContext, resources.configuration)
        lifecycleScope.launch {
            settingsDataStore.takeLanguage(updated = wasUpdated())?.let(AppLanguage::select)
        }

        // Start polling for ring commands
        FindMyScannerWorker.startPolling(this)
        com.rentflow.scanner.data.service.UpdateCheckWorker.schedule(this)
        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                var registered = false
                val device = scannerDeviceRegistration(this@MainActivity)
                while (isActive) {
                    if (!authRepository.isLoggedIn()) {
                        registered = false
                    } else {
                        registered = runCatching {
                            refreshScannerPresence(scannerApi, findMyScannerService, device, !registered, requestedUpdate::handle)
                        }.getOrDefault(false)
                    }
                    delay(if (registered) 15_000 else 5_000)
                }
            }
        }

        // Track lifecycle for session timeout
        lifecycle.addObserver(LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> { hardwareScanner.appInFront(true); sessionTimeoutManager.onAppForeground() }
                Lifecycle.Event.ON_PAUSE -> { triggerHold.finish(); hardwareScanner.appInFront(false); sessionTimeoutManager.onAppBackground() }
                else -> {}
            }
        })

        setContent {
            RentFlowScannerTheme {
                var isRinging by remember { mutableStateOf(false) }
                val lockState by sessionTimeoutManager.lockState.collectAsState()

                // Check ring state periodically
                LaunchedEffect(Unit) {
                    while (true) {
                        isRinging = findMyScannerService.isRinging()
                        kotlinx.coroutines.delay(500)
                    }
                }

                // Check inactivity periodically
                LaunchedEffect(Unit) {
                    while (true) {
                        sessionTimeoutManager.checkInactivity()
                        kotlinx.coroutines.delay(60_000)
                    }
                }

                // The timeout ends the login; the navigation reacts to the missing account.
                LaunchedEffect(lockState) {
                    if (lockState == LockState.FULL_RELOGIN) {
                        authRepository.logout()
                        sessionTimeoutManager.reset()
                    }
                }

                // The ring overlay lies on top so the open screen and its back stack survive.
                val owner by authRepository.ownerFlow.collectAsState()
                // Bookings that waited for a login continue after it and after an app restart.
                // Every network that comes back is tried at once instead of waiting for the next attempt.
                DisposableEffect(owner) {
                    if (owner == null) return@DisposableEffect onDispose {}
                    com.rentflow.scanner.worker.SyncWorker.enqueue(this@MainActivity)
                    val networks = getSystemService(android.net.ConnectivityManager::class.java)
                    val callback = object : android.net.ConnectivityManager.NetworkCallback() {
                        override fun onAvailable(network: android.net.Network) =
                            com.rentflow.scanner.worker.SyncWorker.enqueue(this@MainActivity)
                    }
                    networks.registerDefaultNetworkCallback(callback)
                    onDispose { networks.unregisterNetworkCallback(callback) }
                }
                val question by DeviceQuestions.open.collectAsState()
                Box {
                    AppNavigation(loggedIn = owner != null)
                    question?.let { DeviceChoiceDialog(it) }
                    if (isRinging) {
                        BackHandler {}
                        FindMeOverlay(onStop = {
                            findMyScannerService.stop()
                            isRinging = false
                        })
                    }
                }
            }
        }
    }

    private fun isTriggerKey(keyCode: Int): Boolean =
        keyCode == 523 || keyCode == 520 || keyCode == 521 ||
        keyCode == KeyEvent.KEYCODE_F9 || keyCode == KeyEvent.KEYCODE_F10

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (!isTriggerKey(keyCode)) return super.onKeyDown(keyCode, event)
        triggerHold.down()
        return true
    }

    private fun triggerPressed() {
        if (DeviceQuestions.open.value != null) return // First the open question, then the next device.
        val mode = kotlinx.coroutines.runBlocking { settingsDataStore.scanMode.first() }
        if (triggerOverride.dispatch(true, mode == SettingsDataStore.SCAN_MODE_RFID)) { isRfidScanning = false; return }

        if (mode == SettingsDataStore.SCAN_MODE_RFID) {
            // RFID mode: kill any barcode decode immediately, then start RFID
            hardwareScanner.stopBarcodeScan()
            if (!isRfidScanning) {
                hardwareScanner.startRfidBulkRead()
                isRfidScanning = true
                android.util.Log.d("MainActivity", "RFID scan started (trigger down)")
            }
        } else {
            // Barcode mode: start decode (ScanManager in HOST mode)
            hardwareScanner.startBarcodeScan()
            android.util.Log.d("MainActivity", "Barcode decode started (trigger down)")
        }
    }

    override fun onKeyUp(keyCode: Int, event: KeyEvent?): Boolean {
        if (!isTriggerKey(keyCode)) return super.onKeyUp(keyCode, event)
        triggerHold.up()
        return true
    }

    private fun triggerReleased() {
        val mode = kotlinx.coroutines.runBlocking { settingsDataStore.scanMode.first() }
        if (triggerOverride.dispatch(false, mode == SettingsDataStore.SCAN_MODE_RFID)) { isRfidScanning = false; return }

        if (mode == SettingsDataStore.SCAN_MODE_RFID) {
            if (isRfidScanning) {
                hardwareScanner.stopRfid()
                isRfidScanning = false
                android.util.Log.d("MainActivity", "RFID scan stopped (trigger up)")
            }
        } else {
            // Barcode mode: stop decode
            hardwareScanner.stopBarcodeScan()
            android.util.Log.d("MainActivity", "Barcode decode stopped (trigger up)")
        }
    }

    override fun onUserInteraction() {
        super.onUserInteraction()
        sessionTimeoutManager.onUserActivity()
    }

    override fun onDestroy() {
        super.onDestroy()
        findMyScannerService.stop()
    }
}
