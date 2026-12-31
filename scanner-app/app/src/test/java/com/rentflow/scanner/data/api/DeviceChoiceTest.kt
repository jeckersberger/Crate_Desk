package com.rentflow.scanner.data.api

import android.content.Context
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.*
import io.mockk.*
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.*
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

/** A device on loan keeps the codes of its owner, which an own device may carry as well. */
@OptIn(ExperimentalCoroutinesApi::class)
class DeviceChoiceTest {
    private val api = mockk<ScannerApi>()
    private val rfid = mockk<RfidApi>()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner("tenant", "user"))
    private val account = mockk<TokenManager> { every { currentOwner() } returns owner.account }
    private val scanner = ScannerRepository(api, mockk(), mockk(), account, mockk<Context>(), mockk(relaxed = true))
    private val own = UUID.randomUUID().toString()
    private val lent = UUID.randomUUID().toString()
    private val loan = EquipmentLoanDto("Licht & Ton Meier", "2026-09-28T08:00:00Z", "2026-09-30T08:00:00Z", "LAMPE-1", "E200")
    private val refused = """{"data":null,"error":{"code":"SCAN_AMBIGUOUS","message":"Bitte auswählen.","details":{"candidates":[
        {"id":"$own","name":"LED Bar","origin":"Eigenes Gerät","loan":false},
        {"id":"$lent","name":"LED Bar","origin":"Leihgerät von Licht & Ton Meier","loan":true}]}}}"""

    init {
        coEvery { api.resolveBarcode(any(), any(), any(), any()) } answers { Response.error(409, refused.toResponseBody()) }
        coEvery { api.equipment(own, any()) } returns Response.success(ApiResponse(EquipmentDto(own, "LAMPE-1", "LED Bar"), null))
        coEvery { api.equipment(lent, any()) } returns Response.success(ApiResponse(EquipmentDto(lent, "", "LED Bar", loan = loan), null))
        coEvery { rfid.resolve(any(), any(), any(), any()) } answers { Response.error(409, refused.toResponseBody()) }
        coEvery { rfid.device(lent, any(), any()) } returns Response.success(ApiResponse(EquipmentDto(lent, "", "LED Bar", loan = loan), null))
    }
    private fun device(id: String, barcode: String = "", loan: DeviceLoan? = null) = Equipment(id, barcode, "LED Bar", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = null, imageUrl = null, loan = loan)
    private val ownDevice = device(own, "LAMPE-1")
    private val lentDevice = device(lent, loan = DeviceLoan("Meier", barcode = "LAMPE-1", rfidTag = "E200"))

    @Test fun thePersonDecidesAndTheChosenDeviceIsLoaded() = runTest {
        val answer = async { scanner.resolveBarcode("LAMPE-1") }; runCurrent()
        val question = DeviceQuestions.open.value!!
        assertEquals(listOf("Eigenes Gerät", "Leihgerät von Licht & Ton Meier"), question.candidates.map { it.origin })
        question.choose(question.candidates[1])
        val chosen = answer.await().getOrThrow()
        assertEquals(lent, chosen.id); assertEquals("LAMPE-1", chosen.label)
        assertEquals("LED Bar (Leihgerät von Licht & Ton Meier)", chosen.title)
        assertNull(DeviceQuestions.open.value)
    }
    @Test fun withoutAnAnswerNothingIsBooked() = runTest {
        val answer = async { scanner.resolveBarcode("LAMPE-1") }; runCurrent()
        DeviceQuestions.open.value!!.cancel()
        assertTrue(answer.await().exceptionOrNull() is NoDeviceChosen); assertNull(DeviceQuestions.open.value)
        coVerify(exactly = 0) { api.equipment(any(), any()) }
    }
    @Test fun theProjectAnswersTheQuestionIfItNeedsOnlyOneOfThem() = runTest {
        assertEquals(lent, scanner.resolveBarcode("LAMPE-1", ScanWork("project", setOf(lent, "another"))).getOrThrow().id)
        coVerify { api.resolveBarcode("LAMPE-1", any(), "barcode", "project") }
        assertNull(DeviceQuestions.open.value)
    }
    @Test fun bulkReadingNeverAsksAboutForeignTags() = runTest {
        assertTrue(scanner.resolveRfid("E200", ScanWork("project", setOf("another"), bulk = true)).exceptionOrNull() is NoDeviceChosen)
        assertNull(DeviceQuestions.open.value)
    }
    @Test fun aRepeatedReadSharesTheOpenQuestion() = runTest {
        val first = async { scanner.resolveBarcode("LAMPE-1") }; val second = async { scanner.resolveBarcode("LAMPE-1") }; runCurrent()
        DeviceQuestions.open.value!!.let { it.choose(it.candidates[0]) }; runCurrent()
        assertNull(DeviceQuestions.open.value)
        assertEquals(listOf(own, own), listOf(first.await().getOrThrow().id, second.await().getOrThrow().id))
    }
    @Test fun otherConflictsStayErrors() = runTest {
        coEvery { api.resolveBarcode(any(), any(), any(), any()) } returns Response.error(409, """{"error":{"code":"CONFLICT","message":"x"}}""".toResponseBody())
        assertTrue(scanner.resolveBarcode("LAMPE-1").isFailure); assertNull(DeviceQuestions.open.value)
        coEvery { rfid.resolve(any(), any(), any(), any()) } returns Response.error(409, """{"error":{"code":"CONFLICT","message":"Belegt"}}""".toResponseBody())
        val refusal = rfid.resolveDevice("X", "barcode", owner)
        assertEquals(409, refusal.code()); assertTrue(refusal.errorBody()!!.string().contains("Belegt"))
    }
    @Test fun offlineAsksWithTheKeptListsAndPrefersTheOwnProject() = runTest {
        val projects = mockk<ProjectRepository>()
        val offline = Result.failure<Equipment>(IOException("offline"))
        coEvery { projects.keptEquipment("LAMPE-1", false, null) } returns listOf(ownDevice, lentDevice)
        coEvery { projects.keptEquipment("LAMPE-1", false, "project") } returns listOf(lentDevice)
        assertEquals(lent, offline.orKept(projects, "LAMPE-1", false, ScanWork("project")).getOrThrow().id)
        val answer = async { offline.orKept(projects, "LAMPE-1", false) }; runCurrent()
        DeviceQuestions.open.value!!.let { assertEquals("Leihgerät von Meier", it.candidates[1].origin); it.choose(it.candidates[0]) }
        assertEquals(own, answer.await().getOrThrow().id)
    }
    @Test fun aSecondDeviceWithTheSameCodeIsNotTakenForARepeatedScan() {
        val known = listOf(ownDevice, lentDevice)
        assertFalse(alreadyRead("LAMPE-1", false, listOf(ownDevice), known))
        assertTrue(alreadyRead("LAMPE-1", false, known, known))
        assertTrue(alreadyRead("LAMPE-1", false, listOf(ownDevice), listOf(ownDevice)))
        assertFalse(alreadyRead("LAMPE-1", false, emptyList(), known))
        assertTrue(lentDevice.hasCode("E200", true)); assertFalse(ownDevice.hasCode("", false)); assertFalse(lentDevice.hasCode("", false))
    }
    @Test fun aBorrowedDeviceKeepsItsTagAndIsNotOfferedForTagging() = runTest {
        val settings = mockk<SettingsDataStore>(); val journal = mockk<RfidJournal>()
        every { settings.serverUrl } returns flowOf(owner.server); every { journal.read() } returns null
        val repository = RfidRepository(rfid, account, settings, journal)
        coEvery { rfid.resolve("E200", "rfid", any(), any()) } returns Response.success(ApiResponse(EquipmentDto(lent, "", "LED Bar", loan = loan), null))
        val found = repository.resolve("E200", "rfid")
        assertEquals("Licht & Ton Meier", found.loan!!.partner)
        assertTrue(runCatching { repository.select(found) }.exceptionOrNull()!!.message!!.contains("Licht & Ton Meier"))
        coVerify(exactly = 0) { rfid.snapshot(any(), any(), any()) }
    }
    @Test fun theServerNamesTheLoanInItsAnswers() {
        val type = object : TypeToken<ApiResponse<ResolvedEquipment>>() {}.type
        val answer: ApiResponse<ResolvedEquipment> = Gson().fromJson("""{"data":{"found":true,"equipment":{"id":"$lent","name":"LED Bar","barcode":"",
            "loan":{"id":"$own","partner":"Meier","from":"2026-09-28T08:00:00Z","until":"2026-09-30T08:00:00Z","barcode":"LAMPE-1","rfid_tag":"E200","serial_number":"S1"}}}}""", type)
        val equipment = answer.data!!.equipment!!
        assertTrue(equipment.hasCode("LAMPE-1", false)); assertTrue(equipment.hasCode("E200", true)); assertEquals("LED Bar (Leihgerät von Meier)", equipment.title)
    }
}
