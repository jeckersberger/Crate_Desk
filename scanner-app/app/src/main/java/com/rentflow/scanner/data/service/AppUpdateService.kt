package com.rentflow.scanner.data.service

import android.content.Context
import android.content.Intent
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.util.Log
import androidx.core.content.FileProvider
import androidx.core.content.pm.PackageInfoCompat
import com.rentflow.scanner.BuildConfig
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.security.MessageDigest
import javax.inject.Inject
import javax.inject.Singleton

data class UpdateInfo(
    val versionName: String,
    val downloadUrl: String,
    val size: Long,
    /** SHA-256 the server announces for the file. */
    val sha256: String,
    /** Server that offered this update; it is not used after switching to another one. */
    val server: String,
)

enum class DownloadState { IDLE, DOWNLOADING, INSTALLING, FAILED }

@Singleton
class AppUpdateService @Inject constructor(
    @ApplicationContext private val context: Context,
    private val settings: SettingsDataStore,
) {
    private companion object { const val TAG = "AppUpdateService" }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val source = UpdateSource()

    private val _updateAvailable = MutableStateFlow<UpdateInfo?>(null)
    val updateAvailable: StateFlow<UpdateInfo?> = _updateAvailable

    private val _downloadState = MutableStateFlow(DownloadState.IDLE)
    val downloadState: StateFlow<DownloadState> = _downloadState

    /** Reason for [DownloadState.FAILED] in words for the user. */
    private val _failure = MutableStateFlow<String?>(null)
    val failure: StateFlow<String?> = _failure

    suspend fun checkForUpdate(): UpdateCheck = withContext(Dispatchers.IO) {
        val server = settings.serverUrl.first()
        val result = source.latest(server, BuildConfig.VERSION_CODE.toLong())
        // A failed check keeps an update that was already found on the same server.
        if (result !is UpdateCheck.Failed || _updateAvailable.value?.server != server)
            _updateAvailable.value = (result as? UpdateCheck.Available)?.info
        result
    }

    fun downloadAndInstall(updateInfo: UpdateInfo) {
        // Atomic, because the start page and the settings both offer the button.
        if (!_downloadState.compareAndSet(DownloadState.IDLE, DownloadState.DOWNLOADING) &&
            !_downloadState.compareAndSet(DownloadState.FAILED, DownloadState.DOWNLOADING)) return
        _failure.value = null
        scope.launch { run(updateInfo) }
    }

    private suspend fun run(info: UpdateInfo) {
        // Only this app can write here, so the checked file is the installed file.
        val file = File(File(context.filesDir, "updates").apply { mkdirs() }, "update.apk")
        try {
            if (settings.serverUrl.first() != info.server) {
                _updateAvailable.value = null
                throw IllegalArgumentException(text(R.string.server_address_changed_check_updates_again))
            }
            source.download(info, file)
            _downloadState.value = DownloadState.INSTALLING
            requireTrustedUpdate(installed(), candidate(file), info.sha256, sha256(file))
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
            context.startActivity(Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION))
            _downloadState.value = DownloadState.IDLE
        } catch (e: IllegalArgumentException) {
            file.delete()
            fail(e.message ?: text(R.string.update_cannot_used), e)
        } catch (e: Exception) {
            file.delete()
            fail(text(R.string.installation_could_not_started), e)
        }
    }

    private fun installed(): PackageFacts =
        facts(context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES))

    private fun candidate(file: File): PackageFacts? {
        val packages = context.packageManager
        val info = packages.getPackageArchiveInfo(file.path, PackageManager.GET_SIGNING_CERTIFICATES) ?: return null
        val facts = facts(info)
        if (facts.signers.isNotEmpty()) return facts
        // Android 9 leaves signingInfo empty for files that are not installed.
        @Suppress("DEPRECATION")
        val legacy = packages.getPackageArchiveInfo(file.path, PackageManager.GET_SIGNATURES)?.signatures.orEmpty()
        return facts.copy(signers = legacy.map { sha256(it.toByteArray()) }.toSet())
    }

    private fun facts(info: PackageInfo) = PackageFacts(info.packageName, PackageInfoCompat.getLongVersionCode(info),
        info.signingInfo?.apkContentsSigners.orEmpty().map { sha256(it.toByteArray()) }.toSet())

    private fun sha256(bytes: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(bytes).hex()
    private fun sha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) { val count = input.read(buffer); if (count < 0) break; digest.update(buffer, 0, count) }
        }
        return digest.digest().hex()
    }
    private fun ByteArray.hex() = joinToString("") { "%02x".format(it) }

    private fun fail(message: String, cause: Exception) {
        Log.w(TAG, message, cause)
        _failure.value = message
        _downloadState.value = DownloadState.FAILED
    }
}
