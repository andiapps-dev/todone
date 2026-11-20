package com.andiapps.todonevoice

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The send-or-keep-for-later logic, with a pretend server whose answers the test controls. */
class VoiceAdderTest {
    private val sent = mutableListOf<String>()            // sentences the "server" received, in order
    private val answers = ArrayDeque<Outcome>()           // what the next calls answer; empty = ADDED
    private var n = 0
    private val outbox = Outbox(MemoryStore())
    private var scheduled = 0

    private fun adder() = VoiceAdder(
        outbox,
        send = { item ->
            val o = answers.removeFirstOrNull() ?: Outcome.ADDED
            if (o == Outcome.ADDED) sent += item.text
            AddResult(o, "server says: ${item.text}")
        },
        scheduleFlush = { scheduled++ },
        newId = { "id-${++n}" },
    )

    @Test fun sendsTheSentenceAsSaidAndShowsTheServersWords() {
        val r = adder().add("  add milk, eggs and bread to groceries ", "Inbox")
        assertEquals(1, r.added)
        assertEquals("server says: add milk, eggs and bread to groceries", r.message)
        assertEquals(listOf("add milk, eggs and bread to groceries"), sent) // no splitting or routing on the device
        assertEquals(0, outbox.size)
        assertEquals(0, scheduled)
    }

    @Test fun keepsTheSentenceWhenThereIsNoConnection() {
        answers += Outcome.RETRY
        val r = adder().add("add milk to groceries", "Inbox")
        assertEquals(0, r.added)
        assertEquals(1, r.queued)
        assertEquals(listOf("add milk to groceries"), outbox.all().map { it.text })
        assertEquals("No connection: saved here, to be added when you're online.", r.message)
        assertEquals(1, scheduled)
        assertEquals(emptyList<String>(), sent)
    }

    @Test fun waitingSentencesGoBeforeNewOnesAndOrderIsKept() {
        answers += Outcome.RETRY
        adder().add("old thing", "Inbox")            // goes to the outbox
        val r = adder().add("new thing", "Inbox")     // flushes the old one first
        assertEquals(listOf("old thing", "new thing"), sent)
        assertEquals(0, outbox.size)
        assertEquals(1, r.added)
    }

    @Test fun newSentencesQueueBehindStuckOnesInsteadOfJumpingAhead() {
        answers += Outcome.RETRY
        adder().add("first", "Inbox")
        answers += Outcome.RETRY // still offline when the second add tries to flush
        val r = adder().add("second", "Inbox")
        assertEquals(listOf("first", "second"), outbox.all().map { it.text })
        assertEquals(0, r.added)
        assertEquals(emptyList<String>(), sent)
    }

    @Test fun anExpiredCodeKeepsTheSentenceAndSaysWhy() {
        answers += Outcome.AUTH
        val r = adder().add("milk", "Groceries")
        assertEquals(1, outbox.size)
        assertTrue(r.message, r.message.contains("connection code no longer works"))
    }

    @Test fun aRefusedSentenceIsNotKeptForever() {
        answers += Outcome.REJECTED
        val r = adder().add("milk", "Groceries")
        assertEquals(0, outbox.size)
        assertEquals(1, r.refused)
        assertTrue(r.message, r.message.startsWith("ToDone refused that"))
    }

    @Test fun flushSendsWhatWaitsAndStopsAtTheFirstProblem() {
        answers += Outcome.RETRY
        adder().add("a", "Inbox")
        answers += Outcome.RETRY
        adder().add("b", "Inbox")
        answers += Outcome.RETRY
        adder().add("c", "Inbox") // all three wait: a, b, c
        assertEquals(3, outbox.size)
        answers += Outcome.ADDED
        answers += Outcome.RETRY
        val f = adder().flush()
        assertEquals(1, f.sent)
        assertEquals(2, f.remaining)
        assertEquals(Outcome.RETRY, f.stuck)
        assertEquals(listOf("b", "c"), outbox.all().map { it.text })
    }

    @Test fun aRetryReusesTheSameIdSoTheServerCanRecognizeIt() {
        val ids = mutableListOf<String>()
        val o = Outbox(MemoryStore())
        val first = VoiceAdder(o, send = { ids += it.id; AddResult(Outcome.RETRY, "x") }, newId = { "fixed-id" })
        first.add("milk", "Inbox")
        first.flush()
        assertEquals(listOf("fixed-id", "fixed-id"), ids) // sent twice, same id
    }

    @Test fun aSentenceFromTheWatchKeepsTheIdTheWatchMadeAcrossEveryRetry() {
        // The watch makes the id, the phone sends it to the server and, if offline, resends it: one id all the way.
        val ids = mutableListOf<String>()
        val o = Outbox(MemoryStore())
        val a = VoiceAdder(o, send = { ids += it.id; AddResult(Outcome.RETRY, "x") })
        a.add("add milk to groceries", "Inbox", id = "from-the-watch")
        a.flush()
        assertEquals(listOf("from-the-watch", "from-the-watch"), ids)
        assertEquals(listOf("from-the-watch"), o.all().map { it.id })
    }

    @Test fun nothingSaidSendsNothing() {
        val r = adder().add("   ", "Inbox")
        assertEquals("There was nothing to add.", r.message)
        assertEquals(0, outbox.size)
        assertEquals(emptyList<String>(), sent)
    }

    @Test fun theOutboxKeepsEverythingItIsGivenAndReadsTheOldFormat() {
        val store = MemoryStore()
        val o = Outbox(store)
        o.add(listOf(PendingItem("1", "add a \"quoted\" thing to groceries", "Groceries"), PendingItem("2", "b", "Inbox")))
        assertEquals(listOf("add a \"quoted\" thing to groceries", "b"), o.all().map { it.text })
        assertEquals("Groceries", o.all()[0].list)
        o.remove("1")
        assertEquals(listOf("2"), o.all().map { it.id })
        // An earlier version stored "title"; waiting items from it must still be sent.
        store.write("""[{"id":"x","title":"old item","list":"Inbox"}]""")
        assertEquals("old item", Outbox(store).all()[0].text)
    }
}
