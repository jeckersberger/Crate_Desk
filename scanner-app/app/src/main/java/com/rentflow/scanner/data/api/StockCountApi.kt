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

data class CountHeader(val tenant_id: String, val id: String, val status: String, val revision: Long,
    val location_ids: List<String?>, val scope_mode: String, val equipment_count: Int,
    val line_count: Int, val measured_line_count: Int, val created_by: String, val created_at: String,
    val completed_by: String?, val completed_at: String?, val notes: String)
data class CountLine(val equipment_id: String, val location_id: String?, val expected_stock_revision: Long,
    val expected_available: Long, val expected_blocked: Long, val measured_available: Long?,
    val measured_blocked: Long?, val recorded_by: String?, val recorded_at: String?, val notes: String) {
    val key: String get() = "${equipment_id}:${location_id ?: "unassigned"}"
}
data class CountEquipment(val equipment_id: String, val name: String, val barcode: String,
    val frozen_at: String, val baseline: LocationStock, val current_stock_revision: Long = baseline.stock_revision, val rfid: RfidSnapshot? = null)
@JsonAdapter(CountDetailAdapter::class)
data class CountDetail(val check: CountHeader, val equipment: List<CountEquipment>, val lines: List<CountLine>, val completion: CountReceipt?)
data class CountChange(val equipment_id: String, val before: LocationStock, val after: LocationStock)
@JsonAdapter(CountReceiptAdapter::class)
data class CountReceipt(val operation_id: String, val action: String, val count_id: String, val actor_id: String,
    val accepted_at: String, val reason: String, val check: CountHeader, val lines: List<CountLine>, val changes: List<CountChange>)
@JsonAdapter(CountCommandAdapter::class)
data class CountCommand(val operation_id: String, val action: String, val expected_revision: Long,
    val equipment_id: String? = null, val location_id: String? = null, val measured_available: Long? = null,
    val measured_blocked: Long? = null, val notes: String = "", val reason: String = "")
@JsonAdapter(CountCreateAdapter::class)
data class CountCreate(val operation_id: String, val location_ids: List<String?>, val notes: String = "", val equipment_ids: List<String>? = null)

/** The authority rejects inapplicable fields even when their values are null. */
class CountCommandAdapter : JsonSerializer<CountCommand>, JsonDeserializer<CountCommand> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CountCommand {
        val o = json.asJsonObject
        fun text(key: String): String? = o[key]?.let { if (it.isJsonNull) null else it.asString }
        fun number(key: String): Long? = o[key]?.let { if (it.isJsonNull) null else it.asBigDecimal.longValueExact() }
        return CountCommand(text("operation_id") ?: error(text(R.string.operation_missing)), text("action") ?: error(text(R.string.action_missing)),
            number("expected_revision") ?: error(text(R.string.version_missing)), text("equipment_id"), text("location_id"),
            number("measured_available"), number("measured_blocked"), text("notes") ?: "", text("reason") ?: "")
    }
    override fun serialize(c: CountCommand, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id); addProperty("action", c.action); addProperty("expected_revision", c.expected_revision)
        when (c.action) {
            "measure" -> {
                addProperty("equipment_id", c.equipment_id ?: error(text(R.string.item_missing)))
                add("location_id", c.location_id?.let(::JsonPrimitive) ?: JsonNull.INSTANCE)
                addProperty("measured_available", c.measured_available ?: error(text(R.string.count_missing)))
                addProperty("measured_blocked", c.measured_blocked ?: error(text(R.string.count_missing)))
                if (c.notes.isNotEmpty()) addProperty("notes", c.notes)
            }
            "include_equipment", "recount_equipment" -> {
                addProperty("equipment_id", c.equipment_id ?: error(text(R.string.item_missing)))
                if (c.reason.isNotEmpty()) addProperty("reason", c.reason)
            }
            "complete", "cancel" -> addProperty("reason", c.reason)
            else -> error(text(R.string.unknown_count_action))
        }
    }
}

private val plainCountGson = GsonBuilder().serializeNulls().create()
private fun JsonObject.fields(vararg names: String) { names.forEach { require(has(it)) { text(R.string.count_field_missing, it) } } }
private fun validateHeader(h: CountHeader) {
    requireUuid(h.id); requireUuid(h.tenant_id); requireUuid(h.created_by); Instant.parse(h.created_at)
    require(h.revision > 0 && h.status in listOf("in_progress", "completed", "cancelled"))
    require(h.location_ids.isNotEmpty() && h.location_ids.distinct().size == h.location_ids.size)
    h.location_ids.filterNotNull().forEach(::requireUuid)
    require(h.scope_mode in listOf("all", "subset") && h.equipment_count >= 0 && h.line_count >= 0 && h.measured_line_count in 0..h.line_count)
}
private fun checkedHeader(json: JsonElement): CountHeader {
    json.asJsonObject.fields("tenant_id", "id", "status", "revision", "location_ids", "scope_mode", "equipment_count", "line_count", "measured_line_count", "created_by", "created_at", "notes")
    listOf("revision", "equipment_count", "line_count", "measured_line_count").forEach { key ->
        val n = json.asJsonObject[key]; require(n.asJsonPrimitive.isNumber && n.asBigDecimal.longValueExact() >= 0)
    }
    return plainCountGson.fromJson(json, CountHeader::class.java).also(::validateHeader)
}
private fun checkedLines(json: JsonElement): List<CountLine> = json.asJsonArray.map { item ->
    val o = item.asJsonObject
    o.fields("equipment_id", "location_id", "expected_stock_revision", "expected_available", "expected_blocked", "measured_available", "measured_blocked", "recorded_by", "recorded_at", "notes")
    listOf("expected_stock_revision", "expected_available", "expected_blocked", "measured_available", "measured_blocked").forEach { key ->
        if (!o[key].isJsonNull) require(o[key].asJsonPrimitive.isNumber && o[key].asBigDecimal.longValueExact() >= 0)
    }
    plainCountGson.fromJson(item, CountLine::class.java).also {
        requireUuid(it.equipment_id); it.location_id?.let(::requireUuid)
        require((it.measured_available == null) == (it.measured_blocked == null))
        require(it.expected_available <= Int.MAX_VALUE && it.expected_blocked <= Int.MAX_VALUE)
        require(it.measured_available == null || it.measured_available in 0..Int.MAX_VALUE.toLong())
        require(it.measured_blocked == null || it.measured_blocked in 0..Int.MAX_VALUE.toLong())
    }
}.also { require(it.map(CountLine::key).distinct().size == it.size) }

