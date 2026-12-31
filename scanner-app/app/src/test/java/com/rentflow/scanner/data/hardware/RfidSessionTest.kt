package com.rentflow.scanner.data.hardware

import org.junit.Assert.*
import org.junit.Test

class RfidSessionTest {
    private val calls = mutableListOf<String>(); private var answers = true; private var failures = 0
    private val queue = ArrayDeque<Runnable>()
    private val session = RfidSession(object : RfidLink {
        override fun connect(): Boolean { calls += "connect"; return answers }
        override fun startRead() { calls += "start" }
        override fun stopRead() { calls += "stop" }
        override fun disconnect() { calls += "disconnect" }
    }, { queue += it }) { failures++ }
    private fun work() { while (queue.isNotEmpty()) queue.removeFirst().run() }

    @Test fun `prepared module reads at once and connects only once`() {
        session.prepare(); work(); session.start(); assertEquals(listOf("connect"), calls)
        work(); session.start(); work(); assertEquals(listOf("connect", "start"), calls)
        session.stop(); work(); session.start(); work()
        assertEquals(listOf("connect", "start", "stop", "start"), calls)
    }
    @Test fun `released trigger during power up never starts reading`() {
        session.start(); session.stop(); work(); assertFalse("start" in calls)
    }
    @Test fun `continues rounds only while wanted`() {
        session.start(); work(); session.roundEnded(); work(); assertEquals(2, calls.count { it == "start" })
        session.stop(); work(); session.roundEnded(); work(); assertEquals(2, calls.count { it == "start" })
    }
    @Test fun `silent module is reported and tried again`() {
        answers = false; session.start(); work(); assertEquals(1, failures); assertFalse(session.wanted)
        answers = true; session.start(); work(); assertEquals(listOf("connect", "connect", "start"), calls)
    }
    @Test fun `close stops and disconnects and the next use connects again`() {
        session.start(); work(); session.close(); work(); assertEquals(listOf("connect", "start", "stop", "disconnect"), calls)
        session.prepare(); work(); assertEquals("connect", calls.last())
    }
}
