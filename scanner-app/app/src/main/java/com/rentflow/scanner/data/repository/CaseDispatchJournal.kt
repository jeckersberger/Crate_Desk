package com.rentflow.scanner.data.repository

import android.content.Context
import com.google.gson.GsonBuilder
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import javax.inject.Inject
import javax.inject.Singleton

data class CaseLineInput(val quantity: String = "", val allocation: String? = null, val source: String? = null, val sourceChosen: Boolean = false)
data class CaseReturnInput(val quantity: String = "", val disposition: String = "serviceable", val destination: String? = null, val destinationChosen: Boolean = false)
data class PendingCaseAction(val target: String?, val create: CaseDispatchCreate? = null, val command: CaseDispatchCommand? = null,
    val before: CaseDispatch? = null, val stocks: Map<String, LocationStock> = emptyMap(), val resolving: Boolean = false,
    val receipt: CaseDispatchReceipt? = null, val resolution: CaseResolution? = null) {
    val action get() = command?.action ?: "create"
    val operation get() = command?.operation_id ?: requireNotNull(create).operation_id
}
data class CaseGroupProof(val receipt: CaseDispatchReceipt, val events: List<com.google.gson.JsonObject>,
    val sessionId: String, @com.google.gson.annotations.JsonAdapter(BookingObjectAdapter::class) val protocol: com.google.gson.JsonObject? = null, val finalizeRequest: FinalizeBookingRequest? = null)
data class CaseWorkspace(val id: String, val owner: RfidOwner, val snapshot: FlightcaseSnapshot, val policy: CasePolicy,
    val project: Project? = null, val allocations: List<ProjectAllocationDto> = emptyList(), val selections: Map<String, LocationSelection> = emptyMap(),
    val lines: Map<String, CaseLineInput> = emptyMap(), val notes: String = "", val dispatch: CaseDispatch? = null,
    val measured: Map<String, String> = emptyMap(), val observations: List<FlightcaseSeen> = emptyList(),
    val returns: Map<String, CaseReturnInput> = emptyMap(), val containerReturned: Boolean = false,
    val acknowledgedWarnings: Set<String> = emptySet(), val pending: PendingCaseAction? = null,
    val pastActions: List<PendingCaseAction> = emptyList(), val receipts: List<CaseDispatchReceipt> = emptyList(), val groups: List<CaseGroupProof> = emptyList(), val error: String? = null)

@Singleton
class CaseDispatchJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("case_dispatch_workspaces", Context.MODE_PRIVATE)
    private val gson = GsonBuilder().serializeNulls().create()
    val changes = MutableStateFlow(0L)
    @Synchronized fun all(owner: RfidOwner): List<CaseWorkspace> = prefs.all.values.map { gson.fromJson(it as String, CaseWorkspace::class.java) }.filter { it.owner == owner }
    @Synchronized fun save(value: CaseWorkspace) {
        check(prefs.edit().putString(value.id, gson.toJson(value)).commit()) { text(R.string.flightcase_request_could_not_saved_on) }
        changes.value++
    }
}
