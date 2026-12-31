package com.rentflow.scanner.ui.components

import org.junit.Assert.assertEquals
import org.junit.Test

class DigitsOnlyTest {
    @Test fun `keeps whole numbers and drops stray keys`() {
        assertEquals("4", digitsOnly("4 .")); assertEquals("12", digitsOnly("-1,2")); assertEquals("", digitsOnly(" "))
    }
}
