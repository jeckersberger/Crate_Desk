package com.rentflow.scanner.ui.inventory

import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text

fun countStatusLabel(status: String): String = when (status) {
    "in_progress" -> text(R.string.in_progress)
    "completed" -> text(R.string.finished)
    "cancelled" -> text(R.string.cancelled)
    else -> text(R.string.unknown_state)
}

/** Blank is unmeasured; zero is an explicit physical observation. */
fun measuredQuantity(raw: String): Long? {
    val value = raw.trim()
    if (value.isEmpty()) return null
    require(value.all { it in '0'..'9' }) { text(R.string.quantity_must_whole_number_0_or) }
    return value.toLongOrNull()?.also { require(it <= Int.MAX_VALUE) } ?: error(text(R.string.quantity_too_large))
}

data class CountMeasurementDraft(val available: String = "", val blocked: String = "") {
    fun measured(): Pair<Long, Long> = Pair(
        measuredQuantity(available) ?: error(text(R.string.enter_available_quantity_even_if_it)),
        measuredQuantity(blocked) ?: error(text(R.string.enter_blocked_quantity_even_if_it)),
    )
}
