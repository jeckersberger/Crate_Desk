package com.rentflow.scanner.data.service

import com.rentflow.scanner.BuildConfig
import com.rentflow.scanner.data.api.ApiResponse
import com.rentflow.scanner.data.api.DeviceRegistration
import com.rentflow.scanner.data.api.RingCommandResponse
import com.rentflow.scanner.data.api.ScannerApi
import io.mockk.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import retrofit2.Response

class RequestedUpdateTest {
    private val info = UpdateInfo("9.0.0", "https://dash.example/scanner-app/a.apk", 1, "ab", "https://dash.example")
    private val state = MutableStateFlow(DownloadState.IDLE)
    private val updates = mockk<AppUpdateService>()
    private var time = 0L
    private val requested = RequestedUpdate(updates) { time }

    init {
        every { updates.downloadState } returns state
        every { updates.downloadAndInstall(any()) } just Runs
        coEvery { updates.checkForUpdate() } returns UpdateCheck.Available(info)
    }

    private fun installs(count: Int) = verify(exactly = count) { updates.downloadAndInstall(info) }

    @Test fun `one request opens the installer once and a new request again`() = runTest {
        requested.handle(null); installs(0)
        repeat(3) { requested.handle("first"); time += 15 * 60_000 }
        installs(1)
        requested.handle("second"); installs(2)
    }

    @Test fun `failed search and failed download are retried after a pause`() = runTest {
        coEvery { updates.checkForUpdate() } returnsMany listOf(UpdateCheck.Failed("offline"), UpdateCheck.Available(info))
        requested.handle("first"); requested.handle("first")
        coVerify(exactly = 1) { updates.checkForUpdate() }
        time += 10 * 60_000; requested.handle("first"); installs(1)
        state.value = DownloadState.FAILED
        requested.handle("first"); installs(1)
        time += 10 * 60_000; requested.handle("first"); installs(2)
    }

    @Test fun `an installed version needs nothing`() = runTest {
        coEvery { updates.checkForUpdate() } returns UpdateCheck.Current
        repeat(2) { requested.handle("first"); time += 15 * 60_000 }
        coVerify(exactly = 1) { updates.checkForUpdate() }; installs(0)
    }

    @Test fun `the poll reports the version and passes the request on`() = runTest {
        val api = mockk<ScannerApi>()
        val device = DeviceRegistration("device-1", "Scanner", "rfid-handheld")
        assertEquals(BuildConfig.VERSION_NAME, device.app_version); assertEquals(BuildConfig.VERSION_CODE, device.app_version_code)
        coEvery { api.checkRingCommand("device-1") } returns Response.success(ApiResponse(RingCommandResponse(update_requested_at = "first"), null))
        val seen = mutableListOf<String?>()
        assertTrue(refreshScannerPresence(api, mockk(), device, false) { seen += it })
        assertEquals(listOf<String?>("first"), seen)
    }
}
