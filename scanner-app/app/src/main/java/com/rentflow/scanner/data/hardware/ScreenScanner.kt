package com.rentflow.scanner.data.hardware

import com.rentflow.scanner.data.repository.DeviceQuestions
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.filter
import javax.inject.Inject
import javax.inject.Qualifier
import javax.inject.Singleton

/** The one real reader, for the activity that receives the physical trigger. */
@Qualifier annotation class DeviceScanner

@Singleton
class ScannerClaims @Inject constructor() {
    @Volatile internal var owner: ScreenScanner? = null
}

/**
 * Each screen gets its own view of the reader. The screen that used it last owns it: when areas change,
 * the previous one closes late, after the next one has already started, and must not switch it off again.
 */
class ScreenScanner(private val device: HardwareScanner, private val claims: ScannerClaims) : HardwareScanner {
    private val mine get() = claims.owner === this
    private fun claim() {
        if (mine) return
        if (claims.owner != null) device.stopRfid()
        claims.owner = this
    }
    /** While „Welches Gerät ist es?“ is open, the next barcode would only open a second window on top. */
    override val barcodeScanEvents: Flow<BarcodeScanEvent> = device.barcodeScanEvents.filter { mine && DeviceQuestions.open.value == null }
    override val rfidReadEvents: Flow<RfidReadEvent> = device.rfidReadEvents.filter { mine }
    override val triggerState: Flow<Boolean> = device.triggerState.filter { mine }

    override fun initBarcodeScan() { claim(); device.initBarcodeScan() }
    override fun startBarcodeScan() { claim(); device.startBarcodeScan() }
    override fun stopBarcodeScan() { if (mine) device.stopBarcodeScan() }
    override fun closeBarcodeScan() { if (mine) device.closeBarcodeScan() }
    override fun prepareRfid() { claim(); device.prepareRfid() }
    override fun startRfidBulkRead() { claim(); device.startRfidBulkRead() }
    override fun stopRfid() { if (mine) device.stopRfid() }
    override fun closeRfid() { if (mine) device.closeRfid() }
    override suspend fun readTid(epc: String): String? { claim(); return device.readTid(epc) }
    override fun isRfidAvailable(): Boolean { claim(); return device.isRfidAvailable() }
    override fun destroy() { closeRfid(); closeBarcodeScan() }
}
