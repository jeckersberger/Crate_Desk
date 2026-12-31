package com.rentflow.scanner.ui.checkout

import android.net.Uri
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.EquipmentStatus
import io.mockk.coEvery
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import java.io.IOException

class IssuePhotoFlowTest {
    private val lamp = Equipment("eq", "L-1", "Lampe", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = null, imageUrl = null)
    private val photos = mockk<ReturnPhotoRepository>()
    private var state = CheckOutUiState(sessionId = "session", scannedItems = listOf(lamp))
    private var keep: (Uri) -> Uri = { it }
    private val flow = IssuePhotoFlow(photos, { state }, { change -> state = change(state) }) { keep(it) }
    private fun shoot(): Uri { val uri = mockk<Uri>(); flow.request(lamp); flow.taken(state.photoCapture, uri); return uri }

    @Test fun keepsFivePicturesPerDeviceInOrder() {
        val taken = List(5) { shoot() }
        assertEquals(taken, state.photosOf("eq"))
        flow.request(lamp); assertNull(state.photoCapture)
        flow.remove(lamp, 1); assertEquals(taken - taken[1], state.photosOf("eq"))
        repeat(4) { flow.remove(lamp, 0) }; assertTrue(state.photos.isEmpty())
    }

    @Test fun aLateOrForeignAnswerOfTheCameraIsIgnored() {
        flow.request(lamp); val capture = state.photoCapture!!
        flow.taken(capture.copy(token = "other"), mockk()); assertEquals(capture, state.photoCapture)
        flow.taken(capture, null); assertNull(state.photoCapture); assertTrue(state.photos.isEmpty())
        flow.taken(capture, mockk()); assertTrue(state.photos.isEmpty())
        flow.request(lamp); state = state.copy(scannedItems = emptyList())
        flow.taken(state.photoCapture, mockk()); assertTrue(state.photos.isEmpty())
    }

    @Test fun nothingChangesOnceTheBookingWasSent() {
        val uri = shoot(); state = state.copy(bookingStarted = true)
        flow.request(lamp); flow.remove(lamp, 0)
        assertNull(state.photoCapture); assertEquals(listOf(uri), state.photosOf("eq"))
    }

    @Test fun aPictureThatCannotBeKeptIsReported() {
        keep = { throw IOException("Speicher voll") }
        shoot()
        assertTrue(state.photos.isEmpty()); assertNull(state.photoCapture); assertTrue(state.error!!.contains("Speicher voll"))
    }

    @Test fun aFailedUploadLeavesTheBookingAlone() = runTest {
        state = state.copy(bookingStarted = true, bookingConfirmed = true)
        coEvery { photos.uploadPending() } throws IOException("offline")
        flow.upload()
        assertFalse(state.photoBusy); assertTrue(state.bookingConfirmed); assertEquals("offline", state.error)
        coEvery { photos.uploadPending() } returns emptyList()
        flow.upload(); assertEquals(emptyList<Any>(), state.photoUploads)
    }
}
