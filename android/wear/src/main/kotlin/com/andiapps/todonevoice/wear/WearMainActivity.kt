package com.andiapps.todonevoice.wear

import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import com.andiapps.todonevoice.Cues
import com.andiapps.todonevoice.RelayPaths
import com.andiapps.todonevoice.Signal
import com.andiapps.todonevoice.Speech
import com.andiapps.todonevoice.closeAfterMs
import com.google.android.gms.wearable.DataClient
import com.google.android.gms.wearable.DataEvent
import com.google.android.gms.wearable.DataEventBuffer
import com.google.android.gms.wearable.DataMapItem
import com.google.android.gms.wearable.PutDataMapRequest
import com.google.android.gms.wearable.Wearable
import java.util.UUID

/**
 * Opens listening at once; say the task; it goes to the phone over Bluetooth, and the phone adds it to ToDone and
 * answers. The watch needs no network and holds no server address or code (see RelayPaths in the shared code).
 */
class WearMainActivity : ComponentActivity(), DataClient.OnDataChangedListener {
    private lateinit var status: TextView
    private lateinit var screen: ScrollView
    private val data by lazy { Wearable.getDataClient(this) }
    private val handler = Handler(Looper.getMainLooper())
    private var waitingFor: String? = null

    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null) announce(Signal.FAILED, "Didn't catch that.") else send(words)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        status = TextView(this).apply { textSize = 15f; gravity = Gravity.CENTER; text = "" }
        val again = Button(this).apply { text = "🎤 Add task"; setOnClickListener { listen() } }
        val prefs = getSharedPreferences("watch", MODE_PRIVATE)
        val column = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(24, 40, 24, 40)
            addView(status)
            addView(again)
            addView(TextView(this@WearMainActivity).apply { textSize = 10f; gravity = Gravity.CENTER; alpha = 0.6f; text = "ToDone v" + version() })
        }
        // Scrolls, so a long answer is never pushed off the top of a small round screen.
        screen = ScrollView(this).apply { isFillViewport = true; addView(column) }
        setContentView(screen)
        if (savedInstanceState == null) listen()
    }

    private fun version(): String = try { packageManager.getPackageInfo(packageName, 0).versionName ?: "?" } catch (e: Exception) { "?" }

    override fun onResume() {
        super.onResume()
        data.addListener(this)
        // Answers that came while this screen was closed are not needed any more.
        data.dataItems.addOnSuccessListener { buf ->
            try {
                for (item in buf) if (item.uri.path?.startsWith(RelayPaths.ACK) == true && item.uri.lastPathSegment != waitingFor) data.deleteDataItems(item.uri)
            } finally {
                buf.release()
            }
        }
    }

    override fun onPause() {
        data.removeListener(this)
        super.onPause()
    }

    private fun listen() {
        closeIn(null) // not while you are speaking
        try { speak.launch(Speech.intent()) } catch (e: Exception) { show("No speech recognizer on this watch.") }
    }

    private fun show(t: String) = runOnUiThread { status.text = t; screen.scrollTo(0, 0) }

    /** Say how it ended: the mark and words on screen, and a buzz of its own. */
    private fun announce(signal: Signal, t: String) = runOnUiThread {
        status.text = "${signal.mark} $t"
        screen.scrollTo(0, 0) // the answer is what to see
        Cues.play(applicationContext, signal)
        closeIn(closeAfterMs(signal))
    }

    private val close = Runnable { finish() }

    /** Close by itself once the answer has been seen; with null, stay. */
    private fun closeIn(ms: Long?) {
        handler.removeCallbacks(close)
        if (ms != null) handler.postDelayed(close, ms)
    }

    /** The Action button pressed again while the last answer is still up: listen for the next thing. */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        listen()
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    /** The phone has not answered yet: buzz "saved" once, however many ways that is found out. */
    private var toldSaved: String? = null
    private fun saved(id: String, t: String) {
        if (toldSaved == id) show("${Signal.SAVED.mark} $t") else { toldSaved = id; announce(Signal.SAVED, t) }
    }

    /** Hand the sentence to the phone. The Data Layer keeps it until the phone can take it, even if it is out of range now. */
    private fun send(words: String) {
        val id = UUID.randomUUID().toString()
        waitingFor = id
        data.putDataItem(
            PutDataMapRequest.create(RelayPaths.SAY + id).apply {
                dataMap.putString("text", words)
                dataMap.putLong("at", System.currentTimeMillis())
            }.asPutDataRequest().setUrgent(),
        ).addOnFailureListener { announce(Signal.FAILED, "Could not hand that to the phone. Try again.") }
        show("Sent to your phone…")
        Wearable.getNodeClient(this).connectedNodes.addOnSuccessListener { nodes ->
            if (nodes.isEmpty() && waitingFor == id) saved(id, "Your phone is not connected right now. Saved: it will be added when it is.")
        }
        handler.postDelayed({
            if (waitingFor == id) saved(id, "Sent. It will be added as soon as your phone has it.")
        }, 20_000)
    }

    override fun onDataChanged(events: DataEventBuffer) {
        for (e in events) {
            if (e.type != DataEvent.TYPE_CHANGED) continue
            val uri = e.dataItem.uri
            if (uri.path?.startsWith(RelayPaths.ACK) != true) continue
            val map = DataMapItem.fromDataItem(e.dataItem).dataMap
            val ok = map.getBoolean("ok")
            val message = map.getString("message") ?: ""
            val signal = Signal.from(map.getString("signal"), ok)
            data.deleteDataItems(uri)
            if (uri.lastPathSegment == waitingFor) {
                waitingFor = null
                announce(signal, message)
            }
        }
    }
}
