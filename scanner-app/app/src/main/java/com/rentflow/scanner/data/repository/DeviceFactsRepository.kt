package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import retrofit2.Response
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton

data class DeviceProject(val name: String, val quantity: Int, val until: String?)
data class DueCheck(val name: String, val due: LocalDate)
/** Each part is null when it could not be loaded, which is something else than "nothing there". */
data class DeviceFacts(val projects: List<DeviceProject>? = null, val checks: List<DueCheck>? = null, val lastCheckFailed: Boolean = false)

/** What is worth knowing in front of the shelf besides the stock itself. */
@Singleton
class DeviceFactsRepository @Inject constructor(private val projects: ProjectApi, private val checks: DeviceChecksApi) {
    suspend fun load(equipmentId: String): DeviceFacts = coroutineScope {
        requireUuid(equipmentId)
        val out = async { part { projectsWith(equipmentId) } }
        val electrical = async { part { checks.electricalChecks(equipmentId).items() } }
        val planned = async { part { checks.schedules(equipmentId).items() } }
        val latest = electrical.await()?.firstOrNull()
        val schedules = planned.await()
        val due = if (electrical.await() == null || schedules == null) null else (
            listOfNotNull(day(latest?.next_check_date)?.let { DueCheck(text(R.string.device_electrical_check), it) }) +
                schedules.filter { it.is_active != false }.mapNotNull { plan -> day(plan.next_due_at)?.let { DueCheck(plan.name.orEmpty(), it) } }
            ).sortedBy { it.due }
        DeviceFacts(out.await(), due, latest?.result == "failed")
    }

    private suspend fun projectsWith(equipmentId: String): List<DeviceProject> =
        projects.listEquipmentAllocations(equipmentId).items().filter { (it.outstanding ?: 0) > 0 }
            .groupBy { it.project_id ?: error(text(R.string.incomplete_server_response)) }
            .map { (id, rows) ->
                val project = projects.getProject(id).let { if (it.isSuccessful) it.body()?.data else null } ?: error(text(R.string.incomplete_server_response))
                DeviceProject(project.name, rows.sumOf { it.outstanding ?: 0 }, project.end_date)
            }

    private fun <T> Response<ApiResponse<List<T>>>.items(): List<T> {
        check(isSuccessful) { text(R.string.server_request_failed, code()) }
        return body()?.data.orEmpty()
    }
    private fun day(value: String?): LocalDate? = value?.take(10)?.let { runCatching { LocalDate.parse(it) }.getOrNull() }
    private suspend fun <T> part(load: suspend () -> T): T? =
        try { load() } catch (e: CancellationException) { throw e } catch (_: Exception) { null }
}
