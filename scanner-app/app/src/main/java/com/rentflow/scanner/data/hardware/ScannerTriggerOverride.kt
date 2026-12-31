package com.rentflow.scanner.data.hardware

import javax.inject.Inject
import javax.inject.Singleton

/** A visible workflow can own the physical trigger without changing saved scan preferences. */
@Singleton
class ScannerTriggerOverride @Inject constructor() {
    private class Lease(val byMode: Boolean, val handler: (Boolean) -> Unit)
    private var current: Lease? = null

    @Synchronized
    fun acquire(byMode: Boolean = false, handler: (Boolean) -> Unit): AutoCloseable {
        val lease = Lease(byMode, handler)
        current = lease
        return AutoCloseable { synchronized(this) { if (current === lease) current = null } }
    }

    /** A workflow that reads by mode leaves the key to the barcode reader while the user has chosen barcodes. */
    fun dispatch(pressed: Boolean, rfidMode: Boolean = true): Boolean {
        val lease = synchronized(this) { current } ?: return false
        if (lease.byMode && !rfidMode) return false
        lease.handler(pressed)
        return true
    }
}
