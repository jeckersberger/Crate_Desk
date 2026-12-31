package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.*
import com.rentflow.scanner.worker.nextForOffline
import com.google.gson.JsonArray
import io.mockk.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.time.LocalDate

/** Packing lists stay usable without a connection, say how old they are and expire. */
class OfflineCacheTest {
    private class MemoryAnswers : CachedAnswerDao {
        val rows = mutableMapOf<Pair<String, String>, CachedAnswerEntity>()
        override suspend fun save(answer: CachedAnswerEntity) { rows[answer.scope to answer.name] = answer }
        override suspend fun find(scope: String, name: String, since: Long) = rows[scope to name]?.takeIf { it.savedAt >= since }
        override suspend fun findAll(scope: String, prefix: String, since: Long) = rows.values.filter { it.scope == scope && it.name.startsWith(prefix) && it.savedAt >= since }
        override suspend fun deleteOlderThan(before: Long) { rows.values.removeAll { it.savedAt < before } }
    }
    private val account = QueueOwner("tenant", "user")
    private var active: QueueOwner? = account
    private val server = MutableStateFlow("https://warehouse.invalid")
    private var clock = 1_000_000L
    private val tokens = mockk<TokenManager>().also { every { it.currentOwner() } answers { active } }
    private val settings = mockk<SettingsDataStore>().also { every { it.serverUrl } returns server }
    private val answers = MemoryAnswers()
    private val queue = BookingQueueTest.MemoryQueue()
    private val cache = OfflineCache(answers, queue, tokens, settings) { clock }
    private val api = mockk<ProjectApi>()
    private val projects = ProjectRepository(api, cache)
    private val offline = IOException("offline")

