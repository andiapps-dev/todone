package com.andiapps.todonevoice

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the phone tells the watch, for each way a sentence can end. */
class RelayTest {
    @Test fun aSentenceThePhoneHasSafeIsOkEvenIfItIsOnlyKeptForLater() {
        val sent = ackFor(VoiceResult("Added 3 items (milk; eggs; bread) to Groceries.", 1, 0, 0))
        assertTrue(sent.ok)
        assertEquals("Added 3 items (milk; eggs; bread) to Groceries.", sent.message)

        val kept = ackFor(VoiceResult("No connection: saved here, to be added when you're online.", 0, 1, 0))
        assertTrue("kept on the phone is safe: the watch can stop worrying", kept.ok)
    }

    @Test fun aRefusalIsNotOk() {
        val refused = ackFor(VoiceResult("ToDone refused that: there was nothing to add", 0, 0, 1))
        assertFalse(refused.ok)
        assertTrue(refused.message.startsWith("ToDone refused that"))
    }

    @Test fun theTwoDirectionsCannotBeMistakenForEachOther() {
        // A listener for "say" must never fire on an "ack" and vice versa.
        assertFalse(RelayPaths.ACK.startsWith(RelayPaths.SAY))
        assertFalse(RelayPaths.SAY.startsWith(RelayPaths.ACK))
        assertTrue("/todone/say/abc".startsWith(RelayPaths.SAY))
        assertEquals("abc", "/todone/say/abc".removePrefix(RelayPaths.SAY))
    }
}
