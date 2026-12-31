package com.rentflow.scanner.data.api

import com.google.gson.JsonDeserializationContext
import com.google.gson.JsonDeserializer
import com.google.gson.JsonElement
import com.google.gson.JsonParseException
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import java.lang.reflect.Type
import java.util.UUID

/** A malformed response must never authorize the unknown-tag assignment flow. */
class ResolvedEquipmentAdapter : JsonDeserializer<ResolvedEquipment> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): ResolvedEquipment {
        fun invalid(): Nothing = throw JsonParseException(text(R.string.invalid_lookup_response))
        if (!json.isJsonObject) invalid()
        val value = json.asJsonObject
        val found = value.get("found") ?: invalid()
        if (!found.isJsonPrimitive || !found.asJsonPrimitive.isBoolean) invalid()
        if (!found.asBoolean) return ResolvedEquipment(false)
        val equipment = value.get("equipment") ?: invalid()
        if (!equipment.isJsonObject) invalid()
        val id = equipment.asJsonObject.get("id") ?: invalid()
        if (!id.isJsonPrimitive || !id.asJsonPrimitive.isString) invalid()
        val parsed = try { UUID.fromString(id.asString) } catch (_: IllegalArgumentException) { invalid() }
        if (parsed == UUID(0, 0) || parsed.toString() != id.asString.lowercase()) invalid()
        return ResolvedEquipment(true, context.deserialize(equipment, EquipmentDto::class.java))
    }
}
