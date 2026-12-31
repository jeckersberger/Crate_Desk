package com.rentflow.scanner.ui.myday

import android.graphics.Bitmap
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.MyDayRepository
import com.rentflow.scanner.data.repository.Tour
import com.rentflow.scanner.data.repository.TourItem
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.time.Instant
import javax.inject.Inject

data class TourUiState(val tour: Tour? = null, val load: List<TourItem>? = null, val busy: Boolean = false, val error: String? = null,
    val kmStart: String = "", val kmEnd: String = "", val recipient: String = "", val signing: Boolean = false)

@HiltViewModel
class TourViewModel @Inject constructor(saved: SavedStateHandle, private val repository: MyDayRepository) : ViewModel() {
    private val id: String = saved["tourId"] ?: ""
    private val mutable = MutableStateFlow(TourUiState())
    /** Kept while the connection fails, so nobody has to sign twice. */
    private var unsent: ByteArray? = null
    val state: StateFlow<TourUiState> = mutable

    init { reload() }

    fun reload() = act {
        val tour = repository.tour(id)
        mutable.update { it.copy(tour = tour) }
        val load = repository.load(tour)
        mutable.update { it.copy(load = load) }
        tour
    }

    fun typeKmStart(value: String) = mutable.update { it.copy(kmStart = value, error = null) }
    fun typeKmEnd(value: String) = mutable.update { it.copy(kmEnd = value, error = null) }
    fun typeRecipient(value: String) { unsent = null; mutable.update { it.copy(recipient = value.take(200), error = null) } }

    fun startLoading() = step { repository.step(it, "loading") }
    fun depart() = step { repository.step(it, "in_transit", kmStart = mileage(state.value.kmStart)) }
    fun deliverUnsigned() = step { repository.step(it, "delivered") }
    fun finish() = step { tour ->
        val start = tour.kmStart ?: mileage(state.value.kmStart)
        val end = mileage(state.value.kmEnd)
        require(start == null || end == null || end >= start) { text(R.string.tour_km_lower) }
        repository.step(tour, "completed", kmStart = start.takeIf { tour.kmStart == null }, kmEnd = end)
    }

    fun askSignature() {
        unsent?.let { return send(it) }
        if (state.value.recipient.isBlank()) mutable.update { it.copy(error = text(R.string.tour_recipient_missing)) }
        else mutable.update { it.copy(signing = true, error = null) }
    }
    fun cancelSignature() = mutable.update { it.copy(signing = false) }
    fun deliver(signature: Bitmap) {
        mutable.update { it.copy(signing = false) }
        send(ByteArrayOutputStream().also { signature.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray())
    }
    private fun send(signature: ByteArray) = step { tour ->
        unsent = null
        try { repository.deliver(tour, state.value.recipient, signature, Instant.now()) }
        catch (e: IOException) { unsent = signature; throw e }
    }

    /** Empty is fine, a typo is not. */
    private fun mileage(input: String): Int? =
        input.trim().ifEmpty { return null }.toIntOrNull()?.takeIf { it >= 0 } ?: throw IllegalArgumentException(text(R.string.tour_km_wrong))

    private fun step(work: suspend (Tour) -> Tour) { val tour = state.value.tour ?: return; act { work(tour) } }

    private fun act(work: suspend () -> Tour) {
        if (state.value.busy) return
        mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            try { val tour = work(); mutable.update { it.copy(tour = tour) } }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutable.update { it.copy(error = e.message ?: text(R.string.request_failed)) } }
            finally { mutable.update { it.copy(busy = false) } }
        }
    }
}
