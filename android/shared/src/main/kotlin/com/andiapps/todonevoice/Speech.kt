package com.andiapps.todonevoice

import android.content.Intent
import android.speech.RecognizerIntent

/** The system's speech recognizer: it shows its own "listening" screen and returns the words. */
object Speech {
    fun intent(prompt: String = "What do you need to do?"): Intent =
        Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            .putExtra(RecognizerIntent.EXTRA_PROMPT, prompt)

    /** The most likely transcription, or null if nothing was heard. */
    fun heard(data: Intent?): String? =
        data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.takeIf { it.isNotBlank() }
}
