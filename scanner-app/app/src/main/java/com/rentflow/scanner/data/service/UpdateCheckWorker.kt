package com.rentflow.scanner.data.service

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.*
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import java.util.concurrent.TimeUnit

/** Looks for a new app version once a day; the start page shows what it found. */
@HiltWorker
class UpdateCheckWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted params: WorkerParameters,
    private val updates: AppUpdateService,
) : CoroutineWorker(context, params) {

    override suspend fun doWork(): Result =
        if (updates.checkForUpdate() is UpdateCheck.Failed && runAttemptCount < MAX_RETRIES) Result.retry() else Result.success()

    companion object {
        private const val WORK_NAME = "daily_update_check"
        private const val MAX_RETRIES = 3

        fun schedule(context: Context) {
            // Ohne Netzbedingung, damit die Suche auch im WLAN ohne Internet funktioniert.
            val request = PeriodicWorkRequestBuilder<UpdateCheckWorker>(1, TimeUnit.DAYS)
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 15, TimeUnit.MINUTES).build()
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(WORK_NAME, ExistingPeriodicWorkPolicy.KEEP, request)
        }
    }
}
