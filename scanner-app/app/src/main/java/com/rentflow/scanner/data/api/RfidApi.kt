package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import retrofit2.http.*
import java.time.Instant
import java.util.UUID

data class RfidServer(val url: String)
@com.google.gson.annotations.JsonAdapter(RfidSnapshotAdapter::class)
data class RfidSnapshot(val equipment_id: String, val rfid_revision: Long, val rfid_tag: String?)
data class RfidCommand(val operation_id: String, val action: String, val expected_revision: Long,
    val reason: String, val rfid_tag: String? = null)
data class RfidReceipt(val operation_id: String, val action: String, val reason: String,
    val actor_id: String, val accepted_at: String, val before: RfidSnapshot, val after: RfidSnapshot)
class IdentifierNotFound : Exception(text(R.string.code_not_assigned))

class RfidSnapshotAdapter : com.google.gson.JsonDeserializer<RfidSnapshot> {
    override fun deserialize(json: com.google.gson.JsonElement, type: java.lang.reflect.Type,
        context: com.google.gson.JsonDeserializationContext): RfidSnapshot {
        val value = json.asJsonObject
        require(value.has("equipment_id") && value.has("rfid_revision") && value.has("rfid_tag"))
        val id = value["equipment_id"].asString
        UUID.fromString(id)
        val revision = value["rfid_revision"].asBigDecimal.longValueExact()
        require(revision >= 0 && revision < Long.MAX_VALUE)
        val tag = value["rfid_tag"].let { if (it.isJsonNull) null else it.asString }
        return RfidSnapshot(id, revision, tag)
    }
}

fun canonicalEpc(value: String): String {
    val epc = value.trim().uppercase(java.util.Locale.ROOT)
    require(epc.length in 2..128 && epc.length % 2 == 0 && epc.all { it in "0123456789ABCDEF" }) {
        text(R.string.epc_must_2_128_hexadecimal_characters)
    }
    return epc
}

fun RfidReceipt.validate(command: RfidCommand, snapshot: RfidSnapshot, owner: QueueOwner) {
    require(operation_id == command.operation_id && action == command.action && reason == command.reason)
    require(actor_id == owner.userId && before == snapshot && after.equipment_id == snapshot.equipment_id)
    require(after.rfid_revision == command.expected_revision + 1 && before.rfid_revision == command.expected_revision)
    require(after.rfid_tag == if (command.action == "bind") command.rfid_tag else null)
    UUID.fromString(operation_id); Instant.parse(accepted_at)
}

interface RfidApi {
    @GET("api/v1/equipment")
    suspend fun countEquipment(@Query("search") query: String?, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<CountCatalogResponse>
    @GET("api/v1/equipment/{id}/rfid")
    suspend fun snapshot(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<RfidSnapshot>>
    @POST("api/v1/equipment/{id}/rfid-commands")
    suspend fun command(@Path("id") id: String, @Body command: RfidCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<RfidReceipt>>
    @GET("api/v1/scan/resolve/{identifier}")
    suspend fun resolve(@Path("identifier") identifier: String, @Query("kind") kind: String,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<EquipmentDto>>
    @GET("api/v1/equipment/{id}")
    suspend fun device(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<EquipmentDto>>
    @GET("api/v1/equipment/")
    suspend fun equipment(@Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<EquipmentDto>>>
    @GET("api/v1/equipment/search")
    suspend fun search(@Query("q") query: String, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<EquipmentDto>>>
}
