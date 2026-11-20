package com.andiapps.todonevoice.wear

import android.os.Bundle
import android.os.VibrationEffect
import android.os.Vibrator
import android.view.Gravity
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import com.andiapps.todonevoice.Prefs
import com.andiapps.todonevoice.Speech
import com.andiapps.todonevoice.VoiceAdder
import com.google.android.gms.wearable.Wearable
import kotlin.concurrent.thread

/** Opens listening at once; say the task; it is added to ToDone. A button listens again. */
class WearMainActivity : ComponentActivity() {
    private lateinit var status: TextView

    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null) show("Didn't catch that.") else add(words)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        status = TextView(this).apply { textSize = 15f; gravity = Gravity.CENTER; text = "" }
        val again = Button(this).apply { text = "🎤 Add task"; setOnClickListener { listen() } }
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(24, 24, 24, 24)
            addView(status)
            addView(again)
        })
        // If the app was installed after the phone saved its settings, fetch them once.
        Wearable.getDataClient(this).dataItems.addOnSuccessListener { buf ->
            try {
                for (item in buf) if (item.uri.path == DataLayerListenerService.PATH) DataLayerListenerService.store(this, item)
            } finally {
                buf.release()
            }
        }
        if (savedInstanceState == null) listen()
    }

    private fun listen() {
        if (!Prefs.load(this).ready) {
            show("Open ToDone Voice on the phone and press Save.")
            return
        }
        try { speak.launch(Speech.intent()) } catch (e: Exception) { show("No speech recognizer on this watch.") }
    }

    private fun show(t: String) = runOnUiThread { status.text = t }

    private fun add(words: String) {
        show("Adding “$words”…")
        val cfg = Prefs.load(this)
        val adder = VoiceAdder.forContext(applicationContext)
        thread {
            val r = adder.add(words, cfg.list)
            show(r.message)
            if (r.added > 0 || r.queued > 0) buzz() // saved either way: on the server, or here until online
        }
    }

    private fun buzz() {
        (getSystemService(VIBRATOR_SERVICE) as? Vibrator)?.vibrate(VibrationEffect.createOneShot(80, VibrationEffect.DEFAULT_AMPLITUDE))
    }
}
