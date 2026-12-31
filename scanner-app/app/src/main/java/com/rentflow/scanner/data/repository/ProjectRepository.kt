package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.AddEquipmentRequest
import com.rentflow.scanner.data.api.ProjectApi
import com.rentflow.scanner.data.api.ProjectAllocationDto
import com.rentflow.scanner.data.api.authFailure
import com.rentflow.scanner.data.api.canonicalEpc
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.ProjectEquipment
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import com.rentflow.scanner.domain.model.Project
import java.io.IOException
import java.time.LocalDate
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class ProjectRepository @Inject constructor(
    private val projectApi: ProjectApi,
    private val offline: OfflineStore = NoOfflineStore,
) {
    /** When the kept lists shown without a connection were loaded; null while they come from the server. */
    fun projectsSavedAt(): Long? = offline.savedAt(PROJECTS)
    fun returnsSavedAt(): Long? = offline.savedAt(RETURNS) ?: derivedReturnsSavedAt
    @Volatile private var derivedReturnsSavedAt: Long? = null
    fun equipmentSavedAt(projectId: String): Long? = offline.savedAt(EQUIPMENT + projectId)

    suspend fun listProjects(search: String? = null): Result<List<Project>> {
        return runProjectRequest { loadAllProjects(search) }
    }

    suspend fun listActiveProjects(): Result<List<Project>> {
        return runProjectRequest {
            loadAllProjects().filter { it.status in ACTIVE_PROJECT_STATUSES }
                .sortedWith(compareBy<Project> { it.start_date ?: "" }.thenBy { it.name.lowercase() })
        }
    }

    /** Due today or overdue, the longest overdue first. */
    suspend fun listReturningToday(): Result<List<Project>> {
        return runProjectRequest {
            val today = LocalDate.now()
            projectsWithOutstandingAllocations().filter { project ->
                project.end_date?.take(10)?.let { runCatching { LocalDate.parse(it) }.getOrNull() }?.let { it <= today } == true
            }.sortedWith(compareBy<Project> { it.end_date?.take(10) }.thenBy { it.name.lowercase() })
        }
    }

    suspend fun listCheckedOut(): Result<List<Project>> {
        return runProjectRequest {
            projectsWithOutstandingAllocations().sortedWith(
                compareBy<Project> { it.end_date ?: "9999-12-31" }.thenBy { it.name.lowercase() },
            )
        }
    }

    suspend fun findOutstandingProject(equipmentId: String): Result<Project?> = runProjectRequest {
        try { askOutstandingProject(equipmentId) }
        catch (e: IOException) { keptOutstandingProject(equipmentId) ?: throw e }
    }

    /** Without a connection only kept packing lists can tell; "not found" there proves nothing. */
    private suspend fun keptOutstandingProject(equipmentId: String): Project? {
        val out = keptOutstanding(equipmentId).filterValues { it }.keys
        if (out.isEmpty()) return null
        val known = offline.stored<List<Project>>(PROJECTS, typeOf<List<Project>>())?.value.orEmpty().filter { it.id in out }
        require(known.size <= 1) { text(R.string.item_assigned_several_projects_choose_project) }
        return known.singleOrNull()
    }

    /** For every kept packing list whether something is still out, bookings of this device included. */
    private suspend fun keptOutstanding(equipmentId: String? = null): Map<String, Boolean> =
        offline.storedAll<List<ProjectEquipment>>(EQUIPMENT, typeOf<List<ProjectEquipment>>()).mapValues { (id, kept) ->
            kept.value.withBookings(offline.unsent(id, equipmentId, kept.savedAt)).any { (equipmentId == null || it.equipment.id == equipmentId) && it.outstanding > 0 }
        }

    private suspend fun askOutstandingProject(equipmentId: String): Project? {
        val response = projectApi.listEquipmentAllocations(equipmentId)
        val rows = response.body()?.data
        require(response.isSuccessful && rows != null) {
            text(R.string.project_assignment_could_not_loaded, response.code())
        }
        require(rows.map { it.id }.distinct().size == rows.size) { text(R.string.server_sent_project_assignment_twice) }
        rows.forEach { row -> validateAllocation(row, row.project_id, equipmentId) }
        val projectIds = rows.filter { it.status != "released" && requireNotNull(it.outstanding) > 0 }
            .map { requireNotNull(it.project_id) }.distinct()
        require(projectIds.size <= 1) {
            text(R.string.item_assigned_several_projects_choose_project)
        }
        return projectIds.singleOrNull()?.let { projectId ->
            val projectResponse = projectApi.getProject(projectId)
            val project = projectResponse.body()?.data
            require(projectResponse.isSuccessful && project != null && project.id == projectId) {
                text(R.string.project_open_return_could_not_loaded, projectResponse.code())
            }
            project
        }
    }

    private suspend fun loadAllProjects(search: String? = null): List<Project> =
        if (search != null) requestAllProjects(search)
        else offline.answer(PROJECTS, typeOf<List<Project>>()) { requestAllProjects(null) }

    private suspend fun requestAllProjects(search: String?): List<Project> {
        val projects = mutableListOf<Project>()
        var page = 1
        var expectedTotal: Long? = null
        do {
            val response = projectApi.listProjects(search, null, page, PROJECT_PAGE_SIZE)
            val body = response.body()
            require(response.isSuccessful && body?.data != null) {
                text(R.string.projects_could_not_loaded, response.code())
            }
            val rows = requireNotNull(body.data)
            val meta = body.meta
            // The backend omits "total" when it is zero, so an empty first page is a complete, empty list.
            val total = meta?.total ?: if (page == 1 && rows.isEmpty()) 0L else null
            require(meta != null && meta.page == page && meta.per_page == PROJECT_PAGE_SIZE && total != null) {
                text(R.string.incomplete_page_information_projects)
            }
            if (expectedTotal == null) expectedTotal = total
            require(expectedTotal == total && projects.size.toLong() + rows.size <= total) {
                text(R.string.project_list_changed_while_loading_load)
            }
            projects += rows
            if (projects.size.toLong() < total) {
                require(rows.isNotEmpty()) { text(R.string.project_list_ends_before_reported_total) }
                page++
            }
        } while (projects.size.toLong() < requireNotNull(expectedTotal))
        require(projects.map { it.id }.distinct().size == projects.size) { text(R.string.server_sent_projects_twice) }
        return projects
    }

    private suspend fun projectsWithOutstandingAllocations(): List<Project> {
        derivedReturnsSavedAt = null
        var unreachable: IOException? = null
        val listed = try { offline.answer(RETURNS, typeOf<List<Project>>()) { requestProjectsWithOutstandingAllocations() } }
            catch (e: IOException) { unreachable = e; emptyList() }
        if (unreachable == null && offline.savedAt(RETURNS) == null) return listed
        // Without a connection the kept packing lists know better what left or came back since the list was loaded.
        val out = keptOutstanding()
        val projects = offline.stored<List<Project>>(PROJECTS, typeOf<List<Project>>())
        val open = (listed.filter { out[it.id] != false } + projects?.value.orEmpty().filter { out[it.id] == true && it.status !in CLOSED_PROJECT_STATUSES })
            .distinctBy { it.id }
        unreachable?.let { if (open.isEmpty()) throw it else derivedReturnsSavedAt = projects?.savedAt }
        return open
    }

    private suspend fun requestProjectsWithOutstandingAllocations(): List<Project> = coroutineScope {
        val candidates = requestAllProjects(null).filter { it.status !in CLOSED_PROJECT_STATUSES }
        val permits = Semaphore(PROJECT_EQUIPMENT_CONCURRENCY)
        candidates.map { project ->
            async {
                permits.withPermit {
                    val response = projectApi.listProjectEquipment(project.id)
                    val rows = response.body()?.data
                    require(response.isSuccessful && rows != null) {
                        text(R.string.open_returns_could_not_loaded, project.name, response.code())
                    }
                    validateAllocations(project.id, rows)
                    project.takeIf { rows.any { row -> row.status != "released" && requireNotNull(row.outstanding) > 0 } }
                }
            }
        }.awaitAll().filterNotNull()
    }

    private fun validateAllocations(projectId: String, rows: List<ProjectAllocationDto>) {
        require(rows.map { it.id }.distinct().size == rows.size) { text(R.string.server_sent_project_assignment_twice) }
        rows.forEach { row -> validateAllocation(row, projectId, null) }
    }

    private fun validateAllocation(row: ProjectAllocationDto, projectId: String?, equipmentId: String?) {
        require(!row.id.isNullOrBlank() && !projectId.isNullOrBlank() && row.project_id == projectId &&
            !row.equipment_id.isNullOrBlank() && (equipmentId == null || row.equipment_id == equipmentId) &&
            row.status in ALLOCATION_STATUSES && row.quantity != null && row.quantity >= 0 &&
            row.checked_out != null && row.checked_out >= 0 && row.checked_out <= row.quantity &&
            row.returned != null && row.returned >= 0 && row.returned_damaged != null && row.returned_damaged >= 0 &&
            row.outstanding != null && row.outstanding >= 0 &&
            row.returned.toLong() + row.returned_damaged + row.outstanding == row.checked_out.toLong()) {
            text(R.string.invalid_quantities_or_device_id_in)
        }
    }

    private suspend fun <T> runProjectRequest(block: suspend () -> T): Result<T> = try {
        Result.success(block())
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        Result.failure(e)
    }

    suspend fun listProjectEquipment(projectId: String): Result<List<ProjectEquipment>> = runProjectRequest {
        val name = EQUIPMENT + projectId
        val items = offline.answer(name, typeOf<List<ProjectEquipment>>()) { requestProjectEquipment(projectId) }
        items.withBookings(offline.unsent(projectId, null, offline.savedAt(name)))
    }

    /** Devices with this code on the kept packing lists, found without asking the server; the project's own list goes first. */
    suspend fun keptEquipment(code: String, rfid: Boolean, projectId: String? = null): List<Equipment> {
        val wanted = if (rfid) runCatching { canonicalEpc(code) }.getOrNull() ?: return emptyList() else code.trim()
        val lists = offline.storedAll<List<ProjectEquipment>>(EQUIPMENT, typeOf<List<ProjectEquipment>>())
            .mapValues { (_, kept) -> kept.savedAt to kept.value.map { it.equipment }.filter { it.hasCode(wanted, rfid) } }
        return lists[projectId]?.second?.ifEmpty { null }
            ?: lists.values.sortedByDescending { it.first }.flatMap { it.second }.distinctBy { it.id }
    }

    /** Keeps the packing lists of [projects] for work without a connection; returns the articles on them. */
    suspend fun prepareOffline(projects: List<Project>, maxAge: Long, now: Long = System.currentTimeMillis()): Set<String> = buildSet {
        for (project in projects) {
            val name = EQUIPMENT + project.id
            val kept = offline.stored<List<ProjectEquipment>>(name, typeOf<List<ProjectEquipment>>())
            if (kept != null && now - kept.savedAt < maxAge) continue
            addAll(offline.answer(name, typeOf<List<ProjectEquipment>>()) { requestProjectEquipment(project.id) }.map { it.equipment.id })
        }
    }

    private suspend fun requestAllocations(projectId: String): List<ProjectAllocationDto> {
        val response = projectApi.listProjectEquipment(projectId)
        val rows = response.body()?.data
        require(response.isSuccessful && rows != null) { text(R.string.project_assignments_could_not_loaded, response.code()) }
        validateAllocations(projectId, rows)
        return rows.filter { it.status != "released" }
    }

    private suspend fun requestProjectEquipment(projectId: String): List<ProjectEquipment> = coroutineScope {
        val permits = Semaphore(PROJECT_EQUIPMENT_CONCURRENCY)
        val items = requestAllocations(projectId).groupBy { requireNotNull(it.equipment_id) }.map { (equipmentId, allocations) ->
            async { permits.withPermit { projectEquipment(equipmentId, allocations) } }
        }.awaitAll()
        require(items.sumOf { it.quantity.toLong() } <= Int.MAX_VALUE) { text(R.string.project_quantity_out_range) }
        items
    }

    private suspend fun projectEquipment(equipmentId: String, allocations: List<ProjectAllocationDto>): ProjectEquipment {
        val details = projectApi.getEquipment(equipmentId)
        val equipment = details.body()?.data
        require(details.isSuccessful && equipment != null && equipment.id == equipmentId && equipment.name.isNotBlank()) {
            text(R.string.device_details_could_not_loaded, equipmentId)
        }
        fun sum(value: (ProjectAllocationDto) -> Int?): Int =
            allocations.fold(0) { total, row -> Math.addExact(total, requireNotNull(value(row))) }
        return ProjectEquipment(equipment.toEquipment(), sum { it.quantity }, sum { it.checked_out },
            sum { it.returned }, sum { it.returned_damaged }, sum { it.outstanding })
    }

    /**
     * What has to be sent to take one more piece than planned. The server sets the quantity of a manual
     * assignment instead of adding to it, so the current one is read first.
     */
    suspend fun planAdditional(projectId: String, equipmentId: String): Result<AddEquipmentRequest> = runProjectRequest {
        val current = requestAllocations(projectId).firstOrNull { it.equipment_id == equipmentId && it.requirement_id == null }
        AddEquipmentRequest(UUID.randomUUID().toString(), equipmentId, Math.addExact(current?.quantity ?: 0, 1),
            current?.allocated_from, current?.allocated_until, current?.notes)
    }

    /** Repeating the same [request] after a lost answer adds nothing twice. */
    suspend fun addAdditional(projectId: String, request: AddEquipmentRequest): Result<Unit> = runProjectRequest {
        val response = projectApi.addEquipment(projectId, request)
        if (response.code() == 403) throw MayNotChangeProject()
        if (!response.isSuccessful) throw authFailure(response.code(), response.errorBody()?.string(), text(R.string.additional_not_added, response.code()))
        val added = response.body()?.data
        check(added != null && added.equipment_id == request.equipment_id && added.project_id == projectId) { text(R.string.incomplete_server_response) }
    }

    private companion object {
        const val PROJECTS = "projects"
        const val RETURNS = "returns"
        const val EQUIPMENT = "project:"
        const val PROJECT_PAGE_SIZE = 100
        const val PROJECT_EQUIPMENT_CONCURRENCY = 6
        val ACTIVE_PROJECT_STATUSES = setOf("confirmed", "in_preparation", "active")
        val CLOSED_PROJECT_STATUSES = setOf("archived", "cancelled")
        val ALLOCATION_STATUSES = setOf("planned", "checked_out", "partial_return", "returned", "released")
    }
}

/** The account may issue devices, but not change the project. */
class MayNotChangeProject : Exception(text(R.string.additional_needs_office))

/** Without a connection a scanned code is looked up on the kept packing lists. */
internal suspend fun Result<Equipment>.orKept(projects: ProjectRepository, code: String, rfid: Boolean, work: ScanWork = ScanWork()): Result<Equipment> {
    if (exceptionOrNull() !is IOException) return this
    val found = projects.keptEquipment(code, rfid, work.projectId)
    if (found.isEmpty()) return Result.failure(IOException(text(R.string.offline_code_unknown)))
    if (found.size == 1) return Result.success(found.single())
    return try { chooseDevice(found.map { it.candidate() }, work.expected, work.bulk).let { id -> Result.success(found.first { it.id == id }) } }
        catch (e: NoDeviceChosen) { Result.failure(e) }
}
