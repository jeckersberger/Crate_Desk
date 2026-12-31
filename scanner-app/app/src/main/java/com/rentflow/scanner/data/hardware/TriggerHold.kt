package com.rentflow.scanner.data.hardware

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * A short tap on the trigger would end reading before the RFID module finished its first round.
 * The release is therefore passed on only after [minimumMs]; longer pulls end at once.
 */
class TriggerHold(private val scope: CoroutineScope, private val minimumMs: Long = 150, private val action: (Boolean) -> Unit) {
    private var held = false
    private var minimum: Job? = null
    private var release: Job? = null

    fun down() {
        if (held) return // key repeat
        finish()
        held = true
        minimum = scope.launch { delay(minimumMs) }
        action(true)
    }
    fun up() {
        if (!held) return
        held = false
        val wait = minimum
        if (wait == null || wait.isCompleted) { action(false); return }
        release = scope.launch { wait.join(); release = null; action(false) }
    }
    /** Ends a pull at once, for example when the app leaves the screen. */
    fun finish() {
        val open = held || release != null
        held = false; release?.cancel(); release = null; minimum?.cancel(); minimum = null
        if (open) action(false)
    }
}
