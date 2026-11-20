package com.andiapps.todonevoice

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class HistoryTest {
    @Test fun keepsNewestFirstAndCapsTheLength() {
        var t = 0L
        val h = History(MemoryStore(), now = { ++t })
        repeat(History.MAX + 5) { h.add(VoiceAdder.Kind.ADDED, "item $it", "ok") }
        val all = h.all()
        assertEquals(History.MAX, all.size)
        assertEquals("item ${History.MAX + 4}", all.first().text)
    }

    @Test fun clearEmptiesIt() {
        val h = History(MemoryStore())
        h.add(VoiceAdder.Kind.QUEUED, "milk", "saved")
        h.clear()
        assertEquals(0, h.all().size)
    }

    @Test fun addressesAreTidiedAndBadOnesRefused() {
        assertEquals("https://todone.example.org", normalizeServer("  todone.example.org/ "))
        assertEquals("http://192.168.1.5:8080", normalizeServer("http://192.168.1.5:8080"))
        assertNull(normalizeServer(""))
        assertNull(normalizeServer("two words"))
        assertNull(normalizeServer("javascript://x"))
        assertNull(normalizeServer("https://user:pw@host"))
    }

    @Test fun theAdderReportsWhatHappenedToEachSentence() {
        val seen = mutableListOf<VoiceAdder.Kind>()
        val answers = ArrayDeque(listOf(Outcome.RETRY, Outcome.ADDED, Outcome.REJECTED))
        val outbox = Outbox(MemoryStore())
        val a = VoiceAdder(outbox, send = { AddResult(answers.removeFirst(), "m") }, record = { k, _, _ -> seen += k })
        a.add("one", "Inbox")       // cannot send: kept
        a.add("two", "Inbox")       // sends the waiting one first (ADDED), then "two" is REJECTED
        assertEquals(listOf(VoiceAdder.Kind.QUEUED, VoiceAdder.Kind.SENT_LATER, VoiceAdder.Kind.REFUSED), seen)
    }
}