class CountDetailAdapter : JsonDeserializer<CountDetail> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CountDetail {
        val o = json.asJsonObject; o.fields("check", "equipment", "lines", "completion")
        val h = checkedHeader(o["check"])
        val equipment = o["equipment"].asJsonArray.map { e ->
            e.asJsonObject.fields("equipment_id", "name", "barcode", "frozen_at", "baseline", "current_stock_revision")
            val revision = e.asJsonObject["current_stock_revision"]
            require(revision.asJsonPrimitive.isNumber && revision.asBigDecimal.longValueExact() >= 0)
            context.deserialize<CountEquipment>(e, CountEquipment::class.java).also {
                requireUuid(it.equipment_id); Instant.parse(it.frozen_at); require(it.baseline.equipment_id == it.equipment_id); require(it.rfid == null || it.rfid.equipment_id == it.equipment_id)
            }
        }
        val lines = checkedLines(o["lines"])
        require(equipment.size == h.equipment_count && equipment.map { it.equipment_id }.distinct().size == equipment.size)
        require(lines.size == h.line_count && lines.count { it.measured_available != null } == h.measured_line_count)
        require(lines.size == equipment.size * h.location_ids.size)
        require(lines.all { l -> l.location_id in h.location_ids && equipment.any { it.equipment_id == l.equipment_id } })
        lines.forEach { line ->
            val baseline = equipment.single { it.equipment_id == line.equipment_id }.baseline
            require(line.expected_stock_revision == baseline.stock_revision)
            require(line.expected_available == baseline.quantity(line.location_id, "available") && line.expected_blocked == baseline.quantity(line.location_id, "blocked"))
        }
        return CountDetail(h, equipment, lines, if (o["completion"].isJsonNull) null else context.deserialize(o["completion"], CountReceipt::class.java))
    }
}
class CountReceiptAdapter : JsonDeserializer<CountReceipt> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CountReceipt {
        val o = json.asJsonObject; o.fields("operation_id", "action", "count_id", "actor_id", "accepted_at", "reason", "check", "lines", "changes")
        return CountReceipt(o["operation_id"].asString.also(::requireUuid), o["action"].asString,
            o["count_id"].asString.also(::requireUuid), o["actor_id"].asString.also(::requireUuid),
            o["accepted_at"].asString.also { Instant.parse(it) }, o["reason"].asString, checkedHeader(o["check"]),
            checkedLines(o["lines"]), o["changes"].asJsonArray.map { context.deserialize(it, CountChange::class.java) })
    }
}
fun CountReceipt.validate(command: CountCommand, count: CountDetail, owner: QueueOwner) {
    require(operation_id == command.operation_id && action == command.action && count_id == count.check.id)
    require(actor_id == owner.userId && check.tenant_id == owner.tenantId && check.id == count_id)
    require(check.revision == command.expected_revision + 1 && check.location_ids == count.check.location_ids && reason == command.reason)
    if (command.action == "measure") {
        require(check.status == "in_progress" && changes.isEmpty() && lines.size == 1)
        require(check.equipment_count == count.check.equipment_count && check.line_count == count.check.line_count && check.scope_mode == count.check.scope_mode)
        val line = lines.single(); val prior = count.lines.single { it.equipment_id == command.equipment_id && it.location_id == command.location_id }
        require(check.measured_line_count == count.check.measured_line_count + if (prior.measured_available == null) 1 else 0)
        require(line == prior.copy(measured_available = command.measured_available, measured_blocked = command.measured_blocked,
            recorded_by = actor_id, recorded_at = line.recorded_at, notes = command.notes))
        Instant.parse(line.recorded_at)
    } else when (command.action) {
        "include_equipment", "recount_equipment" -> {
            require(check.status == "in_progress" && changes.isEmpty())
            require(lines.size == check.location_ids.size && lines.all { it.equipment_id == command.equipment_id && it.measured_available == null && it.measured_blocked == null && it.recorded_by == null && it.recorded_at == null })
            require(lines.map { it.location_id }.toSet() == check.location_ids.toSet())
        }
        "cancel" -> require(check.status == "cancelled" && changes.isEmpty())
        "complete" -> validateCountCompletion(count)
        else -> error(text(R.string.unknown_count_action))
    }
}
interface StockCountApi {
    @POST("api/v1/stock-counts/operations/{id}/resolve") suspend fun resolveOperation(@Path("id") id: String, @Body request: CountResolveRequest,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CountResolution>>
    @POST("api/v1/stock-counts") suspend fun create(@Body command: CountCreate,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CountReceipt>>
    @GET("api/v1/stock-counts") suspend fun list(@Query("page") page: Int, @Query("per_page") perPage: Int = 100,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<CountHeader>>>
    @GET("api/v1/stock-counts/{id}") suspend fun detail(@Path("id") id: String,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CountDetail>>
    @POST("api/v1/stock-counts/{id}/commands") suspend fun command(@Path("id") id: String, @Body command: CountCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CountReceipt>>
}
