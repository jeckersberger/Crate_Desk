package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.hardware.ScannerTriggerOverride
import org.junit.Assert.*
import org.junit.Test

class ScannerTriggerOverrideTest {
    @Test fun triggerFallsBackAfterVisibleWorkflowReleasesIt() {
        val router = ScannerTriggerOverride()
        val events = mutableListOf<Boolean>()
        assertFalse(router.dispatch(true))
        val lease = router.acquire { events += it }
        assertTrue(router.dispatch(true)); assertTrue(router.dispatch(false))
        assertEquals(listOf(true, false), events)
        lease.close(); assertFalse(router.dispatch(true))
        assertEquals(2, events.size)
    }
    @Test fun lateDisposalCannotDetachTheNewVisibleWorkflow() {
        val router = ScannerTriggerOverride()
        var oldHits = 0; var newHits = 0
        val old = router.acquire { oldHits++ }
        val latest = router.acquire { newHits++ }
        old.close(); router.dispatch(true)
        assertEquals(0, oldHits); assertEquals(1, newHits)
        latest.close(); assertFalse(router.dispatch(false))
    }
}
