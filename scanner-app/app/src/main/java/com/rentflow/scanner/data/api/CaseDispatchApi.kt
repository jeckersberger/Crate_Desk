package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import retrofit2.http.*
import java.lang.reflect.Type

data class CasePolicyItem(val equipment_id: String, val requirement_level: String)
data class CasePolicy(val case_id: String, val tenant_id: String, val revision: Long, val case_type: String, val items: List<CasePolicyItem>)
data class CasePlanLine(val equipment_id: String, val allocation_id: String, val quantity: Long, val from_location_id: String?)
data class CaseDispatchCreate(val operation_id: String, val case_id: String, val project_id: String,
    val expected_case_revision: Long, val expected_policy_revision: Long, val lines: List<CasePlanLine>, val notes: String)
data class CaseDispatchLine(val equipment_id: String, val allocation_id: String, val quantity: Long, val from_location_id: String?,
    val checked_out: Long, val returned: Long, val returned_damaged: Long, val outstanding: Long) {
    fun plan() = CasePlanLine(equipment_id, allocation_id, quantity, from_location_id)
}
data class CaseDecision(val equipment_id: String, val requirement_level: String, val expected_quantity: Long,
    val actual_quantity: Long?, val bound_quantity: Long, val missing_quantity: Long, val severity: String, val code: String)
data class CaseCheckReport(val id: String, val dispatch_id: String, val dispatch_revision: Long, val actor_id: String,
    val accepted_at: String, val eligible: Boolean, val decisions: List<CaseDecision>, val warning_ids: List<String>,
    val measurements: List<FlightcaseMeasured>, val observations: List<FlightcaseObservation>, val sha256: String, val manifest_json: String)
@JsonAdapter(CaseDetailAdapter::class)
data class CaseDispatch(val id: String, val tenant_id: String, val case_id: String, val project_id: String, val actor_id: String,
    val revision: Long, val status: String, val container_returned: Boolean, val created_at: String, val updated_at: String,
    val notes: String, val snapshot: FlightcaseSnapshot, val policy: CasePolicy, val lines: List<CaseDispatchLine>, val check: CaseCheckReport?)
data class CaseReturn(val equipment_id: String, val quantity: Long, val disposition: String, val to_location_id: String?)
@JsonAdapter(CaseCommandAdapter::class)
data class CaseDispatchCommand(val operation_id: String, val action: String, val expected_revision: Long,
    val lines: List<CasePlanLine> = emptyList(), val notes: String = "", val measurements: List<FlightcaseMeasured> = emptyList(),
    val observations: List<FlightcaseObservation> = emptyList(), val check_id: String? = null, val check_sha256: String = "",
    val acknowledged_warning_ids: List<String> = emptyList(), val expected_stock_revisions: List<TransferRevision> = emptyList(),
    val returns: List<CaseReturn> = emptyList(), val container_returned: Boolean = false)
class CaseCommandAdapter : JsonSerializer<CaseDispatchCommand>, JsonDeserializer<CaseDispatchCommand> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CaseDispatchCommand {
        val o = json.asJsonObject
        fun <T> rows(key: String, klass: Class<T>): List<T> = o[key]?.asJsonArray?.map { context.deserialize<T>(it, klass) } ?: emptyList()
        return CaseDispatchCommand(o.caseText("operation_id"), o.caseText("action"), o.caseNumber("expected_revision"),
            rows("lines", CasePlanLine::class.java), o["notes"]?.asString ?: "", rows("measurements", FlightcaseMeasured::class.java),
            rows("observations", FlightcaseObservation::class.java), o["check_id"]?.takeUnless { it.isJsonNull }?.asString,
            o["check_sha256"]?.asString ?: "", o["acknowledged_warning_ids"]?.asJsonArray?.map { it.asString } ?: emptyList(),
            rows("expected_stock_revisions", TransferRevision::class.java), rows("returns", CaseReturn::class.java), o["container_returned"]?.asBoolean ?: false)
    }
    override fun serialize(c: CaseDispatchCommand, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id); addProperty("action", c.action); addProperty("expected_revision", c.expected_revision)
        when (c.action) {
            "replace" -> { add("lines", context.serialize(c.lines)); addProperty("notes", c.notes) }
            "prepare", "cancel" -> Unit
            "check" -> { add("measurements", context.serialize(c.measurements)); add("observations", context.serialize(c.observations)) }
            "checkout" -> { addProperty("check_id", requireNotNull(c.check_id)); addProperty("check_sha256", c.check_sha256)
                add("acknowledged_warning_ids", context.serialize(c.acknowledged_warning_ids)); add("expected_stock_revisions", context.serialize(c.expected_stock_revisions)) }
            "return" -> { add("returns", context.serialize(c.returns)); addProperty("container_returned", c.container_returned)
                add("expected_stock_revisions", context.serialize(c.expected_stock_revisions)) }
            else -> error(text(R.string.unknown_flightcase_action))
        }
    }
}
data class CaseMovement(val equipment_id: String, val quantity: Long, val disposition: String, val result: JsonObject,
    val before: LocationStock, val after: LocationStock)
data class CaseDispatchReceipt(val operation_id: String, val tenant_id: String, val actor_id: String, val action: String,
    val accepted_at: String, val dispatch: CaseDispatch?, val policy: CasePolicy?, val movements: List<CaseMovement>,
    val sha256: String, val manifest_json: String)
data class CaseResolve(val target_id: String?, val action: String, val command: JsonObject)
data class CaseResolution(val operation_id: String, val tenant_id: String, val actor_id: String, val target_id: String?,
    val action: String, val outcome: String, val resolved_at: String, val command: JsonObject, val receipt: CaseDispatchReceipt?)

data class CaseMovementAck(val receipt: CaseDispatchReceipt, val events: List<JsonObject>)
data class CaseMovementResolution(val resolution: CaseResolution, val events: List<JsonObject>)
interface CaseDispatchApi {
    @POST("api/v1/scanner/flightcase-dispatches/{id}/commands") suspend fun movement(@Path("id") id: String, @Body command: CaseDispatchCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseMovementAck>>
    @POST("api/v1/scanner/flightcase-dispatch-operations/{operation}/resolve") suspend fun movementResolve(@Path("operation") operation: String,
        @Body request: CaseResolve, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseMovementResolution>>
    @GET("api/v1/flightcases/{id}/policy") suspend fun policy(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CasePolicy>>
    @POST("api/v1/flightcase-dispatches/create-commands") suspend fun create(@Body command: CaseDispatchCreate,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseDispatchReceipt>>
    @GET("api/v1/flightcase-dispatches") suspend fun list(@Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Query("case_id") caseId: String? = null, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<CaseDispatch>>>
    @GET("api/v1/flightcase-dispatches/{id}") suspend fun detail(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseDispatch>>
    @POST("api/v1/flightcase-dispatches/{id}/commands") suspend fun command(@Path("id") id: String, @Body command: CaseDispatchCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseDispatchReceipt>>
    @GET("api/v1/flightcase-dispatches/{id}/history") suspend fun history(@Path("id") id: String, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<CaseDispatchReceipt>>>
    @POST("api/v1/flightcase-dispatches/operations/{operation}/resolve") suspend fun resolve(@Path("operation") operation: String,
        @Body request: CaseResolve, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<CaseResolution>>
    @GET("api/v1/projects") suspend fun projects(@Query("search") query: String, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<Project>>>
    @GET("api/v1/projects/{id}/equipment") suspend fun allocations(@Path("id") id: String,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<ProjectAllocationDto>>>
}
