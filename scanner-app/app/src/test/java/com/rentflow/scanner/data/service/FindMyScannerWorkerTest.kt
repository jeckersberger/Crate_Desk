package com.rentflow.scanner.data.service

import com.rentflow.scanner.data.api.ApiResponse
import com.rentflow.scanner.data.api.DeviceRegistration
import com.rentflow.scanner.data.api.RingCommandResponse
import com.rentflow.scanner.data.api.ScannerApi
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import retrofit2.Response

class FindMyScannerWorkerTest {
    private val api = mockk<ScannerApi>()
    private val ring = mockk<FindMyScannerService>(relaxed = true)
    private val device = DeviceRegistration("device-1", "RFIDUH7 PRO", "rfid-handheld")

    @Test
    fun `registers device and acknowledges ring command`() = runTest {
        coEvery { api.registerDevice(device) } returns Response.success(ApiResponse(Unit, null))
        coEvery { api.checkRingCommand(device.device_id) } returns
            Response.success(ApiResponse(RingCommandResponse(true), null))
        coEvery { api.acknowledgeRing(mapOf("device_id" to device.device_id)) } returns
            Response.success(ApiResponse(Unit, null))

        assertTrue(refreshScannerPresence(api, ring, device, register = true))

        coVerify(exactly = 1) { api.registerDevice(device) }
        verify(exactly = 1) { ring.ring() }
        coVerify(exactly = 1) { api.acknowledgeRing(mapOf("device_id" to device.device_id)) }
    }

    @Test
    fun `keeps heartbeat without registering again`() = runTest {
        coEvery { api.checkRingCommand(device.device_id) } returns
            Response.success(ApiResponse(RingCommandResponse(false), null))

        assertTrue(refreshScannerPresence(api, ring, device, register = false))

        coVerify(exactly = 0) { api.registerDevice(any()) }
        verify(exactly = 0) { ring.ring() }
    }

    @Test
    fun `retries registration after failed heartbeat`() = runTest {
        coEvery { api.checkRingCommand(device.device_id) } returns Response.error(
            404,
            "missing".toResponseBody(),
        )

        assertFalse(refreshScannerPresence(api, ring, device, register = false))
    }
}
