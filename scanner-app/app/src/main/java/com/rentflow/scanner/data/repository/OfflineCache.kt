package com.rentflow.scanner.data.repository

import com.google.gson.GsonBuilder
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.db.CachedAnswerDao
import com.rentflow.scanner.data.db.CachedAnswerEntity
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import java.io.IOException
import java.lang.reflect.Type
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

data class Stored<T>(val value: T, val savedAt: Long)

/** Keeps answers of the server for work without a connection. Bookings stay in the booking queue. */
interface OfflineStore {
    /** The current answer of the server, or without a connection the last one that was kept. */
    suspend fun <T : Any> answer(name: String, type: Type, load: suspend () -> T): T
    suspend fun <T : Any> stored(name: String, type: Type): Stored<T>?
    suspend fun <T : Any> storedAll(prefix: String, type: Type): Map<String, Stored<T>>
    /** Time of the kept answer that was returned last under this name; null if it came from the server. */
    fun savedAt(name: String): Long?
    /** Bookings of this device that the server's answer cannot contain yet. */
    suspend fun unsent(projectId: String?, equipmentId: String?, savedAt: Long?): List<BulkScanEvent>
}

/** Without storage every request simply needs the server. */
object NoOfflineStore : OfflineStore {
    override suspend fun <T : Any> answer(name: String, type: Type, load: suspend () -> T): T = load()
    override suspend fun <T : Any> stored(name: String, type: Type): Stored<T>? = null
    override suspend fun <T : Any> storedAll(prefix: String, type: Type): Map<String, Stored<T>> = emptyMap()
    override fun savedAt(name: String): Long? = null
    override suspend fun unsent(projectId: String?, equipmentId: String?, savedAt: Long?): List<BulkScanEvent> = emptyList()
}

@Singleton
class OfflineCache(private val answers: CachedAnswerDao, private val queue: PendingScanDao,
    private val tokens: TokenManager, private val settings: SettingsDataStore, private val now: () -> Long) : OfflineStore {
    @Inject constructor(answers: CachedAnswerDao, queue: PendingScanDao, tokens: TokenManager, settings: SettingsDataStore) :
        this(answers, queue, tokens, settings, System::currentTimeMillis)

    private val gson = GsonBuilder().serializeNulls().create()
    private val shown = ConcurrentHashMap<String, Long>()

    private suspend fun scope(): String? = tokens.currentOwner()?.let { "$FORMAT|${settings.serverUrl.first().trimEnd('/')}|${it.tenantId}|${it.userId}" }
    private fun oldest() = now() - MAX_AGE

    override suspend fun <T : Any> answer(name: String, type: Type, load: suspend () -> T): T {
        val scope = scope()
        return try {
            load().also { value -> if (scope != null && scope == scope()) keep(scope, name, value, type); shown.remove(name) }
        } catch (e: IOException) {
            val kept = stored<T>(name, type) ?: throw e
            shown[name] = kept.savedAt
            kept.value
        }
    }

    /** A full or damaged storage must never turn a good answer of the server into an error. */
    private suspend fun keep(scope: String, name: String, value: Any, type: Type) {
        try {
            answers.save(CachedAnswerEntity(scope, name, gson.toJson(value, type), now()))
            answers.deleteOlderThan(oldest())
        } catch (e: CancellationException) { throw e }
        catch (e: Exception) { android.util.Log.w("OfflineCache", "Answer not kept", e) }
    }

    override suspend fun <T : Any> stored(name: String, type: Type): Stored<T>? =
        scope()?.let { answers.find(it, name, oldest()) }?.let { read(it, type) }

    override suspend fun <T : Any> storedAll(prefix: String, type: Type): Map<String, Stored<T>> = buildMap {
        scope()?.let { answers.findAll(it, prefix, oldest()) }.orEmpty().forEach { row ->
            read<T>(row, type)?.let { put(row.name.removePrefix(prefix), it) }
        }
    }

    private fun <T : Any> read(row: CachedAnswerEntity, type: Type): Stored<T>? =
        runCatching { gson.fromJson<T>(row.payload, type) }.getOrNull()?.let { Stored(it, row.savedAt) }

    override fun savedAt(name: String): Long? = shown[name]

    override suspend fun unsent(projectId: String?, equipmentId: String?, savedAt: Long?): List<BulkScanEvent> {
        val owner = tokens.currentOwner() ?: return emptyList()
        return queue.getSince(owner.tenantId, owner.userId, savedAt ?: Long.MAX_VALUE).mapNotNull { it.canonicalEvent() }
            .filter { (projectId == null || it.project_id == projectId) && (equipmentId == null || it.equipment_id == equipmentId) }
    }

    companion object {
        /** Older packing lists would mislead more than they help. */
        val MAX_AGE: Long = TimeUnit.DAYS.toMillis(14)
        /** Raise when a kept type changes in a way older answers cannot be read with. */
        private const val FORMAT = 1
    }
}

internal inline fun <reified T> typeOf(): Type = object : TypeToken<T>() {}.type
