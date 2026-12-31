package com.rentflow.scanner.ui.components

import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.ui.checkout.ProjectUrgency
import com.rentflow.scanner.ui.checkout.toProjectsWithUrgency
import com.rentflow.scanner.ui.navigation.Routes
import com.rentflow.scanner.ui.navigation.needsLogin
import org.junit.Assert.*
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneId

class DisplayDatesTest {
    private val berlin = ZoneId.of("Europe/Berlin")
    private val today = LocalDate.of(2026, 12, 24)
    private fun project(id: String, start: String?) = Project(id, id, "active", null, start_date = start)

    /** BUG-021: no raw ISO text; calendar days must not shift with the time zone. */
    @Test fun isoValuesAreShownAsGermanDates() {
        assertEquals("24.12.2026", displayDay("2026-12-24T00:00:00Z")); assertEquals("24.12.2026", displayDay("2026-12-24"))
        assertEquals("24.12.2026 13:30", displayMoment("2026-12-24T12:30:15.123456Z", berlin))
        assertEquals("24.07.2026 14:30", displayMoment("2026-07-24T12:30:00Z", berlin))
        assertEquals("Datum unbekannt", displayDay(null)); assertEquals("Datum unbekannt", displayDay("bald"))
        assertEquals("Zeitpunkt unbekannt", displayMoment("bald", berlin)); assertEquals("Zeitpunkt unbekannt", displayMoment(0L, berlin))
    }

    @Test fun typedDatesMustExist() {
        assertEquals(LocalDate.of(2026, 2, 1), parseDayInput(" 1.2.2026 "))
        listOf("31.02.2026", "2026-02-01", "01.02.26", "01.13.2026", "", "morgen").forEach { assertNull(it, parseDayInput(it)) }
    }

    /** BUG-018: a missing or past start date never turns into "Noch -1 Tage". */
    @Test fun remainingDaysAreOnlyCountedForFutureStarts() {
        val rows = listOf(project("ohne", null), project("morgen", "2026-12-25T00:00:00Z"), project("gestern", "2026-12-23"),
            project("heute", "2026-12-24T00:00:00Z"), project("spaeter", "2027-01-10")).toProjectsWithUrgency(today)
        assertEquals(listOf("gestern", "heute", "morgen", "spaeter", "ohne"), rows.map { it.project.id })
        assertEquals(listOf(ProjectUrgency.OVERDUE, ProjectUrgency.TODAY, ProjectUrgency.UPCOMING, ProjectUrgency.NORMAL, ProjectUrgency.NORMAL), rows.map { it.urgency })
        assertNull(rows.last().daysUntilStart); assertEquals(1L, rows[2].daysUntilStart)
    }

    /** BUG-019: a signed-in user keeps the open screen and its back stack. */
    @Test fun loginScreenIsOnlyForcedWhenTheAccountIsGone() {
        assertFalse(needsLogin(true, Routes.HOME)); assertFalse(needsLogin(true, "checkout/p1"))
        assertTrue(needsLogin(false, Routes.HOME)); assertFalse(needsLogin(false, Routes.LOGIN)); assertFalse(needsLogin(false, null))
    }
}
