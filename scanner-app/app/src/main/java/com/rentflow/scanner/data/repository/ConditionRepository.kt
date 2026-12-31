package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import java.text.NumberFormat
import java.util.Locale
import javax.inject.Inject
import javax.inject.Singleton

enum class ReadingKind(val wire: String, val label: Int, private val unit: String) {
    HOURS("hours", R.string.reading_hours, " h"), KM("km", R.string.reading_km, " km"),
    FUEL("fuel", R.string.reading_fuel, " %"), COUNT("count", R.string.reading_count, "");

    fun display(value: Double): String =
        NumberFormat.getNumberInstance(Locale.forLanguageTag(text(R.string.language_code))).apply { maximumFractionDigits = 1 }.format(value) + unit

    /** "1.234,5", "1234,5" and "1234.5" are fine; null for everything else. */
    fun parse(input: String): Double? {
        val typed = input.trim().let { if (Regex("""\d{1,3}(\.\d{3})+(,\d)?""").matches(it)) it.replace(".", "") else it }
        if (!Regex("""\d{1,8}([.,]\d)?""").matches(typed)) return null
        return typed.replace(',', '.').toDouble().takeIf { this != FUEL || it <= 100 }
    }

    companion object { fun of(wire: String?): ReadingKind? = entries.firstOrNull { it.wire == wire } }
}

/** Where and when meters are read. */
sealed interface ReadingScope {
    data class Issue(val projectId: String) : ReadingScope
    data class Return(val projectId: String) : ReadingScope
    data class Device(val equipmentId: String) : ReadingScope
}

/** One meter of one device. [before] is the value it is compared with, [stored] what is already noted for this moment. */
data class Meter(val equipmentId: String, val name: String, val kind: ReadingKind, val before: Double?, val stored: Double?) {
    val key: String get() = "$equipmentId:${kind.wire}"
    /** A tank gets emptier, every other meter only counts up. */
    fun drops(value: Double): Boolean = kind != ReadingKind.FUEL && before != null && value < before
}

/** Returned material with the pieces that still wait to be cleaned. */
data class CleaningJob(val id: String, val equipmentId: String, val name: String, val barcode: String, val unit: String, val quantity: Int, val cleaned: Int, val returnedAt: String?) {
    val open: Int get() = quantity - cleaned
}

@Singleton
class ConditionRepository @Inject constructor(private val api: ConditionApi) {
    suspend fun meters(scope: ReadingScope): List<Meter> = when (scope) {
        is ReadingScope.Device -> {
            requireUuid(scope.equipmentId)
            val device = api.deviceReadings(scope.equipmentId).answer()
            device.kinds.orEmpty().mapNotNull(ReadingKind::of).map { kind ->
                Meter(scope.equipmentId, "", kind, device.readings.orEmpty().firstOrNull { it.kind == kind.wire }?.value, null)
            }
        }
        is ReadingScope.Issue -> project(scope.projectId, "checkout") { it.checked_out == true && it.returned != true }
        is ReadingScope.Return -> project(scope.projectId, "checkin") { it.returned == true }
    }

    private suspend fun project(projectId: String, moment: String, wanted: (ReadingDeviceDto) -> Boolean): List<Meter> {
        requireUuid(projectId)
        return api.projectReadings(projectId).items().filter(wanted).flatMap { device ->
            fun noted(at: String, kind: ReadingKind) = device.readings.orEmpty().firstOrNull { it.kind == kind.wire && it.moment == at }?.value
            device.kinds.orEmpty().mapNotNull(ReadingKind::of).map { kind ->
                Meter(required(device.equipment_id), device.name.orEmpty(), kind,
                    before = (if (moment == "checkin") noted("checkout", kind) else null) ?: device.last?.get(kind.wire), stored = noted(moment, kind))
            }
        }
    }

    /** [operation] stays the same when the request is repeated, so a reading is never noted twice. */
    suspend fun note(scope: ReadingScope, meter: Meter, value: Double, lower: Boolean, operation: String): Double {
        val (moment, project) = when (scope) {
            is ReadingScope.Issue -> "checkout" to scope.projectId
            is ReadingScope.Return -> "checkin" to scope.projectId
            is ReadingScope.Device -> "manual" to null
        }
        val saved = api.addReading(meter.equipmentId, NewReading(operation, meter.kind.wire, value, moment, project, "", lower)).answer()
        check(saved.kind == meter.kind.wire && saved.value != null) { text(R.string.incomplete_server_response) }
        return saved.value
    }

    /** What came back first is cleaned first. */
    suspend fun cleaning(): List<CleaningJob> = api.cleaning().items().map { it.job() }.filter { it.open > 0 }.sortedBy { it.returnedAt.orEmpty() }

    suspend fun reportCleaned(job: CleaningJob, pieces: Int): CleaningJob {
        require(pieces in 1..job.open) { text(R.string.cleaning_amount_wrong, job.open) }
        return api.setCleaned(job.id, CleanedBody(job.cleaned + pieces)).answer().job()
    }

    private fun CleaningDto.job() = CleaningJob(required(id), required(equipment_id), equipment_name.orEmpty(), barcode.orEmpty(), unit.orEmpty(), quantity ?: 0, cleaned ?: 0, returned_at)
}

internal fun <T : Any> required(value: T?): T = value ?: error(text(R.string.incomplete_server_response))

/** The reason comes from the server where it gives one. */
private fun Response<*>.refuse(): Nothing = throw authFailure(code(), errorBody()?.string(), text(R.string.server_request_failed, code()))
internal fun <T : Any> Response<ApiResponse<T>>.answer(): T = if (isSuccessful) required(body()?.data) else refuse()
internal fun <T> Response<ApiResponse<List<T>>>.items(): List<T> = if (isSuccessful) body()?.data.orEmpty() else refuse()
