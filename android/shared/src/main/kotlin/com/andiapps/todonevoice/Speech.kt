package com.andiapps.todonevoice

import android.content.Intent
import android.os.Build
import android.speech.RecognizerIntent

/** The system's speech recognizer: it shows its own "listening" screen and returns the words. */
object Speech {
    fun intent(prompt: String = "What do you need to do?"): Intent {
        val i = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            .putExtra(RecognizerIntent.EXTRA_PROMPT, prompt)
        // Ask for punctuation: without it "paper towel, toilet paper" arrives with no comma and cannot be told
        // from one item. Android 13+ recognizers can add commas and capitals; older ones ignore the request.
        if (Build.VERSION.SDK_INT >= 33) {
            i.putExtra(RecognizerIntent.EXTRA_ENABLE_FORMATTING, RecognizerIntent.FORMATTING_OPTIMIZE_QUALITY)
        }
        return i
    }

    /** The most likely transcription, or null if nothing was heard. */
    fun heard(data: Intent?): String? =
        data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.takeIf { it.isNotBlank() }
}
