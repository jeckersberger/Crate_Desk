package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import retrofit2.http.*
import java.lang.reflect.Type
import java.time.Instant
import java.util.UUID

@JsonAdapter(StockLocationAdapter::class)
data class StockLocation(val id: String, val tenant_id: String, val code: String,
    val barcode: String?, val is_active: Boolean, val zone_id: String? = null, val rack_id: String? = null)
data class LocationBalance(val location_id: String, val quantity_available: Long, val quantity_blocked: Long)
@JsonAdapter(LocationStockAdapter::class)
data class LocationStock(val equipment_id: String, val stock_revision: Long,
    val quantity_total: Long, val quantity_available: Long, val quantity_blocked: Long,
    val quantity_outstanding: Long, val prepared_remaining: Long,
    val unassigned_available: Long, val unassigned_blocked: Long, val locations: List<LocationBalance>,
    val is_active: Boolean, val reconciliation_required: Boolean, val condition: String,
    val status: String, val conflicts: JsonArray, val quantity_in_transit: Long = 0) {
    fun quantity(location: String?, stockClass: String): Long = if (location == null) {
        if (stockClass == "available") unassigned_available else unassigned_blocked
    } else locations.find { it.location_id == location }?.let {
        if (stockClass == "available") it.quantity_available else it.quantity_blocked
    } ?: 0L
}

private fun JsonObject.required(name: String): JsonElement = get(name) ?: error(text(R.string.server_field_missing, name))
private fun JsonObject.number(name: String): Long = required(name).let {
    require(it.isJsonPrimitive && it.asJsonPrimitive.isNumber)
    it.asBigDecimal.longValueExact().also { n -> require(n >= 0 && n < Long.MAX_VALUE) }
}
private fun JsonObject.flag(name: String): Boolean = required(name).let {
    require(it.isJsonPrimitive && it.asJsonPrimitive.isBoolean); it.asBoolean
}
private fun JsonObject.text(name: String): String = required(name).let {
    require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString
}
private fun JsonObject.location(name: String): String? = required(name).let {
    if (it.isJsonNull) null else text(name).also(::requireUuid)
}
fun requireUuid(value: String) {
    require(UUID.fromString(value).toString() == value.lowercase() && value != "00000000-0000-0000-0000-000000000000")
}

class StockLocationAdapter : JsonDeserializer<StockLocation> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): StockLocation {
        val o = json.asJsonObject
        fun optionalId(key: String): String? = if (o.has(key)) o.location(key) else null
        return StockLocation(o.text("id").also(::requireUuid), o.text("tenant_id").also(::requireUuid),
            o.text("code").also { require(it.isNotBlank()) }, o["barcode"]?.let { if (it.isJsonNull) null else it.asString },
            o.flag("is_active"), optionalId("zone_id"), optionalId("rack_id"))
    }
}

class LocationStockAdapter : JsonDeserializer<LocationStock> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): LocationStock {
        val o = json.asJsonObject
        val balances = o.required("locations").asJsonArray.map { row -> row.asJsonObject.let {
            LocationBalance(it.text("location_id").also(::requireUuid), it.number("quantity_available"), it.number("quantity_blocked"))
        } }
        require(balances.map { it.location_id }.distinct().size == balances.size)
        val stock = LocationStock(o.text("equipment_id").also(::requireUuid), o.number("stock_revision"),
            o.number("quantity_total"), o.number("quantity_available"), o.number("quantity_blocked"),
            o.number("quantity_outstanding"), o.number("prepared_remaining"), o.number("unassigned_available"),
            o.number("unassigned_blocked"), balances, o.flag("is_active"), o.flag("reconciliation_required"),
            o.text("condition"), o.text("status"), o.required("conflicts").asJsonArray,
            if (o.has("quantity_in_transit")) o.number("quantity_in_transit") else 0)
        require(stock.quantity_total == Math.addExact(Math.addExact(Math.addExact(stock.quantity_available, stock.quantity_blocked), stock.quantity_outstanding), stock.quantity_in_transit))
        require(stock.quantity_available == balances.fold(stock.unassigned_available) { sum, b -> Math.addExact(sum, b.quantity_available) })
        require(stock.quantity_blocked == balances.fold(stock.unassigned_blocked) { sum, b -> Math.addExact(sum, b.quantity_blocked) })
        return stock
    }
}

