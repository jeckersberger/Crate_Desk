package com.rentflow.scanner.ui.flightcases

import org.junit.Assert.assertEquals
import org.junit.Test

class FlightcaseContentsTest {
    @Test fun `names what is missing, extra or complete`() {
        assertEquals("Soll 5 · noch nicht gezählt", contentStatus(5, null))
        assertEquals("Soll 5 · 5 fehlt", contentStatus(5, 0))
        assertEquals("Soll 5 · vollständig", contentStatus(5, 5))
        assertEquals("Soll 5 · 2 zu viel", contentStatus(5, 7))
        assertEquals("Gehört nicht hinein · 1 zu viel", contentStatus(0, 1))
    }
}
