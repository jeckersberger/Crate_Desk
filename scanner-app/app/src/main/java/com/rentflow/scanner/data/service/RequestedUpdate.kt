package com.rentflow.scanner.data.service

import javax.inject.Inject
import javax.inject.Singleton

/**
 * Carries out an update that was requested on the server. Only the app in front may open the installer,
 * so the request stays open on the server until the new version registers itself.
 */
@Singleton
class RequestedUpdate internal constructor(private val updates: AppUpdateService, private val now: () -> Long) {
    @Inject constructor(updates: AppUpdateService) : this(updates, System::currentTimeMillis)

    private var handled: String? = null
    private var retryAt = 0L

    /** Called with every poll; [requestedAt] identifies the request and is null when none is open. */
    suspend fun handle(requestedAt: String?) {
        if (requestedAt == null) return
        val failed = updates.downloadState.value == DownloadState.FAILED
        if (requestedAt == handled && !failed) return
        if (now() < retryAt && (handled == null || handled == requestedAt)) return
        retryAt = now() + RETRY_MS
        when (val result = updates.checkForUpdate()) {
            is UpdateCheck.Available -> { handled = requestedAt; updates.downloadAndInstall(result.info) }
            UpdateCheck.Current -> handled = requestedAt
            is UpdateCheck.Failed -> Unit
        }
    }

    private companion object { const val RETRY_MS = 10 * 60_000L }
}
