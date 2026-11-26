package com.andiapps.todonevoice

import android.content.Context
import android.os.VibrationEffect
import android.os.Vibrator

/**
 * How a spoken sentence ended, told apart without looking: each has its own buzz and mark. The web app uses the
 * same four, with sounds (web/src/lib/cue.ts).
 *
 *   added   it is in the list              one short buzz
 *   review  look in "Needs review"         two long
 *   saved   kept, to be sent later         one long
 *   failed  not added                      three quick
 */
enum class Signal(val mark: String, val pattern: LongArray) {
    ADDED("✓", longArrayOf(0, 90)),
    REVIEW("⚠", longArrayOf(0, 350, 180, 350)),
    SAVED("⏳", longArrayOf(0, 650)),
    FAILED("✕", longArrayOf(0, 80, 100, 80, 100, 80));

    companion object {
        /** From what the phone sent; an older phone app sends only whether it has the sentence safe. */
        fun from(name: String?, ok: Boolean): Signal = values().firstOrNull { it.name == name } ?: if (ok) ADDED else FAILED
    }
}

/** What a voice add came to. Anything refused or empty has failed; waiting beats added, as nothing is in the list yet. */
val VoiceResult.signal: Signal
    get() = when {
        refused > 0 -> Signal.FAILED
        queued > 0 -> Signal.SAVED
        added == 0 -> Signal.FAILED
        review -> Signal.REVIEW
        else -> Signal.ADDED
    }

/**
 * How long the watch shows the answer before closing itself, or null to stay: when nothing was added, it waits so that
 * you can try again. An answer that asks something of you stays up longer than a plain "added".
 */
fun closeAfterMs(signal: Signal): Long? = when (signal) {
    Signal.ADDED -> 2_000L
    Signal.REVIEW, Signal.SAVED -> 4_000L
    Signal.FAILED -> null
}

/** The buzz. A device without a vibrator simply stays quiet; the screen still says what happened. */
object Cues {
    fun play(ctx: Context, signal: Signal) {
        try {
            @Suppress("DEPRECATION")
            (ctx.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator)?.vibrate(VibrationEffect.createWaveform(signal.pattern, -1))
        } catch (e: Exception) {
            // no vibrator, or not allowed
        }
    }
}
