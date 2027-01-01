package com.rentflow.scanner.data.hardware

import android.content.Context
import android.device.ScanManager
import android.device.scanner.configuration.PropertyID
import android.device.scanner.configuration.Triggering
import android.util.Log
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import com.rfid.trans.ReadTag
import com.rfid.trans.ReaderHelp
import com.rfid.trans.TagCallback
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow

/**
 * Real hardware scanner implementation for the CF-H906 UHF PDA.
 *
 * Barcode: Uses android.device.ScanManager (built-in barcode engine).
 *          Receives results via BroadcastReceiver in intent output mode.
 *
 * UHF RFID: Uses com.rfid.trans.ReaderHelp (rfiddrive-release.aar).
 *           Connects via serial port /dev/ttyHSL0 at 115200 baud.
 *           Tags arrive via TagCallback on background thread.
 */
class CfH906HardwareScanner(
    private val context: Context,
) : HardwareScanner {

    companion object {
        private const val TAG = "CfH906Scanner"
        private const val RFID_SERIAL_PORT = "/dev/ttyHSL0"
        private const val RFID_BAUD_RATE = 115200
        // RFIDUH7-PRO / SQ53S needs time after POGO power-on before serial commands.
        // A 300 ms cold start returns reader timeout 48 on physical hardware.
        private const val RFID_POWER_UP_MILLIS = 2000L
        private const val RFID_DEFAULT_PASSWORD = "00000000"
        /** Strongest first; a module that does not know a value refuses it. */
        private val RFID_POWER_DBM = intArrayOf(33, 30)
        /**
         * Radio profile 13 hears weak answers best. Measured on the DT50S with ten small tags around it:
         * 10 of 10 read, against 3 to 4 with the factory profile 5. Only modules of type 2 know it.
         */
        private const val RFID_PROFILE: Byte = 13
        private const val RFID_MODULE_WITH_PROFILES = 2
    }

    // --- Barcode ---
    private var scanManager: ScanManager? = null
    private val broadcastReceiver = BroadcastScannerReceiver { scanManager?.lockTrigger() }
    private var isBarcodeOpen = false

    override val barcodeScanEvents: Flow<BarcodeScanEvent> = broadcastReceiver.scanEvents

    // --- Trigger State ---
    private val _triggerState = MutableSharedFlow<Boolean>(extraBufferCapacity = 10)
    override val triggerState: Flow<Boolean> = _triggerState

    // --- UHF RFID ---
    private val rfidReader by lazy { ReaderHelp() }
    @Volatile private var rfidFailed = false
    private val rfidThread = java.util.concurrent.Executors.newSingleThreadExecutor { Thread(it, "rfid") }
    private val rfid = RfidSession(object : RfidLink {
        override fun connect() = connectRfid().also { rfidFailed = !it }
        override fun startRead() { rfidReader.StartRead(); Log.d(TAG, "RFID bulk read started") }
        override fun stopRead() { rfidReader.StopRead(); Log.d(TAG, "RFID bulk read stopped") }
        override fun disconnect() { try { rfidReader.DisConnect() } finally { OtgUtils.setPOGOPINEnable(false) }; Log.d(TAG, "RFID closed") }
    }, rfidThread) { error ->
        Log.e(TAG, "RFID reader does not answer", error)
        android.os.Handler(android.os.Looper.getMainLooper()).post {
            android.widget.Toast.makeText(context, text(R.string.rfid_reader_not_responding_try_again), android.widget.Toast.LENGTH_LONG).show()
        }
    }

    private val _rfidReadEvents = MutableSharedFlow<RfidReadEvent>(extraBufferCapacity = 64)
    override val rfidReadEvents: Flow<RfidReadEvent> = _rfidReadEvents


    private val rfidCallback = object : TagCallback {
        override fun tagCallback(tag: ReadTag?) {
            tag ?: return
            val epc = tag.epcId?.uppercase() ?: return
            val rssi = tag.rssi
            // EPC is the binding and resolve identifier in every application flow.
            _rfidReadEvents.tryEmit(RfidReadEvent(epc, "", rssi))
        }

        override fun StopReadCallBack() = rfid.roundEnded()
    }

    // ==================== Barcode Scanner ====================

    override fun appInFront(front: Boolean) {
        try {
            val manager = scanManager ?: ScanManager()
            // Also releases a lock left behind when the app was killed.
            if (front && isBarcodeOpen) manager.lockTrigger() else manager.unlockTrigger()
        } catch (e: Exception) {
            Log.w(TAG, "Trigger lock not available: ${e.message}")
        }
    }

    override fun initBarcodeScan() {
        try {
            if (scanManager == null) {
                scanManager = ScanManager()
            }
            if (!isBarcodeOpen) {
                val opened = scanManager?.openScanner() ?: false
                if (opened) {
                    isBarcodeOpen = true
                    // Switch to intent output mode (broadcasts result)
                    scanManager?.switchOutputMode(0)
                    // Trigger mode: HOST = we control start/stop via key events
                    try { scanManager?.setTriggerMode(Triggering.HOST) } catch (_: Exception) {}
                    // The system would still start the barcode reader itself on every pull of the trigger,
                    // also while reading RFID. Locked, the key only reaches the app, which decides. The lock
                    // also blocks startDecode, so it is lifted for the duration of a barcode scan.
                    scanManager?.lockTrigger()
                    // Disable keyboard wedge so we get broadcast instead
                    scanManager?.setParameterInts(
                        intArrayOf(PropertyID.WEDGE_KEYBOARD_ENABLE),
                        intArrayOf(0)
                    )
                    // Register receiver
                    // The scan service of the device sends the result, so the receiver must stay reachable from outside.
                    androidx.core.content.ContextCompat.registerReceiver(context, broadcastReceiver, broadcastReceiver.getIntentFilter(),
                        androidx.core.content.ContextCompat.RECEIVER_EXPORTED)
                    Log.d(TAG, "Barcode scanner initialized in HOST mode (trigger keys pass through)")
                } else {
                    Log.e(TAG, "Failed to open barcode scanner")
                }
            }
        } catch (e: Exception) {
            Log.e(TAG, "Error initializing barcode scanner", e)
        }
    }

    override fun startBarcodeScan() {
        initBarcodeScan()
        try {
            scanManager?.unlockTrigger()
            scanManager?.startDecode()
        } catch (e: Exception) {
            Log.e(TAG, "Error starting barcode decode", e)
        }
    }

    override fun stopBarcodeScan() {
        try {
            scanManager?.stopDecode()
            scanManager?.lockTrigger()
        } catch (e: Exception) {
            Log.e(TAG, "Error stopping barcode scan", e)
        }
    }

    override fun closeBarcodeScan() {
        try {
            if (isBarcodeOpen) {
                scanManager?.stopDecode()
                scanManager?.unlockTrigger()
                scanManager?.closeScanner()
                try { context.unregisterReceiver(broadcastReceiver) } catch (_: Exception) {}
                isBarcodeOpen = false
                scanManager = null
                Log.d(TAG, "Barcode scanner closed")
            }
        } catch (e: Exception) {
            Log.e(TAG, "Error closing barcode scanner", e)
        }
    }


    // ==================== UHF RFID ====================

    private fun connectRfid(): Boolean {
        try {
            // Power on POGO pin for RFID module
            OtgUtils.setPOGOPINEnable(true)
            Thread.sleep(RFID_POWER_UP_MILLIS)

            var result = rfidReader.Connect(RFID_SERIAL_PORT, RFID_BAUD_RATE, 1)
            if (result != 0) {
                // Fallback to 57600 baud
                result = rfidReader.Connect(RFID_SERIAL_PORT, 57600, 1)
            }
            if (result == 0) {
                rfidReader.SetCallBack(rfidCallback)

                // The most range: full power and the most sensitive radio profile.
                try {
                    val read = RFID_POWER_DBM.firstOrNull { rfidReader.SetRfPower(it.toByte()) == 0 }
                    val write = RFID_POWER_DBM.firstOrNull { rfidReader.SetWritePower(it.toByte()) == 0 }
                    val profile = if (rfidReader.ModuleType == RFID_MODULE_WITH_PROFILES) rfidReader.SetProfile(RFID_PROFILE) else 0
                    Log.d(TAG, "RFID power read $read dBm, write $write dBm, profile result $profile")
                    if (read == null || profile != 0) Log.w(TAG, "RFID reader refused a setting; the range may be shorter")
                } catch (e: Exception) {
                    Log.w(TAG, "Could not set RF power: ${e.message}")
                }

                // Configure inventory session — Session 0 for best weak-tag sensitivity
                try {
                    val param = rfidReader.GetInventoryPatameter()
                    param.Session = 0 // Session 0: re-reads tags every round (better for weak tags)
                    rfidReader.SetInventoryPatameter(param)
                } catch (e: Exception) {
                    Log.w(TAG, "Could not set inventory params: ${e.message}")
                }

                Log.d(TAG, "RFID connected, reader type: ${rfidReader.GetReaderType()}")
                return true
            } else {
                Log.e(TAG, "RFID connect failed with code: $result")
                OtgUtils.setPOGOPINEnable(false)
                return false
            }
        } catch (e: Exception) {
            Log.e(TAG, "Error connecting RFID", e)
            return false
        }
    }

    override fun prepareRfid() = rfid.prepare()
    override fun startRfidBulkRead() = rfid.start()
    override fun stopRfid() = rfid.stop()
    override fun closeRfid() = rfid.close()

    override suspend fun readTid(epc: String): String? = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        try {
            // Memory Bank 2 = TID, WordPtr 0, read 6 words (12 bytes)
            rfid.command { rfidReader.ReadData_G2(epc, 2.toByte(), 0, 6.toByte(), RFID_DEFAULT_PASSWORD) }?.uppercase()
        } catch (e: Exception) {
            Log.e(TAG, "Error reading TID for EPC $epc", e)
            null
        }
    }

    /** False only after a failed connection; that starts the next attempt right away. */
    override fun isRfidAvailable(): Boolean {
        if (rfidFailed) rfid.prepare()
        return !rfidFailed
    }

    // ==================== Lifecycle ====================

    override fun destroy() {
        try {
            // Barcode
            if (isBarcodeOpen) {
                scanManager?.stopDecode()
                scanManager?.unlockTrigger()
                scanManager?.closeScanner()
                try {
                    context.unregisterReceiver(broadcastReceiver)
                } catch (_: Exception) {}
                isBarcodeOpen = false
            }
            rfid.close()
            Log.d(TAG, "Scanner destroyed, resources released")
        } catch (e: Exception) {
            Log.e(TAG, "Error during destroy", e)
        }
    }
}
