package com.rentflow.scanner.data.repository

import com.google.gson.Gson
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.ApiResponse
import com.rentflow.scanner.data.api.EquipmentDto
import com.rentflow.scanner.data.api.RfidApi
import com.rentflow.scanner.data.api.RfidServer
import com.rentflow.scanner.data.api.authFailure
import com.rentflow.scanner.data.api.requireUuid
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import okhttp3.ResponseBody.Companion.toResponseBody
import retrofit2.Response

/** A device borrowed from a partner may carry the same code as an own one. */
data class ScanCandidate(val id: String, val name: String, val origin: String, val loan: Boolean = false)

class DeviceQuestion(val candidates: List<ScanCandidate>) {
    internal val answer = CompletableDeferred<String?>()
    fun choose(candidate: ScanCandidate) { answer.complete(candidate.id) }
    fun cancel() { answer.complete(null) }
}

class NoDeviceChosen : Exception(text(R.string.no_device_chosen))

/** Asks the person holding the device, one question at a time. Every screen shows it, see DeviceChoiceDialog. */
object DeviceQuestions {
    private val mutex = Mutex()
    private val current = MutableStateFlow<DeviceQuestion?>(null)
    val open: StateFlow<DeviceQuestion?> = current

    suspend fun ask(candidates: List<ScanCandidate>): String {
        // The same code read again while its question is open gets the same answer.
        val same = current.value?.takeIf { it.candidates == candidates }
        val answer = if (same != null) same.answer.await() else mutex.withLock {
            val question = DeviceQuestion(candidates)
            current.value = question
            try { question.answer.await() } finally { current.value = null }
        }
        return answer ?: throw NoDeviceChosen()
    }
}

/**
 * Settles which device is meant. [expected] are the devices the work is about, a single one of them needs no question.
 * With [onlyExpected] the others do not count at all, as in bulk reading where foreign tags are passed on purpose.
 */
internal suspend fun chooseDevice(candidates: List<ScanCandidate>, expected: Set<String> = emptySet(), onlyExpected: Boolean = false): String {
    val wanted = candidates.filter { it.id in expected }
    return when {
        wanted.size == 1 -> wanted.single().id
        !onlyExpected -> DeviceQuestions.ask(candidates)
        wanted.isEmpty() -> throw NoDeviceChosen()
        else -> DeviceQuestions.ask(wanted)
    }
}

internal fun Equipment.candidate() = ScanCandidate(id, name,
    loan?.let { text(R.string.on_loan_from, it.partner) } ?: text(R.string.own_device), loan != null)

/** The devices the server names if a code belongs to several; empty for every other answer. */
internal fun scanCandidates(status: Int, body: String?): List<ScanCandidate> {
    val failure = authFailure(status, body, "")
    if (status != 409 || failure.code != "SCAN_AMBIGUOUS") return emptyList()
    return runCatching {
        failure.details!!.asJsonObject["details"].asJsonObject["candidates"].asJsonArray.map { Gson().fromJson(it, ScanCandidate::class.java) }
            .onEach { requireUuid(it.id); require(it.name.isNotBlank() && it.origin.isNotBlank()) }
    }.getOrDefault(emptyList())
}

/** Looks up a code; if several devices share it, the person decides. */
internal suspend fun RfidApi.resolveDevice(identifier: String, kind: String, owner: RfidOwner, expected: Set<String> = emptySet()): Response<ApiResponse<EquipmentDto>> {
    val response = resolve(identifier, kind, owner.account, RfidServer(owner.server))
    if (response.code() != 409) return response
    val body = response.errorBody()?.string().orEmpty()
    val candidates = scanCandidates(409, body)
    if (candidates.isEmpty()) return Response.error(409, body.toResponseBody())
    return device(chooseDevice(candidates, expected), owner.account, RfidServer(owner.server))
}
