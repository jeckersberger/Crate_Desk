package com.rentflow.scanner.data.hardware

/**
 * While the trigger is held, the module reports every tag in range many times per second. Each tag counts
 * once per pull; it counts again after it was out of range or the trigger was released for [quietMs].
 */
class RfidRepeatFilter(private val quietMs: Long = 1_000, private val now: () -> Long = { System.nanoTime() / 1_000_000 }) {
    private val seen = HashMap<String, Long>()

    @Synchronized
    fun isNew(epc: String): Boolean {
        val time = now()
        seen.values.removeAll { time - it >= quietMs }
        return seen.put(epc, time) == null
    }

    @Synchronized
    fun reset() = seen.clear()
}