@JsonAdapter(LocationCommandAdapter::class)
data class LocationCommand(val operation_id: String, val action: String = "move_stock",
    val expected_revision: Long, val from_location_id: String?, val to_location_id: String?,
    val stock_class: String, val quantity: Long, val reason: String)

/** Nullable selectors are mandatory JSON fields, including in Retrofit's default Gson. */
class LocationCommandAdapter : JsonSerializer<LocationCommand> {
    override fun serialize(c: LocationCommand, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id); addProperty("action", c.action)
        addProperty("expected_revision", c.expected_revision); addProperty("stock_class", c.stock_class)
        addProperty("quantity", c.quantity); addProperty("reason", c.reason)
        add("from_location_id", c.from_location_id?.let(::JsonPrimitive) ?: JsonNull.INSTANCE)
        add("to_location_id", c.to_location_id?.let(::JsonPrimitive) ?: JsonNull.INSTANCE)
    }
}

@JsonAdapter(LocationReceiptAdapter::class)
data class LocationReceipt(val operation_id: String, val action: String, val equipment_id: String,
    val actor_id: String, val accepted_at: String, val reason: String, val stock_class: String,
    val quantity: Long, val from_location_id: String?, val to_location_id: String?,
    val before: LocationStock, val after: LocationStock)

class LocationReceiptAdapter : JsonDeserializer<LocationReceipt> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): LocationReceipt {
        val o = json.asJsonObject
        return LocationReceipt(o.text("operation_id").also(::requireUuid), o.text("action"),
            o.text("equipment_id").also(::requireUuid), o.text("actor_id").also(::requireUuid),
            o.text("accepted_at").also { Instant.parse(it) }, o.text("reason"), o.text("stock_class"),
            o.number("quantity"), o.location("from_location_id"), o.location("to_location_id"),
            context.deserialize(o.required("before"), LocationStock::class.java),
            context.deserialize(o.required("after"), LocationStock::class.java))
    }
}

fun LocationStock.samePhysical(other: LocationStock): Boolean = copy(prepared_remaining = other.prepared_remaining, conflicts = other.conflicts) == other

fun LocationReceipt.validate(command: LocationCommand, selected: LocationStock, owner: QueueOwner) {
    require(operation_id == command.operation_id && action == "move_stock" && reason == command.reason)
    require(equipment_id == selected.equipment_id && actor_id == owner.userId && before.samePhysical(selected))
    require(stock_class == command.stock_class && quantity == command.quantity && quantity > 0)
    require(from_location_id == command.from_location_id && to_location_id == command.to_location_id && from_location_id != to_location_id)
    require(before.stock_revision == command.expected_revision && after.stock_revision == command.expected_revision + 1)
    require(after.equipment_id == selected.equipment_id && !after.reconciliation_required)
    require(after.copy(stock_revision = before.stock_revision, locations = before.locations,
        unassigned_available = before.unassigned_available, unassigned_blocked = before.unassigned_blocked).samePhysical(before))
    val ids = (before.locations.map { it.location_id } + after.locations.map { it.location_id } + listOf(null)).toSet()
    for (id in ids) for (kind in listOf("available", "blocked")) {
        val delta = if (kind != stock_class) 0 else when (id) { from_location_id -> -quantity; to_location_id -> quantity; else -> 0 }
        require(after.quantity(id, kind) == Math.addExact(before.quantity(id, kind), delta)) { text(R.string.stock_change_does_not_match_move) }
    }
    requireUuid(operation_id); Instant.parse(accepted_at)
}

interface LocationStockApi {
    @GET("api/v1/locations")
    suspend fun locations(@Query("page") page: Int, @Query("per_page") perPage: Int = 100,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<StockLocation>>>
    @GET("api/v1/equipment/{id}/stock")
    suspend fun stock(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<LocationStock>>
    @POST("api/v1/equipment/{id}/location-commands")
    suspend fun move(@Path("id") id: String, @Body command: LocationCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<LocationReceipt>>
}
