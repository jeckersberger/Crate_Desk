package com.rentflow.scanner.data.api

import com.google.gson.JsonParser.parseString
import org.junit.Assert.*
import org.junit.Test

class ManifestCoversTest {
    private val stock = """{"quantity_available":35,"quantity_in_transit":0,"locations":[{"id":"a","n":1}],"tag":null}"""
    private fun covers(manifest: String) = manifestCovers(parseString(manifest), parseString(stock))

    @Test fun `accepts fields a newer server adds at any depth`() {
        assertTrue(covers(stock))
        assertTrue(covers("""{"quantity_available":35,"quantity_held":0,"quantity_in_transit":0,"locations":[{"id":"a","n":1,"zone":"x"}],"tag":null}"""))
    }
    @Test fun `rejects changed, missing or additional entries of known data`() {
        assertFalse(covers(stock.replace("35", "36")))
        assertFalse(covers(stock.replace(""","tag":null""", "")))
        assertFalse(covers(stock.replace("""{"id":"a","n":1}""", """{"id":"a","n":1},{"id":"b","n":1}""")))
        assertFalse(covers(stock.replace("""[{"id":"a","n":1}]""", "[]")))
        assertFalse(covers(stock.replace("null", "\"AABB\"")))
    }
}