    private fun allocation(quantity: Int, issued: Int, requirement: String? = null, id: String = "row") = ProjectAllocationDto(id, "project", "eq",
        quantity, issued, 0, 0, issued, requirement_id = requirement, allocated_from = "2026-12-29T00:00:00Z")
    private fun serve(vararg rows: ProjectAllocationDto) {
        coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(rows.toList(), null))
        coEvery { api.getEquipment("eq") } returns Response.success(ApiResponse(EquipmentDto("eq", "BAR", "Light", rfid_tag = "E200"), null))
    }
    private fun disconnect() {
        coEvery { api.listProjectEquipment(any()) } throws offline
        coEvery { api.listProjects(any(), any(), any(), any()) } throws offline
        coEvery { api.listEquipmentAllocations(any()) } throws offline
    }
    private suspend fun queued(action: String, quantity: Int, at: Long): BulkScanEvent = BulkScanEvent("$action-$at", "device", "BAR", action,
        java.time.Instant.ofEpochMilli(at).toString(), "eq", "project", quantity = quantity, source_unassigned = action == "checkout")
        .also { queue.stageBookings(listOf(it), account) }

    @Test fun keptPackingListIsShownWithItsAgeOnlyWithoutConnection() = runTest {
        serve(allocation(5, 1))
        assertEquals(4, projects.listProjectEquipment("project").getOrThrow().single().unissued)
        assertNull(projects.equipmentSavedAt("project"))
        disconnect(); clock += 60_000
        assertEquals(4, projects.listProjectEquipment("project").getOrThrow().single().unissued)
        assertEquals(1_000_000L, projects.equipmentSavedAt("project"))
        serve(allocation(5, 2))
        assertEquals(3, projects.listProjectEquipment("project").getOrThrow().single().unissued)
        assertNull("Fresh again", projects.equipmentSavedAt("project"))
    }
    @Test fun anAnswerOfTheServerIsNeverReplacedByAnOldList() = runTest {
        serve(allocation(5, 1)); projects.listProjectEquipment("project")
        coEvery { api.listProjectEquipment("project") } returns Response.error(404, "{}".toResponseBody())
        assertTrue(projects.listProjectEquipment("project").isFailure)
    }
    @Test fun keptListsExpireAndBelongToOneAccountAndServer() = runTest {
        serve(allocation(5, 1)); projects.listProjectEquipment("project"); disconnect()
        active = QueueOwner("tenant", "other")
        assertTrue(projects.listProjectEquipment("project").isFailure)
        active = account; server.value = "https://other.invalid"
        assertTrue(projects.listProjectEquipment("project").isFailure)
        server.value = "https://warehouse.invalid"; clock += OfflineCache.MAX_AGE
        assertTrue(projects.listProjectEquipment("project").isSuccess)
        clock += 1
        assertEquals("offline", projects.listProjectEquipment("project").exceptionOrNull()?.message)
    }
    @Test fun answerThatArrivesAfterAnAccountChangeIsNotKept() = runTest {
        serve(allocation(5, 1))
        coEvery { api.getEquipment("eq") } coAnswers { active = QueueOwner("tenant", "other")
            Response.success(ApiResponse(EquipmentDto("eq", "BAR", "Light"), null)) }
        projects.listProjectEquipment("project")
        assertTrue(answers.rows.isEmpty())
    }
    @Test fun ownQueuedBookingsReduceWhatIsStillOpen() = runTest {
        serve(allocation(5, 1)); projects.listProjectEquipment("project"); disconnect()
        val issue = queued("checkout", 3, clock + 10)
        projects.listProjectEquipment("project").getOrThrow().single().let { assertEquals(1, it.unissued); assertEquals(4, it.outstanding) }
        queue.acknowledge(listOf(issue.event_id), account.tenantId, account.userId)
        assertEquals("Confirmed after the list was kept", 1, projects.listProjectEquipment("project").getOrThrow().single().unissued)
        serve(allocation(5, 4))
        assertEquals("The server already counts it", 1, projects.listProjectEquipment("project").getOrThrow().single().unissued)
        disconnect(); queued("checkin", 9, clock + 20)
        assertEquals(0, projects.listProjectEquipment("project").getOrThrow().single().outstanding)
    }
    @Test fun returnFindsItsProjectAndDeviceWithoutConnection() = runTest {
        coEvery { api.listProjects(any(), any(), any(), any()) } returns Response.success(ApiResponse(listOf(Project("project", "Gala", "active", null)), null, meta = PageMeta(1, 100, 1)))
        serve(allocation(2, 2)); projects.listProjects(); projects.listProjectEquipment("project"); disconnect()
        assertEquals("eq", projects.keptEquipment(" BAR ", rfid = false).single().id)
        assertEquals("eq", projects.keptEquipment("e200", rfid = true).single().id)
        assertTrue(projects.keptEquipment("OTHER", rfid = false).isEmpty())
        assertEquals("Gala", projects.findOutstandingProject("eq").getOrThrow()?.name)
        assertEquals("Unknown is not the same as returned", "offline", projects.findOutstandingProject("other").exceptionOrNull()?.message)
        assertEquals("eq", Result.failure<Equipment>(offline).orKept(projects, "BAR", false).getOrThrow().id)
        val refused = Result.failure<Equipment>(IdentifierNotFound())
        assertSame(refused.exceptionOrNull(), refused.orKept(projects, "BAR", false).exceptionOrNull())
    }
    @Test fun openReturnsAreKnownWithoutConnectionEvenIfNeverListed() = runTest {
        fun list() = coEvery { api.listProjects(any(), any(), any(), any()) } returns Response.success(ApiResponse(listOf(Project("project", "Gala", "active", null)), null, meta = PageMeta(1, 100, 1)))
        list(); serve(allocation(2, 0)); projects.listProjects(); projects.listProjectEquipment("project"); disconnect()
        assertEquals("Nothing is out yet", "offline", projects.listCheckedOut().exceptionOrNull()?.message)
        queued("checkout", 2, clock + 10)
        assertEquals(listOf("Gala"), projects.listCheckedOut().getOrThrow().map { it.name })
        assertEquals(1_000_000L, projects.returnsSavedAt())
        // A kept list of returns gives way to what this device has booked since.
        clock += 100; list(); serve(allocation(2, 2)); assertEquals(1, projects.listCheckedOut().getOrThrow().size); assertNull(projects.returnsSavedAt())
        projects.listProjectEquipment("project"); clock += 100; disconnect(); queued("checkin", 2, clock + 10)
        assertTrue(projects.listCheckedOut().getOrThrow().isEmpty())
    }
    @Test fun preparationLoadsOnlyListsThatAreMissingOrOld() = runTest {
        serve(allocation(1, 0)); val project = Project("project", "Gala", "active", null)
        assertEquals(setOf("eq"), projects.prepareOffline(listOf(project), 1000, clock))
        assertTrue(projects.prepareOffline(listOf(project), 1000, clock + 999).isEmpty())
        assertEquals(setOf("eq"), projects.prepareOffline(listOf(project), 1000, clock + 1000))
    }
    @Test fun nextProjectsAreThoseThatStartSoonOrAreRunning() {
        val today = LocalDate.of(2026, 12, 29)
        fun project(id: String, start: String?, end: String? = null) = Project(id, id, "active", null, null, start, end)
        val list = listOf(project("running", "2026-12-20", "2026-12-30"), project("later", "2027-01-02"), project("tomorrow", "2026-12-30T00:00:00Z"),
            project("today", "2026-12-29"), project("over", "2026-12-20", "2026-12-28"), project("undated", null))
        assertEquals(listOf("today", "tomorrow", "running"), list.nextForOffline(today).map { it.id })
        assertEquals(listOf("today"), list.nextForOffline(today, 1).map { it.id })
    }
    @Test fun keptStockIsReducedByOwnBookingsAndStaysConsistent() {
        val shelf = "11111111-1111-4111-8111-111111111111"
        val stock = LocationStock("eq", 3, 10, 7, 1, 2, 0, 3, 0, listOf(LocationBalance(shelf, 4, 1)), true, false, "good", "available", JsonArray())
        fun event(action: String, quantity: Int, place: String?, disposition: String = "") = BulkScanEvent("id", "d", "", action, "2026-12-29T10:00:00Z", "eq", "p",
            quantity = quantity, disposition = disposition, location_id = place, source_unassigned = place == null)
        val issued = stock.withBookings(listOf(event("checkout", 3, shelf), event("checkout", 9, null)))
        assertEquals(1L, issued.quantity(shelf, "available")); assertEquals(0L, issued.unassigned_available)
        val all = listOf(issued, issued.withBookings(listOf(event("checkin", 2, shelf, "serviceable"), event("checkin", 1, shelf, "damaged"))))
        all.forEach { assertEquals(it.quantity_total, it.quantity_available + it.quantity_blocked + it.quantity_outstanding)
            assertEquals(it.quantity_available, it.unassigned_available + it.locations.sumOf { row -> row.quantity_available }) }
        assertEquals("Damaged stock is not available again", 3L, all.last().quantity(shelf, "available"))
    }
    @Test fun additionalPieceRaisesTheManualQuantityAndKeepsItsPeriod() = runTest {
        serve(allocation(2, 1), allocation(4, 0, requirement = "need", id = "row2"))
        val request = projects.planAdditional("project", "eq").getOrThrow()
        assertEquals(3, request.quantity); assertEquals("2026-12-29T00:00:00Z", request.allocated_from)
        assertEquals(1, projects.planAdditional("project", "new").getOrThrow().quantity)
        coEvery { api.addEquipment("project", request) } returns Response.error(403, "{}".toResponseBody())
        assertTrue(projects.addAdditional("project", request).exceptionOrNull() is MayNotChangeProject)
        coEvery { api.addEquipment("project", request) } returns Response.success(ApiResponse(allocation(3, 1), null))
        assertTrue(projects.addAdditional("project", request).isSuccess)
    }
}
