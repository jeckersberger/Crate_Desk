package com.rentflow.scanner.data.db

import androidx.room.Dao
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query

/** Last complete answer of the server, kept per server and account so that it can be shown without a connection. */
@Entity(tableName = "cached_answers", primaryKeys = ["scope", "name"])
data class CachedAnswerEntity(val scope: String, val name: String, val payload: String, val savedAt: Long)

@Dao
interface CachedAnswerDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun save(answer: CachedAnswerEntity)

    @Query("SELECT * FROM cached_answers WHERE scope = :scope AND name = :name AND savedAt >= :since")
    suspend fun find(scope: String, name: String, since: Long): CachedAnswerEntity?

    @Query("SELECT * FROM cached_answers WHERE scope = :scope AND name LIKE :prefix || '%' AND savedAt >= :since")
    suspend fun findAll(scope: String, prefix: String, since: Long): List<CachedAnswerEntity>

    @Query("DELETE FROM cached_answers WHERE savedAt < :before")
    suspend fun deleteOlderThan(before: Long)
}
