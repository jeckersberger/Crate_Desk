package com.rentflow.scanner.hardware

import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.rentflow.scanner.data.hardware.CfH906HardwareScanner
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger

/** Explicit opt-in hardware inventory only: no repository, login, pairing, or stock API. */
@RunWith(AndroidJUnit4::class)
class PhysicalRfidReadTest {
    @Test
    fun readsNearbyTagsWithoutBackendWrites() = runBlocking {
        assumeTrue(InstrumentationRegistry.getArguments().getString("physicalRfid") == "true")
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val scanner = CfH906HardwareScanner(instrumentation.targetContext)
        val tags = ConcurrentHashMap.newKeySet<String>()
        val callbacks = AtomicInteger()
        // UNDISPATCHED registers the SharedFlow collector before starting the reader.
        val listener = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {
            scanner.rfidReadEvents.collect {
                if (it.epc.isNotBlank()) {
                    tags.add(it.epc)
                    callbacks.incrementAndGet()
                }
            }
        }
        try {
            scanner.startRfidBulkRead()
            delay(6000)
        } finally {
            try { scanner.stopRfid() } finally {
                try { scanner.closeRfid() } finally {
                    try { scanner.destroy() } finally { listener.cancelAndJoin() }
                }
            }
        }
        instrumentation.sendStatus(0, Bundle().apply {
            putInt("rfid_unique_epc_count", tags.size)
            putInt("rfid_callback_count", callbacks.get())
        })
        assertTrue("No nearby RFID tags received; inspect reader-specific diagnostics", tags.isNotEmpty())
    }
}
