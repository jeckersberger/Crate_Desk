package com.rentflow.scanner.ui.inventory

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.EquipmentDto
import com.rentflow.scanner.data.api.StockLocation
import com.rentflow.scanner.data.repository.RfidOwner
import com.rentflow.scanner.i18n.text

data class CountArticlePage(val owner: RfidOwner, val items: List<EquipmentDto>, val page: Int, val total: Long)
data class CountStartSelection(val owner: RfidOwner, val catalog: List<StockLocation>,
    val subset: Boolean = false, val locations: Set<String?> = emptySet(), val notes: String = "",
    val selected: Map<String, EquipmentDto> = emptyMap(), val query: String = "", val result: CountArticlePage? = null,
    val loading: Boolean = false, val error: String? = null) {
    fun toggle(article: EquipmentDto): CountStartSelection {
        if (article.id in selected) return copy(selected = selected - article.id)
        require(selected.size < 500) { text(R.string.you_can_choose_no_more_than) }
        return copy(selected = selected + (article.id to article))
    }
    val limitError: String? get() = when {
        locations.isEmpty() -> text(R.string.choose_at_least_one_location)
        locations.size > 50 -> text(R.string.no_more_than_50_locations)
        subset && selected.isEmpty() -> text(R.string.choose_at_least_one_item_partial)
        subset && selected.size > 500 -> text(R.string.no_more_than_500_items)
        subset && selected.size * locations.size > 5000 -> text(R.string.no_more_than_5000_count_lines)
        else -> null
    }
}
