package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.repository.MyDayRepository
import com.rentflow.scanner.domain.model.Project
import io.mockk.*
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.util.UUID

class MyDayRepositoryTest {
    private val api = mockk<MyDayApi>()
    private val projects = mockk<ProjectApi>()
    private val repository = MyDayRepository(api, projects)
    private val now = Instant.parse("2026-12-31T10:00:00Z")
    private val zone = ZoneId.of("Europe/Berlin")
    private fun <T> ok(value: T) = Response.success(ApiResponse(value, null))
    private fun <T> refused(code: Int, message: String): Response<T> =
        Response.error(code, """{"data":null,"error":{"code":"X","message":"$message"}}""".toResponseBody())

    @Test fun showsOpenAssignmentsInOrderWithTheirProject() = runTest {
        coEvery { api.assignments() } returns ok(listOf(
            AssignmentDto("later", "p", "Licht", "2027-01-02", "2027-01-02", status = "planned"),
            AssignmentDto("today", "p", "Ton", "2026-12-30", "2026-12-31", status = "confirmed"),
            AssignmentDto("over", "old", "Ton", "2026-12-31", null, "2026-12-31T06:00:00Z", "2026-12-31T09:00:00Z", status = "confirmed"),
            AssignmentDto("yesterday", "old", "Ton", "2026-12-30", "2026-12-30", status = "confirmed"),
            AssignmentDto("cancelled", "old", "Ton", "2027-01-05", status = "cancelled")))
        coEvery { projects.getProject("p") } returns ok(Project("p", "Stadtfest", "active", null))
        coEvery { api.tours() } returns ok(emptyList()); coEvery { api.tasks() } returns ok(emptyList())
        val day = repository.load(now, zone)
        assertEquals(listOf("today" to "Stadtfest", "later" to "Stadtfest"), day.assignments!!.map { it.id to it.project })
        assertNull(day.assignmentsHint)
        coVerify(exactly = 1) { projects.getProject(any()) }
    }

    @Test fun onePartFailingLeavesTheOthersAndIsNotShownAsEmpty() = runTest {
        coEvery { api.assignments() } returns refused(404, "Zu diesem Konto gibt es keine Person im Team.")
        coEvery { api.tours() } throws IOException("offline")
        coEvery { api.tasks() } returns ok(listOf(TaskDto("t", "Koffer packen", status = "open", priority = "high", revision = 3, project_name = "Stadtfest", customer_name = ""),
            TaskDto("d", "Fertig", status = "done", revision = 1)))
        val day = repository.load(now, zone)
        assertNull(day.assignments); assertNotNull(day.assignmentsHint); assertNull(day.tours)
        val task = day.tasks!!.single()
        assertTrue(task.urgent); assertEquals(listOf("Stadtfest"), task.about); assertEquals(3L, task.revision)
    }

    @Test fun everyStepOfATourSendsOnlyWhatIsKnown() = runTest {
        val id = UUID.randomUUID().toString()
        fun tour(status: String) = TourDto(id, "delivery", status, "Lager", "Festplatz", km_start = 100)
        coEvery { api.tour(id) } returns ok(tour("loading"))
        coEvery { api.setTourStatus(id, any()) } answers { ok(tour(secondArg<TourStep>().status)) }
        coEvery { api.recordDelivery(id, any()) } returns ok(tour("delivered").copy(has_delivery_proof = true))
        val loaded = repository.tour(id)
        assertEquals("in_transit", repository.step(loaded, "in_transit", kmStart = 100).status)
        coVerify { api.setTourStatus(id, TourStep("in_transit", 100, null)) }
        assertTrue(repository.deliver(loaded, " Max ", byteArrayOf(-119, 80, 78, 71), now).signed)
        coVerify { api.recordDelivery(id, DeliveryBody("Max", "2026-12-31T10:00:00Z", "", "iVBORw==")) }
        assertTrue(runCatching { repository.tour("../andere") }.isFailure)
    }
}
