package com.rentflow.scanner.data.hardware

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.*
import org.junit.Assert.assertEquals
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class TriggerHoldTest {
    private val events = mutableListOf<Boolean>()
    private fun TestScope.hold() = TriggerHold(backgroundScope, 600) { events += it }

    @Test fun `short tap reads for the minimum time`() = runTest {
        val hold = hold(); hold.down(); advanceTimeBy(20); hold.up(); advanceTimeBy(500); assertEquals(listOf(true), events)
        advanceTimeBy(100); runCurrent(); assertEquals(listOf(true, false), events)
    }
    @Test fun `long pull ends at once and key repeat is ignored`() = runTest {
        val hold = hold(); hold.down(); hold.down(); advanceTimeBy(700); hold.down(); hold.up()
        assertEquals(listOf(true, false), events); hold.up(); advanceTimeBy(700); assertEquals(2, events.size)
    }
    @Test fun `second tap closes the first one before it starts`() = runTest {
        val hold = hold(); hold.down(); hold.up(); hold.down(); assertEquals(listOf(true, false, true), events)
        advanceTimeBy(700); assertEquals(3, events.size); hold.up(); assertEquals(listOf(true, false, true, false), events)
    }
    @Test fun `leaving the app ends an open pull once`() = runTest {
        val hold = hold(); hold.down(); hold.finish(); hold.up(); hold.finish(); advanceTimeBy(700)
        assertEquals(listOf(true, false), events)
    }
}
