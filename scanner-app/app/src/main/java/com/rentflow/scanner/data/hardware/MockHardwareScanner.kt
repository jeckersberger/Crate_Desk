package com.rentflow.scanner.data.hardware

import android.content.Context
import androidx.core.content.ContextCompat
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow

/**
 * Stands in where the reader is missing. With a [context] (emulator, debug builds only) barcodes can be fed in:
 * `adb shell am broadcast -a android.intent.ACTION_DECODE_DATA --es barcode_string <code>`
 */
class MockHardwareScanner(context: Context? = null) : HardwareScanner {
    private val receiver = BroadcastScannerReceiver()
    override val barcodeScanEvents: Flow<BarcodeScanEvent> = receiver.scanEvents
    override val rfidReadEvents: Flow<RfidReadEvent> = emptyFlow()
    override val triggerState: Flow<Boolean> = emptyFlow()

    init { context?.let { ContextCompat.registerReceiver(it, receiver, receiver.getIntentFilter(), ContextCompat.RECEIVER_EXPORTED) } }

    override fun initBarcodeScan() {}
    override fun startBarcodeScan() {}
    override fun stopBarcodeScan() {}
    override fun closeBarcodeScan() {}
    override fun startRfidBulkRead() {}
    override fun stopRfid() {}
    override fun closeRfid() {}

    override suspend fun readTid(epc: String): String? {
        delay(200)
        return "E2801160MOCK${epc.hashCode().toString(16).uppercase().takeLast(8)}"
    }

    override fun isRfidAvailable(): Boolean = true
    override fun destroy() {}
}
