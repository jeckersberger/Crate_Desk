package com.rentflow.scanner.data.hardware

import org.junit.Assert.*
import org.junit.Test

class RfidRepeatFilterTest {
    private var time = 0L
    private val filter = RfidRepeatFilter(1_000) { time }

    @Test fun `tag counts once while it stays in range`() {
        assertTrue(filter.isNew("A"))
        repeat(20) { time += 900; assertFalse(filter.isNew("A")) }
        assertTrue(filter.isNew("B"))
    }
    @Test fun `tag counts again with the next pull`() {
        filter.isNew("A"); time += 1_000; assertTrue(filter.isNew("A"))
    }
    @Test fun `tag counts again for another project`() {
        filter.isNew("A"); filter.reset(); assertTrue(filter.isNew("A"))
    }
}
