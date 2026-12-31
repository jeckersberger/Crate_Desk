package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.util.UUID

class ConditionRepositoryTest {
    private val api = mockk<ConditionApi>()
    private val repository = ConditionRepository(api)
    private val project = UUID.randomUUID().toString()
    private fun <T> ok(value: T) = Response.success(ApiResponse(value, null))

    @Test fun readsNumbersTheWayPeopleTypeThem() {
        assertEquals(1234.5, ReadingKind.HOURS.parse("1.234,5")!!, 0.0)
        assertEquals(1234.5, ReadingKind.HOURS.parse(" 1234.5 ")!!, 0.0)
        assertEquals(12000.0, ReadingKind.KM.parse("12.000")!!, 0.0)
        assertEquals(1.5, ReadingKind.HOURS.parse("1,5")!!, 0.0)
        listOf("", "-1", "12,55", "abc", "1.2.3", "123456789").forEach { assertNull(it, ReadingKind.HOURS.parse(it)) }
        assertEquals(100.0, ReadingKind.FUEL.parse("100")!!, 0.0); assertNull(ReadingKind.FUEL.parse("101"))
        assertEquals("1.234,5 h", ReadingKind.HOURS.display(1234.5))
    }

    @Test fun onlyATankMayShowLess() {
        val meter = Meter("eq", "", ReadingKind.HOURS, 100.0, null)
        assertTrue(meter.drops(99.0)); assertFalse(meter.drops(100.0))
        assertFalse(meter.copy(kind = ReadingKind.FUEL).drops(5.0)); assertFalse(meter.copy(before = null).drops(5.0))
    }

    @Test fun issueAndReturnShowTheirOwnDevicesAndTheRightComparison() = runTest {
        fun reading(moment: String, value: Double) = ReadingDto("r", "hours", value, moment)
        coEvery { api.projectReadings(project) } returns ok(listOf(
            ReadingDeviceDto("out", "Aggregat", listOf("hours", "fuel", "neu"), true, false, mapOf("hours" to 90.0), listOf(reading("checkout", 100.0))),
            ReadingDeviceDto("back", "Stapler", listOf("hours"), true, true, mapOf("hours" to 90.0), listOf(reading("checkout", 100.0), reading("checkin", 120.0))),
            ReadingDeviceDto("later", "Bühne", listOf("hours"), false, false)))
        val issued = repository.meters(ReadingScope.Issue(project))
        assertEquals(listOf("out:hours", "out:fuel"), issued.map { it.key })
        assertEquals(90.0, issued[0].before!!, 0.0); assertEquals(100.0, issued[0].stored!!, 0.0); assertNull(issued[1].before)
        val returned = repository.meters(ReadingScope.Return(project)).single()
        assertEquals("back", returned.equipmentId); assertEquals(100.0, returned.before!!, 0.0); assertEquals(120.0, returned.stored!!, 0.0)
    }

    @Test fun aNoteNamesItsMomentAndKeepsTheGivenOperation() = runTest {
        val sent = slot<NewReading>()
        coEvery { api.addReading("eq", capture(sent)) } answers { ok(ReadingDto("r", "km", sent.captured.value, "checkin")) }
        repository.note(ReadingScope.Return(project), Meter("eq", "", ReadingKind.KM, 10.0, null), 5.0, true, "operation")
        assertEquals(NewReading("operation", "km", 5.0, "checkin", project, "", true), sent.captured)
        coEvery { api.addReading("eq", any()) } returns ok(ReadingDto("r", "hours", 5.0, "checkin"))
        assertTrue(runCatching { repository.note(ReadingScope.Return(project), Meter("eq", "", ReadingKind.KM, null, null), 5.0, false, "x") }.isFailure)
    }

    @Test fun cleaningListsWhatIsOpenAndReportsTheTotal() = runTest {
        fun row(id: String, cleaned: Int, back: String) = CleaningDto(id, "eq$id", "Kabel $id", "C$id", "Stk", 10, cleaned, back)
        coEvery { api.cleaning() } returns ok(listOf(row("b", 4, "2026-12-02"), row("done", 10, "2026-11-01"), row("a", 0, "2026-12-01")))
        val jobs = repository.cleaning()
        assertEquals(listOf("a", "b"), jobs.map { it.id }); assertEquals(6, jobs[1].open)
        coEvery { api.setCleaned("b", CleanedBody(7)) } returns ok(row("b", 7, "2026-12-02"))
        assertEquals(3, repository.reportCleaned(jobs[1], 3).open)
        listOf(0, 7).forEach { assertTrue(runCatching { repository.reportCleaned(jobs[1], it) }.isFailure) }
        coVerify(exactly = 1) { api.setCleaned(any(), any()) }
    }
}
