package com.rentflow.scanner.data.hardware

import com.rentflow.scanner.data.repository.DeviceQuestions
import com.rentflow.scanner.data.repository.ScanCandidate
import io.mockk.*
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.*
import org.junit.Assert.assertEquals
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ScreenScannerTest {
    private val codes = MutableSharedFlow<BarcodeScanEvent>()
    private val device = mockk<HardwareScanner>(relaxed = true) {
        every { barcodeScanEvents } returns codes; every { rfidReadEvents } returns MutableSharedFlow(); every { triggerState } returns MutableSharedFlow()
    }
    private val claims = ScannerClaims()
    private val old = ScreenScanner(device, claims); private val next = ScreenScanner(device, claims)

    @Test fun `late close of the previous screen leaves the reader to the next one`() {
        old.initBarcodeScan(); next.initBarcodeScan(); clearMocks(device, answers = false)
        old.stopRfid(); old.closeRfid(); old.stopBarcodeScan(); old.closeBarcodeScan()
        verify { device wasNot Called }
        next.closeBarcodeScan(); next.closeRfid(); verify(exactly = 1) { device.closeBarcodeScan(); device.closeRfid() }
    }
    @Test fun `a running read ends when another screen takes over`() {
        old.startRfidBulkRead(); next.prepareRfid(); verifyOrder { device.startRfidBulkRead(); device.stopRfid(); device.prepareRfid() }
    }
    @Test fun `scans reach only the screen in use`() = runTest(UnconfinedTestDispatcher()) {
        val seen = mutableListOf<String>()
        backgroundScope.launch { old.barcodeScanEvents.collect { seen += "old" } }
        backgroundScope.launch { next.barcodeScanEvents.collect { seen += "next" } }
        old.initBarcodeScan(); next.initBarcodeScan(); codes.emit(BarcodeScanEvent("X", ""))
        assertEquals(listOf("next"), seen)
    }
    @Test fun `barcodes wait while a question about the last one is open`() = runTest(UnconfinedTestDispatcher()) {
        val seen = mutableListOf<String>(); next.initBarcodeScan()
        backgroundScope.launch { next.barcodeScanEvents.collect { seen += it.barcode } }
        val answer = backgroundScope.async { DeviceQuestions.ask(listOf(ScanCandidate("1", "A", ""), ScanCandidate("2", "B", ""))) }
        codes.emit(BarcodeScanEvent("X", "")); DeviceQuestions.open.value!!.let { it.choose(it.candidates[1]) }
        assertEquals("2", answer.await()); codes.emit(BarcodeScanEvent("Y", "")); assertEquals(listOf("Y"), seen)
    }
}
