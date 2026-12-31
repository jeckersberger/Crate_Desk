package com.rentflow.scanner.data.service

import android.content.Context
import android.os.Build
import androidx.hilt.work.HiltWorker
import androidx.work.*
import com.rentflow.scanner.data.api.DeviceRegistration
import com.rentflow.scanner.data.api.ScannerApi
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import java.util.concurrent.TimeUnit

@HiltWorker
class FindMyScannerWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted params: WorkerParameters,
    private val scannerApi: ScannerApi,
    private val findMyScannerService: FindMyScannerService,
) : CoroutineWorker(context, params) {

    override suspend fun doWork(): Result {
        return try {
            if (refreshScannerPresence(scannerApi, findMyScannerService, scannerDeviceRegistration(applicationContext), true)) {
                Result.success()
            } else {
                Result.retry()
            }
        } catch (e: Exception) {
            Result.retry()
        }
    }

    companion object {
        private const val WORK_NAME = "find_my_scanner_poll"

        fun startPolling(context: Context) {
            // Ohne Netzbedingung, damit die Suche auch im WLAN ohne Internet funktioniert.
            val request = PeriodicWorkRequestBuilder<FindMyScannerWorker>(15, TimeUnit.MINUTES).build()

            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                WORK_NAME,
                ExistingPeriodicWorkPolicy.UPDATE,
                request,
            )
        }

        fun stopPolling(context: Context) {
            WorkManager.getInstance(context).cancelUniqueWork(WORK_NAME)
        }
    }
}

internal fun scannerDeviceRegistration(context: Context): DeviceRegistration {
    val deviceId = android.provider.Settings.Secure.getString(
        context.contentResolver,
        android.provider.Settings.Secure.ANDROID_ID,
    ).orEmpty().ifBlank { "unknown-device" }
    val model = Build.MODEL.orEmpty().trim().ifBlank { "Android-Scanner" }
    return DeviceRegistration(deviceId, model, "rfid-handheld")
}

internal suspend fun refreshScannerPresence(
    scannerApi: ScannerApi,
    findMyScannerService: FindMyScannerService,
    device: DeviceRegistration,
    register: Boolean,
    onUpdateRequest: suspend (String?) -> Unit = {},
): Boolean {
    if (register && !scannerApi.registerDevice(device).isSuccessful) return false
    val response = scannerApi.checkRingCommand(device.device_id)
    if (!response.isSuccessful) return false
    if (response.body()?.data?.ring_requested == true) {
        findMyScannerService.ring()
        if (!scannerApi.acknowledgeRing(mapOf("device_id" to device.device_id)).isSuccessful) return false
    }
    onUpdateRequest(response.body()?.data?.update_requested_at)
    return true
}
