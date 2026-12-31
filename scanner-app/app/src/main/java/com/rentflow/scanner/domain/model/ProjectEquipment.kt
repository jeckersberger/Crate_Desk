package com.rentflow.scanner.domain.model

/** One physical equipment type, aggregated across independent project allocations. */
data class ProjectEquipment(
    val equipment: Equipment,
    val quantity: Int,
    val checkedOut: Int,
    val returned: Int,
    val returnedDamaged: Int,
    val outstanding: Int,
) {
    val unissued: Int get() = quantity - checkedOut
}
