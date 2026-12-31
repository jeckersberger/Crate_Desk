package com.rentflow.scanner.ui.checkin

import com.rentflow.scanner.domain.model.*
import org.junit.Assert.assertEquals
import org.junit.Test

class FirstReturnedTest {
    private fun device(id: String) = Equipment(id, id, id, "", EquipmentStatus.CHECKED_OUT, null, null, rfidTag = null, imageUrl = null)
    private val rows = listOf(
        ProjectEquipment(device("desk"), 1, 1, 0, 0, 1),
        ProjectEquipment(device("lamp"), 1, 1, 0, 1, 0),
    )

    @Test fun theScanThatFoundTheProjectIsTheFirstReturnedDevice() {
        assertEquals(listOf("desk"), firstReturned(rows, device("desk")).map { it.equipment.id })
        assertEquals(1, firstReturned(rows, device("desk")).single().quantity)
    }

    @Test fun nothingIsCountedWithoutScanOrWhenTheDeviceIsAlreadyBack() {
        assertEquals(emptyList<CheckInItem>(), firstReturned(rows, null))
        assertEquals(emptyList<CheckInItem>(), firstReturned(rows, device("lamp")))
        assertEquals(emptyList<CheckInItem>(), firstReturned(rows, device("other")))
    }

    @Test fun theOpenListLeavesOutWhatIsBackOrJustScanned() {
        val state = CheckInUiState(expectedItems = rows + ProjectEquipment(device("cable"), 5, 5, 0, 1, 4), scannedItems = listOf(CheckInItem(device("cable"), quantity = 3)))
        assertEquals(listOf("desk" to 1, "cable" to 1), state.stillOpen())
        assertEquals(emptyList<Pair<String, Int>>(), state.copy(scannedItems = listOf(CheckInItem(device("desk")), CheckInItem(device("cable"), quantity = 4))).stillOpen())
    }
}
