package com.rentflow.scanner.ui.checkout

import android.net.Uri
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.MAX_PHOTOS
import com.rentflow.scanner.ui.components.PhotoCapture

/** Pictures of the condition at the issue. They stay on the device until the booking is confirmed. */
internal class IssuePhotoFlow(
    private val photos: ReturnPhotoRepository,
    private val state: () -> CheckOutUiState,
    private val publish: ((CheckOutUiState) -> CheckOutUiState) -> Unit,
    /** Makes the picture smaller and keeps it where the camera does not overwrite it. */
    private val keep: (Uri) -> Uri,
) {
    fun request(equipment: Equipment) {
        val now = state()
        if (!now.photosOpen() || now.photoCapture != null || now.photosOf(equipment.id).size >= MAX_PHOTOS) return
        val session = now.sessionId ?: return
        publish { it.copy(photoCapture = PhotoCapture(session, equipment.id)) }
    }

    fun taken(capture: PhotoCapture?, uri: Uri?) {
        val now = state()
        if (capture == null || capture != now.photoCapture || capture.session != now.sessionId || now.bookingStarted) return
        val open = now.scannedItems.any { it.id == capture.equipment } && now.photosOf(capture.equipment).size < MAX_PHOTOS
        val kept = if (uri == null || !open) null else runCatching { keep(uri) }
        publish { current ->
            val next = current.copy(photoCapture = null, error = kept?.exceptionOrNull()?.let { text(R.string.photo_could_not_saved, it.message) } ?: current.error)
            kept?.getOrNull()?.let { next.withPhotos(capture.equipment, next.photosOf(capture.equipment) + it) } ?: next
        }
    }

    fun remove(equipment: Equipment, index: Int) {
        if (!state().photosOpen()) return
        publish { it.withPhotos(equipment.id, it.photosOf(equipment.id).filterIndexed { position, _ -> position != index }) }
    }

    suspend fun follow() {
        photos.changes.collect { runCatching { photos.photos() }.onSuccess { rows -> publish { it.copy(photoUploads = rows) } } }
    }

    suspend fun upload() {
        if (state().photoBusy) return
        publish { it.copy(photoBusy = true) }
        runCatching { photos.uploadPending() }
            .onSuccess { rows -> publish { it.copy(photoUploads = rows, photoBusy = false) } }
            .onFailure { e -> publish { it.copy(error = e.message, photoBusy = false) }; if (e is kotlinx.coroutines.CancellationException) throw e }
    }

    private fun CheckOutUiState.photosOpen() = !bookingStarted && !isLoading
}
