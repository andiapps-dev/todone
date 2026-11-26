package com.andiapps.todonevoice

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** Asked for: tell apart, by buzz or sound, a sentence that went straight in from one that went to review. */
class SignalTest {
    @Test fun eachEndingHasItsOwnSignal() {
        assertEquals(Signal.ADDED, VoiceResult("Added.", 1, 0, 0).signal)
        assertEquals(Signal.REVIEW, VoiceResult("Added, check it.", 1, 0, 0, review = true).signal)
        assertEquals(Signal.SAVED, VoiceResult("No connection.", 0, 1, 0).signal)
        assertEquals(Signal.FAILED, VoiceResult("Refused.", 0, 0, 1).signal)
        assertEquals(Signal.FAILED, VoiceResult("There was nothing to add.", 0, 0, 0).signal)
    }

    @Test fun noTwoSignalsFeelOrLookAlike() {
        assertEquals(Signal.values().size, Signal.values().map { it.pattern.toList() }.toSet().size)
        assertEquals(Signal.values().size, Signal.values().map { it.mark }.toSet().size)
    }

    @Test fun theWatchIsToldWhichItWas() {
        assertEquals("REVIEW", ackFor(VoiceResult("x", 1, 0, 0, review = true)).signal)
        assertEquals(Signal.REVIEW, Signal.from("REVIEW", true))
    }

    @Test fun anOlderPhoneAppThatSendsNoSignalStillGetsABuzz() {
        assertEquals(Signal.ADDED, Signal.from(null, true))
        assertEquals(Signal.FAILED, Signal.from(null, false))
    }

    @Test fun theServersReviewFlagReachesTheResult() {
        val outbox = VoiceAdder(Outbox(MemoryStore()), send = { AddResult(Outcome.ADDED, "m", review = true) })
        assertEquals(Signal.REVIEW, outbox.add("add paint to garage", "Inbox").signal)
    }

    // Asked for: the watch should close itself after adding, not stay up.
    @Test fun theWatchClosesAfterAnAddAndStaysWhenNothingWasAdded() {
        assertEquals(2_000L, closeAfterMs(Signal.ADDED))
        assertTrue(closeAfterMs(Signal.REVIEW)!! > closeAfterMs(Signal.ADDED)!!)
        assertTrue(closeAfterMs(Signal.SAVED)!! > closeAfterMs(Signal.ADDED)!!)
        assertEquals(null, closeAfterMs(Signal.FAILED))
    }

    // Asked for: no sound switch on the watch. Its screen is the answer, "Add task" and the version.
    @Test fun theWatchScreenHasNoSoundSwitch() {
        val screen = File("../wear/src/main/kotlin/com/andiapps/todonevoice/wear/WearMainActivity.kt").readText()
        assertTrue(!screen.contains("Sound") && !screen.contains("sound"))
        assertEquals(1, Regex("Button\\(").findAll(screen).count())
    }

    @Test fun bothAppsAreAllowedToVibrate() {
        for (m in listOf("src/main/AndroidManifest.xml", "../wear/src/main/AndroidManifest.xml")) {
            assertTrue(m, File(m).readText().contains("android.permission.VIBRATE"))
        }
    }
}
