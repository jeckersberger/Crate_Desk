package com.rentflow.scanner.ui.checkout

import com.rentflow.scanner.domain.model.Equipment

enum class PackingSort { LOCATION, NAME }

data class ShelfStock(val locationId: String, val available: Long)

data class PackingRow(val equipment: Equipment, val planned: Int, val issued: Int, val scanned: Int,
    /** Code of the location to walk to; null if none is known. */
    val shelf: String?,
    val otherShelves: List<String>) {
    val open: Int get() = (planned - issued - scanned).coerceAtLeast(0)
}

/** [shelf] is null for articles without a location and for the list by name. */
data class PackingGroup(val shelf: String?, val rows: List<PackingRow>)

internal fun CheckOutUiState.packingRows(): List<PackingRow> = (expectedItems + issuedItems).map { item ->
    val id = item.equipment.id
    val stocked = shelves[id].orEmpty().filter { it.locationId in locationNames }
    val home = item.equipment.location
    val place = stocked.find { it.locationId == home }?.locationId
        ?: stocked.maxByOrNull { it.available }?.locationId ?: home
    PackingRow(item.equipment, item.quantity, item.checkedOut,
        if (scannedItems.any { it.id == id }) quantities[id] ?: 1 else 0,
        locationNames[place],
        stocked.filter { it.locationId != place }.mapNotNull { locationNames[it.locationId] }.sortedWith(ShelfOrder))
}

/** One walk through the warehouse: locations in the order of their codes, articles without one at the end. */
internal fun List<PackingRow>.grouped(sort: PackingSort, onlyOpen: Boolean): List<PackingGroup> {
    val rows = filter { !onlyOpen || it.open > 0 }.sortedWith(compareBy(ShelfOrder) { it.equipment.name })
    if (rows.isEmpty()) return emptyList()
    if (sort == PackingSort.NAME) return listOf(PackingGroup(null, rows))
    return rows.groupBy { it.shelf }.map { (shelf, items) -> PackingGroup(shelf, items) }
        .sortedWith(compareBy<PackingGroup> { it.shelf == null }.thenBy(ShelfOrder) { it.shelf.orEmpty() })
}

/** Compares numbers by value, so that shelf A-2 comes before A-10. */
internal object ShelfOrder : Comparator<String> {
    private val part = Regex("\\d+|\\D+")
    override fun compare(a: String, b: String): Int {
        val left = part.findAll(a.trim().lowercase()).map { it.value }.toList()
        val right = part.findAll(b.trim().lowercase()).map { it.value }.toList()
        left.zip(right).forEach { (x, y) ->
            val result = if (x[0].isDigit() && y[0].isDigit()) x.toBigInteger().compareTo(y.toBigInteger()) else x.compareTo(y)
            if (result != 0) return result
        }
        return if (left.size != right.size) left.size.compareTo(right.size) else a.compareTo(b)
    }
}
