package com.rentflow.scanner.data.hardware

import java.util.concurrent.Executor

/** Blocking calls of the RFID module. */
interface RfidLink {
    fun connect(): Boolean
    fun startRead()
    fun stopRead()
    fun disconnect()
}

/**
 * Runs every call of the module in order on one background thread. Powering the module up takes about
 * two seconds; the app stays usable meanwhile and reading starts as soon as the module answers, if the
 * trigger is still held.
 */
class RfidSession(private val link: RfidLink, private val worker: Executor, private val failed: (Exception?) -> Unit = {}) {
    @Volatile var wanted = false
        private set
    private var connected = false
    private var reading = false

    private fun run(block: () -> Unit) = worker.execute { try { block() } catch (e: Exception) { reading = false; failed(e) } }
    private fun ready(): Boolean {
        if (!connected) connected = link.connect()
        return connected
    }

    /** Connects ahead of time so that the first pull of the trigger reads at once. */
    fun prepare() = run { ready() }
    fun start() {
        wanted = true
        run {
            if (!wanted || reading) return@run
            if (!ready()) { wanted = false; failed(null); return@run }
            if (wanted) { link.startRead(); reading = true }
        }
    }
    fun stop() {
        wanted = false
        run { if (reading) { reading = false; link.stopRead() } }
    }
    fun close() {
        wanted = false
        run {
            try { if (reading) { reading = false; link.stopRead() } }
            finally { val open = connected; connected = false; if (open) link.disconnect() }
        }
    }
    /** The module ends a read round by itself; continue while reading is still wanted. */
    fun roundEnded() = run { if (reading && wanted) link.startRead() }
    /** For single commands such as reading memory; call from a background thread. */
    fun <T> command(block: () -> T): T? {
        val result = java.util.concurrent.FutureTask { if (ready()) block() else null }
        worker.execute(result)
        return result.get()
    }
}
