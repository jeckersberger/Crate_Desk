package com.rentflow.scanner.data.repository

import android.content.Context
import android.graphics.BitmapFactory
import com.google.gson.Gson
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.ReturnPhotoReceipt
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import java.io.File
import java.net.URI
import java.security.MessageDigest
import javax.inject.Inject
import javax.inject.Singleton

data class PhotoBytes(val bytes: ByteArray, val contentType: String, val width: Int, val height: Int) {
    val hash: String get() = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
    fun validate() { require(bytes.size in 1..3 * 1024 * 1024 && contentType in setOf("image/jpeg", "image/png") &&
        width in 1..4096 && height in 1..4096 && width.toLong() * height <= 16_000_000) { text(R.string.photo_must_jpeg_png_no_more) } }
}
data class ReturnPhotoUpload(val id: String, val owner: RfidOwner, val session: String, val equipment: String,
    val uri: String, val event: BulkScanEvent?, val serverEventId: String?, val hash: String? = null,
    val contentType: String? = null, val size: Long? = null, val width: Int? = null, val height: Int? = null,
    val receipt: ReturnPhotoReceipt? = null, val error: String? = null, val equipmentName: String? = null, val projectName: String? = null)

@Singleton
class ReturnPhotoJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("return_photo_uploads", Context.MODE_PRIVATE)
    private val gson = Gson()
    private val updates = MutableStateFlow(0L)
    val changes: StateFlow<Long> = updates
    @Synchronized fun all(): List<ReturnPhotoUpload> = prefs.all.values.filterIsInstance<String>().map { gson.fromJson(it, ReturnPhotoUpload::class.java) }
    @Synchronized fun save(photo: ReturnPhotoUpload) {
        check(prefs.edit().putString(photo.id, gson.toJson(photo)).commit()) { text(R.string.photo_could_not_saved_on_device) }
        updates.value++
    }
    @Synchronized fun remove(id: String) {
        check(prefs.edit().remove(id).commit()) { text(R.string.photo_could_not_updated) }
        updates.value++
    }
}

@Singleton
class ReturnPhotoFiles @Inject constructor(@ApplicationContext private val context: Context) {
    fun read(uri: String): PhotoBytes {
        val parsed = URI(uri)
        require(parsed.scheme == "file") { text(R.string.photo_not_permanently_saved_file) }
        val file = File(parsed).canonicalFile
        val root = context.filesDir.canonicalFile
        require(file.toPath().startsWith(root.toPath()) && file.isFile) { text(R.string.photo_file_missing_on_device_check) }
        require(file.length() in 1..3L * 1024 * 1024) { text(R.string.photo_file_empty_or_larger_than) }
        val bytes = file.inputStream().use { input ->
            val output = java.io.ByteArrayOutputStream(); val buffer = ByteArray(8192)
            while (output.size() <= 3 * 1024 * 1024) {
                val count = input.read(buffer); if (count < 0) break; output.write(buffer, 0, count)
            }
            output.toByteArray()
        }
        val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
        return PhotoBytes(bytes, options.outMimeType.orEmpty(), options.outWidth, options.outHeight).also { it.validate() }
    }
}
