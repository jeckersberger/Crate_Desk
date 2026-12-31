package com.rentflow.scanner.ui.checkout

import com.rentflow.scanner.domain.model.*
import org.junit.Assert.*
import org.junit.Test

class PackingListTest {
    private fun item(id: String, name: String, location: String? = null, planned: Int = 1, issued: Int = 0) = ProjectEquipment(
        Equipment(id, id, name, "", EquipmentStatus.AVAILABLE, location, null, rfidTag = null, imageUrl = null), planned, issued, 0, 0, issued)
    private val names = mapOf("a2" to "A-2", "a10" to "A-10", "b1" to "B-1")
    private val state = CheckOutUiState(
        expectedItems = listOf(item("cable", "Kabel"), item("lamp10", "Lampe 10", "a10"), item("lamp2", "lampe 2", "a10"), item("desk", "Pult", "b1"),
            item("mic", "Mikro", "a2", planned = 5, issued = 2)),
        issuedItems = listOf(item("amp", "Amp", "a2", planned = 2, issued = 2)), locationNames = names)

    @Test fun walkOrderFollowsShelfNumbersAndEndsWithoutLocation() {
        val groups = state.packingRows().grouped(PackingSort.LOCATION, onlyOpen = false)
        assertEquals(listOf("A-2", "A-10", "B-1", null), groups.map { it.shelf })
        assertEquals(listOf("lampe 2", "Lampe 10"), groups[1].rows.map { it.equipment.name })
        assertEquals(6, groups.sumOf { it.rows.size })
    }
    @Test fun onlyOpenHidesIssuedAndCompletelyScannedArticles() {
        val scanned = state.copy(scannedItems = listOf(state.expectedItems[3].equipment, state.expectedItems[4].equipment), quantities = mapOf("mic" to 2))
        val open = scanned.packingRows().grouped(PackingSort.LOCATION, onlyOpen = true).flatMap { it.rows }
        assertEquals(setOf("cable", "lamp10", "lamp2", "mic"), open.map { it.equipment.id }.toSet())
        open.single { it.equipment.id == "mic" }.let { assertEquals(listOf(1, 5, 2, 2), listOf(it.open, it.planned, it.issued, it.scanned)) }
        assertTrue(emptyList<PackingRow>().grouped(PackingSort.LOCATION, true).isEmpty())
    }
    @Test fun nameOrderIsOneList() {
        val groups = state.packingRows().grouped(PackingSort.NAME, onlyOpen = false)
        assertEquals(listOf("Amp", "Kabel", "lampe 2", "Lampe 10", "Mikro", "Pult"), groups.single().rows.map { it.equipment.name })
    }
    @Test fun shelfWithStockWinsOverAnEmptyHomeShelf() {
        val rows = state.copy(shelves = mapOf("desk" to listOf(ShelfStock("a10", 1), ShelfStock("a2", 3)),
            "mic" to listOf(ShelfStock("b1", 9), ShelfStock("a2", 1)), "cable" to listOf(ShelfStock("unknown", 4)))).packingRows().associateBy { it.equipment.id }
        assertEquals("A-2", rows.getValue("desk").shelf); assertEquals(listOf("A-10"), rows.getValue("desk").otherShelves)
        assertEquals("The own shelf is kept while it has stock", "A-2", rows.getValue("mic").shelf)
        assertEquals(listOf("B-1"), rows.getValue("mic").otherShelves)
        assertNull(rows.getValue("cable").shelf)
    }
    @Test fun reloadKeepsAdditionalDevicesTheServerDoesNotListYet() {
        val extra = item("extra", "Extra").equipment
        val next = state.withUnassigned(extra).withMaterial(listOf(item("desk", "Pult", "b1")), 42)
        assertEquals(setOf("desk", "extra"), next.expectedEquipmentIds); assertEquals(42L, next.listSavedAt)
        val again = state.withUnassigned(state.issuedItems.single().equipment)
        assertEquals(1, again.expectedItems.last().unissued); assertTrue(again.issuedItems.isEmpty())
    }
}
