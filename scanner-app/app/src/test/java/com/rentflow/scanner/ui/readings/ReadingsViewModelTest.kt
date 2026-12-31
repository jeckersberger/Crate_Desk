package com.rentflow.scanner.ui.readings

import com.rentflow.scanner.data.repository.*
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.*
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
class ReadingsViewModelTest {
    private val repository = mockk<ConditionRepository>()
    private val scope = ReadingScope.Return("project")
    private val hours = Meter("eq", "Aggregat", ReadingKind.HOURS, 100.0, null)
    private val km = Meter("van", "Bus", ReadingKind.KM, null, null)
    private lateinit var vm: ReadingsViewModel

    @Before fun setup() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        coEvery { repository.meters(scope) } returns listOf(hours, km)
        vm = ReadingsViewModel(repository); vm.open(scope)
    }
    @After fun cleanup() = Dispatchers.resetMain()
    private fun row(meter: Meter) = vm.state.value.rows.single { it.meter.key == meter.key }

    @Test fun repeatingAfterALostAnswerUsesTheSameOperation() = runTest {
        val operations = mutableListOf<String>()
        coEvery { repository.note(scope, hours, 120.0, false, capture(operations)) } throws IOException("offline") andThen 120.0
        vm.type(hours.key, "120"); vm.save()
        assertEquals("offline", row(hours).error); assertEquals("120", row(hours).input)
        vm.save()
        assertEquals(120.0, row(hours).meter.stored!!, 0.0); assertEquals("", row(hours).input)
        assertEquals(1, operations.toSet().size); assertEquals(2, operations.size)
        coVerify(exactly = 0) { repository.note(any(), km, any(), any(), any()) }
    }

    @Test fun aLowerValueNeedsConfirmationAndATypoIsNotSent() = runTest {
        coEvery { repository.note(scope, hours, 90.0, true, any()) } returns 90.0
        vm.type(hours.key, "90"); vm.type(km.key, "viel"); vm.save()
        assertNotNull(row(hours).error); assertNotNull(row(km).error)
        coVerify(exactly = 0) { repository.note(any(), any(), any(), any(), any()) }
        vm.confirmLower(hours.key, true); vm.save()
        assertEquals(90.0, row(hours).meter.stored!!, 0.0)
        assertNotNull(row(km).error)
    }
}
