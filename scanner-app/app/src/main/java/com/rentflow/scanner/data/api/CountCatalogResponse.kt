package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import java.lang.reflect.Type

data class CountArticleDto(val id: String, val tenant_id: String, val name: String, val barcode: String = "", val loan: Boolean = false)
@JsonAdapter(CountCatalogResponseAdapter::class)
data class CountCatalogResponse(val data: List<CountArticleDto>?, val meta: PageMeta)

class CountCatalogResponseAdapter : JsonDeserializer<CountCatalogResponse> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CountCatalogResponse {
        val o = json.asJsonObject
        require(o.has("data") && o.has("meta")) { text(R.string.incomplete_item_list) }
        val rows = if (o["data"].isJsonNull) null else o["data"].asJsonArray.map { value ->
            val item = value.asJsonObject
            fun text(key: String): String {
                val field = item[key] ?: error(text(R.string.item_field_missing, key))
                require(field.isJsonPrimitive && field.asJsonPrimitive.isString)
                return field.asString
            }
            CountArticleDto(text("id"), text("tenant_id"), text("name"), text("barcode"), item["loan"]?.isJsonObject == true)
        }
        return CountCatalogResponse(rows, context.deserialize(o["meta"], PageMeta::class.java))
    }
}
