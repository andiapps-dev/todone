package com.andiapps.todonevoice

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** When the phone tells you that something you said has not reached ToDone. */
class StuckTest {
    private val hour = 60 * 60 * 1000L
    private fun item(at: Long) = PendingItem("id-$at", "milk", "Inbox", at)

    @Test fun nothingWaitingMeansNothingToSay() {
        assertNull(stuckNote(emptyList(), Outcome.AUTH, 10 * hour))
    }

    @Test fun aRefusedCodeIsReportedAtOnceBecauseWaitingWillNotFixIt() {
        val n = stuckNote(listOf(item(9 * hour)), Outcome.AUTH, 9 * hour + 1000)
        assertNotNull(n)
        assertTrue(n!!.title, n.title.contains("connection code"))
        assertTrue(n.text, n.text.contains("1 item is waiting"))
    }

    @Test fun aShortDropOutIsNotWorthAPing() {
        assertNull(stuckNote(listOf(item(1 * hour)), Outcome.RETRY, 1 * hour + 30 * 60 * 1000L))
    }

    @Test fun somethingWaitingForHoursIsReportedWithHowLong() {
        val n = stuckNote(listOf(item(1 * hour), item(2 * hour)), Outcome.RETRY, 5 * hour)
        assertNotNull(n)
        assertTrue(n!!.text, n.text.contains("2 items are waiting") && n.text.contains("4 hours"))
    }

    @Test fun itemsFromAnOlderVersionHaveNoTimeAndAreLeftAlone() {
        assertNull(stuckNote(listOf(PendingItem("a", "milk", "Inbox")), Outcome.RETRY, 99 * hour))
        assertEquals(0L, PendingItem("a", "milk", "Inbox").at)
    }

    @Test fun theQueueRemembersWhenAnItemWasKept() {
        val box = Outbox(MemoryStore())
        box.add(listOf(PendingItem("a", "milk", "Inbox", 12345L)))
        assertEquals(12345L, box.all().single().at)
    }

    @Test fun theAdderTellsWhatIsStuckAndGivesTheIdForUndo() {
        val states = mutableListOf<Pair<Int, Outcome?>>()
        val answers = ArrayDeque(listOf(Outcome.AUTH, Outcome.ADDED))
        val a = VoiceAdder(Outbox(MemoryStore()), send = { AddResult(answers.removeFirstOrNull() ?: Outcome.ADDED, "m") }, onState = { n, s -> states += n to s }, newId = { "sentence-1" }, clock = { 42L })
        val queued = a.add("milk", "Inbox")
        assertEquals(1 to Outcome.AUTH, states.last())
        assertEquals(0, queued.added)
        val sent = a.add("eggs", "Inbox") // the waiting one goes first, then this one
        assertEquals(1, sent.added)
        assertEquals("sentence-1", sent.id)
    }
}
