package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.lang.reflect.Type

class CountCreateAdapter : JsonSerializer<CountCreate>, JsonDeserializer<CountCreate> {
    override fun serialize(c: CountCreate, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id)
        add("location_ids", context.serialize(c.location_ids))
        if (c.equipment_ids != null) add("equipment_ids", context.serialize(c.equipment_ids))
        // Keep notes on the wire, including empty notes, for existing pending-operation identity.
        addProperty("notes", c.notes)
    }
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CountCreate {
        val o = json.asJsonObject
        require(!o.has("equipment_ids") || o["equipment_ids"].isJsonArray) { text(R.string.item_selection_not_list) }
        return CountCreate(o["operation_id"].asString, o["location_ids"].asJsonArray.map { if (it.isJsonNull) null else it.asString },
            o["notes"]?.asString ?: "", o["equipment_ids"]?.asJsonArray?.map { it.asString })
    }
}
fun CountCreate.validateScope() {
    requireUuid(operation_id)
    require(location_ids.size in 1..50 && location_ids.distinct().size == location_ids.size) { text(R.string.choose_1_50_different_storage_locations) }
    location_ids.filterNotNull().forEach(::requireUuid)
    equipment_ids?.let { ids ->
        require(ids.size in 1..500 && ids.distinct().size == ids.size) { text(R.string.partial_count_choose_1_500_different) }
        ids.forEach(::requireUuid)
        require(ids.size * location_ids.size <= 5000) { text(R.string.no_more_than_5000_count_lines) }
    }
}
fun CountReceipt.validateCreate(command: CountCreate, owner: QueueOwner) {
    command.validateScope()
    require(operation_id == command.operation_id && action == "create" && actor_id == owner.userId)
    require(count_id == createdCountId(owner.tenantId, command.operation_id) && check.id == count_id)
    require(check.tenant_id == owner.tenantId && check.created_by == owner.userId && check.revision == 1L)
    require(check.status == "in_progress" && check.notes == command.notes && changes.isEmpty())
    require(check.location_ids.toSet() == command.location_ids.toSet() && check.location_ids.size == command.location_ids.size)
    require(check.scope_mode == if (command.equipment_ids == null) "all" else "subset")
    require(lines.isEmpty()) { text(R.string.start_receipt_contains_unexpected_counts) }
    command.equipment_ids?.let { require(check.equipment_count == it.size) { text(R.string.confirmation_contains_different_item_selection) } }
    require(check.equipment_count in 0..500)
    require(check.line_count == check.equipment_count * command.location_ids.size && check.line_count <= 5000 && check.measured_line_count == 0)

}
fun CountDetail.validateCreated(command: CountCreate, receipt: CountReceipt, owner: QueueOwner) {
    receipt.validateCreate(command, owner)
    require(check.id == receipt.count_id && check.tenant_id == owner.tenantId && check.created_by == owner.userId)
    require(check.created_at == receipt.check.created_at && check.notes == command.notes && check.scope_mode == receipt.check.scope_mode)
    require(check.revision >= receipt.check.revision && check.location_ids.toSet() == command.location_ids.toSet())
    val original = command.equipment_ids?.toSet()
    val current = equipment.map { it.equipment_id }.toSet()
    require(original == null || current.containsAll(original)) { text(R.string.original_items_missing_in_count) }
    require(check.equipment_count >= receipt.check.equipment_count && check.equipment_count <= 500 && check.line_count <= 5000)
    require(check.equipment_count == equipment.size && current.size == equipment.size && check.line_count == lines.size)
    require(lines.size == equipment.size * command.location_ids.size && lines.map { it.key }.distinct().size == lines.size)
    require(lines.all { it.equipment_id in current && it.location_id in command.location_ids })
    if (check.revision == 1L) {
        require(check == receipt.check && (original == null || current == original))
        require(lines.all { it.measured_available == null && it.measured_blocked == null && it.recorded_at == null && it.recorded_by == null })
    }
}
