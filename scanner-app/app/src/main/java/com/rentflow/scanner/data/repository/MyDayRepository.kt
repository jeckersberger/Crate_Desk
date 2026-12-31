package com.rentflow.scanner.data.repository

import com.rentflow.scanner.data.api.*
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.util.Base64
import javax.inject.Inject
import javax.inject.Singleton

data class Assignment(val id: String, val project: String?, val role: String, val place: String, val startDay: String?, val endDay: String?,
    val startsAt: String?, val endsAt: String?, val status: String, val notes: String) {
    /** Without an exact time the whole last day counts. */
    fun isOver(now: Instant, zone: ZoneId): Boolean {
        endsAt?.let { end -> return runCatching { OffsetDateTime.parse(end).toInstant() < now }.getOrDefault(false) }
        val last = (endDay ?: startDay)?.take(10)?.let { runCatching { LocalDate.parse(it) }.getOrNull() } ?: return false
        return last < now.atZone(zone).toLocalDate()
    }
    val sortKey: String get() = startsAt ?: startDay ?: "9999"
}

data class Tour(val id: String, val type: String, val status: String, val from: String, val to: String, val departure: String?, val arrival: String?,
    val kmStart: Int?, val kmEnd: Int?, val notes: String, val itemCount: Int, val signed: Boolean)
data class TourItem(val name: String, val quantity: Int, val notes: String)

data class Task(val id: String, val title: String, val description: String, val status: String, val urgent: Boolean, val dueDay: String?, val dueTime: String,
    val overdue: Boolean, val about: List<String>, val revision: Long)

/** Each part is null when it could not be loaded; [assignmentsHint] then says why, for example an account without a crew member. */
data class MyDay(val assignments: List<Assignment>?, val assignmentsHint: String?, val tours: List<Tour>?, val tasks: List<Task>?)

@Singleton
class MyDayRepository @Inject constructor(private val api: MyDayApi, private val projects: ProjectApi) {
    suspend fun load(now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): MyDay = coroutineScope {
        val assignments = async { attempt { assignments(now, zone) } }
        val tours = async { attempt { api.tours().items().map { it.tour() } } }
        val tasks = async { attempt { api.tasks().items().map { it.task() }.filter { it.status != "done" } } }
        MyDay(assignments.await().getOrNull(), assignments.await().exceptionOrNull()?.message, tours.await().getOrNull(), tasks.await().getOrNull())
    }

    private suspend fun assignments(now: Instant, zone: ZoneId): List<Assignment> {
        val rows = api.assignments().items().filter { it.status != "cancelled" && it.status != "completed" }
        val open = rows.map { it.assignment(null) }.filterNot { it.isOver(now, zone) }.map { it.id }.toSet()
        val wanted = rows.filter { it.id in open }
        val names = wanted.mapNotNull { it.project_id }.distinct().associateWith { id -> attempt { projects.getProject(id).answer().name }.getOrNull() }
        return wanted.map { it.assignment(names[it.project_id]) }.sortedBy { it.sortKey }
    }

    suspend fun answer(assignment: Assignment, accept: Boolean, message: String) {
        api.answer(assignment.id, AssignmentAnswer(if (accept) "accepted" else "declined", message.trim())).answer()
    }

    suspend fun finish(task: Task) { api.setTaskStatus(task.id, TaskStep("done", task.revision)).answer() }
    suspend fun begin(task: Task) { api.setTaskStatus(task.id, TaskStep("in_progress", task.revision)).answer() }

    suspend fun tour(id: String): Tour { requireUuid(id); return api.tour(id).answer().tour() }
    suspend fun load(tour: Tour): List<TourItem> = api.load(tour.id).items().map { TourItem(it.equipment_name.orEmpty(), it.quantity ?: 0, it.notes.orEmpty()) }
    suspend fun step(tour: Tour, status: String, kmStart: Int? = null, kmEnd: Int? = null): Tour =
        api.setTourStatus(tour.id, TourStep(status, kmStart, kmEnd)).answer().tour()
    /** The signature is a PNG image; the server wants it as plain Base64 without a "data:" prefix. */
    suspend fun deliver(tour: Tour, recipient: String, signature: ByteArray, at: Instant): Tour =
        api.recordDelivery(tour.id, DeliveryBody(recipient.trim(), at.toString(), "", Base64.getEncoder().encodeToString(signature))).answer().tour()

    private fun AssignmentDto.assignment(project: String?) = Assignment(required(id), project, role.orEmpty(), place.orEmpty(), start_date?.ifBlank { null },
        end_date?.ifBlank { null }, starts_at, ends_at, status.orEmpty(), notes.orEmpty())
    private fun TourDto.tour() = Tour(required(id), type.orEmpty(), required(status), pickup_address.orEmpty(), delivery_address.orEmpty(), scheduled_at,
        arrival_at, km_start, km_end, notes.orEmpty(), item_count ?: 0, has_delivery_proof == true)
    private fun TaskDto.task() = Task(required(id), title.orEmpty(), description.orEmpty(), required(status), priority == "high", due_date?.ifBlank { null },
        due_time.orEmpty(), overdue == true, listOfNotNull(project_name, customer_name, equipment_name).filter { it.isNotBlank() }, required(revision))

    private suspend fun <T> attempt(block: suspend () -> T): Result<T> =
        try { Result.success(block()) } catch (e: CancellationException) { throw e } catch (e: Exception) { Result.failure(e) }
}
