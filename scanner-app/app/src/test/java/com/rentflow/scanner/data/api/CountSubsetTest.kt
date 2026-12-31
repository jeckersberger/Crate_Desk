package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class CountSubsetTest {
    private val gson = GsonBuilder().serializeNulls().create()
    private val api = mockk<StockCountApi>()
    private val rfid = mockk<RfidApi>()
    private val stock = mockk<LocationStockRepository>()
    private val journal = mockk<CountJournal>()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val selected = listOf(id(), id())
    private val time = "2026-09-28T12:00:00Z"
    private var pending: String? = null
    private var stored: CountWorkspace? = null
    private val repo = StockCountRepository(api, rfid, stock, journal)
    init {
        coEvery { stock.owner() } returns owner
        coEvery { stock.catalog() } returns emptyList()
        every { journal.start() } answers { pending?.let { gson.fromJson(it, PendingCountStart::class.java) } }
        every { journal.saveStart(any()) } answers { pending = gson.toJson(firstArg<PendingCountStart>()) }
        every { journal.clearStart() } answers { pending = null }
        every { journal.read() } answers { stored }
        every { journal.save(any()) } answers { stored = firstArg() }
        every { journal.saveResolution(any()) } just Runs
    }
    private fun id() = UUID.randomUUID().toString()
    private fun command() = CountCreate(id(), listOf(null), "Stichprobe", selected)
    private fun header(c: CountCreate) = CountHeader(owner.account.tenantId, createdCountId(owner.account.tenantId, c.operation_id), "in_progress", 1,
        c.location_ids, if (c.equipment_ids == null) "all" else "subset", 2, 2, 0, owner.account.userId, time, null, null, c.notes)
    private fun receipt(c: CountCreate) = CountReceipt(c.operation_id, "create", header(c).id, owner.account.userId, time, "", header(c), emptyList(), emptyList())
    private fun detail(c: CountCreate): CountDetail {
        val equipment = selected.map { eq -> CountEquipment(eq, "Artikel $eq", "", time,
            LocationStock(eq, 1, 1, 1, 0, 0, 0, 1, 0, emptyList(), true, false, "good", "available", JsonArray())) }
        return CountDetail(header(c), equipment, selected.map { CountLine(it, null, 1, 1, 0, null, null, null, null, "") }, null)
    }
    @Test fun allOmitsEquipmentKeySubsetPersistsExactArrayAndEmptyIsRejected() {
        val all = command().copy(equipment_ids = null)
        assertFalse(gson.toJsonTree(all).asJsonObject.has("equipment_ids"))
        assertEquals(all, gson.fromJson(gson.toJson(all), CountCreate::class.java))
        val subset = command(); assertEquals(selected, gson.fromJson(gson.toJson(subset), CountCreate::class.java).equipment_ids)
        assertTrue(runCatching { subset.copy(equipment_ids = emptyList()).validateScope() }.isFailure)
        assertTrue(runCatching { gson.fromJson(gson.toJsonTree(all).asJsonObject.apply { add("equipment_ids", JsonNull.INSTANCE) }, CountCreate::class.java) }.isFailure)
    }
    @Test fun explicitLimitsAndDuplicatesFailBeforePersistenceOrNetwork() = runTest {
        for (ids in listOf(emptyList(), listOf(selected[0], selected[0]), List(501) { id() })) {
            assertTrue(runCatching { repo.start(listOf(null), "", ids, owner) }.isFailure)
        }
        assertTrue(runCatching { command().copy(location_ids = List(51) { id() }).validateScope() }.isFailure)
        assertTrue(runCatching { command().copy(location_ids = List(11) { id() }, equipment_ids = List(500) { id() }).validateScope() }.isFailure)
        command().copy(location_ids = List(10) { id() }, equipment_ids = List(500) { id() }).validateScope()
        assertNull(pending); coVerify(exactly = 0) { api.create(any(), any(), any()) }
    }
    @Test fun lostResponseAndColdRestartKeepSubsetRequestAndOriginalOperation() = runTest {
        coEvery { api.create(any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { repo.start(listOf(null), "Stichprobe", selected, owner) }.isFailure)
        val frozen = journal.start()!!.command
        coEvery { api.create(any(), any(), any()) } returns Response.success(ApiResponse(receipt(frozen), null))
        coEvery { api.detail(any(), any(), any()) } returns Response.success(ApiResponse(detail(frozen), null))
        val restarted = StockCountRepository(api, rfid, stock, journal)
        val result = restarted.retryStart()
        assertEquals(selected.toSet(), result.detail.equipment.map { it.equipment_id }.toSet()); assertNull(pending)
        coVerify(exactly = 2) { api.create(frozen, owner.account, RfidServer(owner.server)) }
    }
    @Test fun acceptedResolverKeepsSubsetEchoAndDoesNotResendCreate() = runTest {
        coEvery { api.create(any(), any(), any()) } throws IOException("lost")
        runCatching { repo.start(listOf(null), "Stichprobe", selected, owner) }
        val frozen = journal.start()!!.command
        coEvery { api.resolveOperation(any(), any(), any(), any()) } coAnswers {
            val request = secondArg<CountResolveRequest>()
            assertEquals(gson.toJsonTree(frozen), request.command)
            Response.success(ApiResponse(CountResolution(frozen.operation_id, header(frozen).id, owner.account.userId, owner.account.tenantId,
                "create", "accepted", "a".repeat(64), time, request.command, receipt(frozen)), null))
        }
        coEvery { api.detail(any(), any(), any()) } returns Response.success(ApiResponse(detail(frozen), null))
        assertEquals("subset", repo.resolveStart()!!.detail.check.scope_mode)
        coVerify(exactly = 1) { api.create(any(), any(), any()) }
    }
    @Test fun receiptIdentityScopeAndHeaderCountsMustMatchOriginalRequest() {
        val c = command(); val r = receipt(c); r.validateCreate(c, owner.account)
        for (bad in listOf(r.copy(count_id = id()), r.copy(actor_id = id()), r.copy(check = r.check.copy(scope_mode = "all")), r.copy(check = r.check.copy(equipment_count = 1)))) {
            assertTrue(runCatching { bad.validateCreate(c, owner.account) }.isFailure)
        }
        assertTrue(runCatching { detail(c).copy(equipment = detail(c).equipment.drop(1)).validateCreated(c, r, owner.account) }.isFailure)
        val original = detail(c); val extra = id()
        val advanced = original.copy(check = original.check.copy(revision = 2, equipment_count = 3, line_count = 3),
            equipment = original.equipment + original.equipment[0].copy(equipment_id = extra, baseline = original.equipment[0].baseline.copy(equipment_id = extra)),
            lines = original.lines + original.lines[0].copy(equipment_id = extra))
        advanced.validateCreated(c, r, owner.account)
        assertTrue(runCatching { advanced.copy(equipment = advanced.equipment.filterNot { it.equipment_id == selected[0] }).validateCreated(c, r, owner.account) }.isFailure)
    }
    @Test fun paginatedCatalogUsesScopedCanonicalSearchAndValidatesMetadata() = runTest {
        val rows = List(50) { CountArticleDto(id(), owner.account.tenantId, "Artikel $it") }
        coEvery { rfid.countEquipment("Box", 1, 50, owner.account, RfidServer(owner.server)) } returns Response.success(CountCatalogResponse(rows, meta = PageMeta(1, 50, 51)))
        val first = repo.searchArticles(" Box ", 1, owner); assertEquals(51L, first.total); assertEquals(rows.map { it.id }, first.items.map { it.id })
        coEvery { rfid.countEquipment("Box", 2, 50, owner.account, RfidServer(owner.server)) } returns Response.success(CountCatalogResponse(listOf(CountArticleDto(id(), owner.account.tenantId, "Artikel")), meta = PageMeta(2, 50, 51)))
        assertEquals(1, repo.searchArticles("Box", 2, owner).items.size)
        coEvery { rfid.countEquipment(null, 1, 50, owner.account, RfidServer(owner.server)) } returns Response.success(CountCatalogResponse(emptyList(), meta = PageMeta(1, 50, null)))
        assertEquals(0L, repo.searchArticles("", 1, owner).total)
        coEvery { rfid.countEquipment("bad", 1, 50, owner.account, RfidServer(owner.server)) } returns Response.success(CountCatalogResponse(rows, meta = PageMeta(1, 20, 51)))
        assertTrue(runCatching { repo.searchArticles("bad", 1, owner) }.isFailure)
    }
    @Test fun scopeSwitchDuringPageResponseOrBeforeSubmitCannotLeakOrSendForeignSelection() = runTest {
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } coAnswers {
            coEvery { stock.owner() } returns owner.copy(server = "https://other.invalid")
            Response.success(CountCatalogResponse(emptyList(), meta = PageMeta(1, 50, 0)))
        }
        assertTrue(runCatching { repo.searchArticles("", 1, owner) }.isFailure)
        assertTrue(runCatching { repo.start(listOf(null), "", selected, owner) }.isFailure)
        assertNull(pending); coVerify(exactly = 0) { api.create(any(), any(), any()) }
    }
    @Test fun actualGoSubsetFixtureMatchesTypedCreateReceiptDetailAndResolver() {
        val path = System.getenv("COUNT_SUBSET_WIRE_FIXTURE")
        org.junit.Assume.assumeTrue("Optional actual Go subset fixture", !path.isNullOrBlank())
        val o = JsonParser.parseString(java.io.File(path!!).readText().removePrefix("\uFEFF")).asJsonObject
        val c = gson.fromJson(o["create_command"], CountCreate::class.java)
        val r = gson.fromJson(o["create_receipt"], CountReceipt::class.java)
        val account = QueueOwner(o["tenant_id"].asString, o["actor_id"].asString)
        r.validateCreate(c, account)
        gson.fromJson(o["detail"], CountDetail::class.java).validateCreated(c, r, account)
        val resolution = gson.fromJson(o["accepted_resolution"], CountResolution::class.java)
        resolution.validate(CountResolveRequest(null, o["create_command"].asJsonObject), account)
    }
    @Test fun realNullEmptyPageAcceptedButMissingDataWrongTenantAndNonemptyTotalsRejected() = runTest {
        fun wire(value: String) = gson.fromJson(value, CountCatalogResponse::class.java)
        for (total in listOf("", ",\"total\":0")) {
            val body = wire("""{"data":null,"meta":{"page":1,"per_page":50$total}}""")
            coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(body)
            assertTrue(repo.searchArticles("absent", 1, owner).items.isEmpty())
        }
        assertTrue(runCatching { wire("""{"meta":{"page":1,"per_page":50}}""") }.isFailure)
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(null, PageMeta(1, 50, 3)))
        assertTrue(runCatching { repo.searchArticles("", 1, owner) }.isFailure)
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(null, PageMeta(2, 50, null)))
        assertTrue(runCatching { repo.searchArticles("", 2, owner) }.isFailure)
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(listOf(CountArticleDto(id(), id(), "Fremder Artikel")), PageMeta(1, 50, 1)))
        assertTrue(runCatching { repo.searchArticles("", 1, owner) }.isFailure)
    }

}
