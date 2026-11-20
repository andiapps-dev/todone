package com.andiapps.todonevoice.wear

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.VibrationEffect
import android.os.Vibrator
import android.view.Gravity
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import com.andiapps.todonevoice.RelayPaths
import com.andiapps.todonevoice.Speech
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
    private val data by lazy { Wearable.getDataClient(this) }
    private val handler = Handler(Looper.getMainLooper())
    private var waitingFor: String? = null

    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null) show("Didn't catch that.") else send(words)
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
            addView(TextView(this@WearMainActivity).apply { textSize = 10f; gravity = Gravity.CENTER; alpha = 0.6f; text = "ToDone v" + version() })
        })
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
        try { speak.launch(Speech.intent()) } catch (e: Exception) { show("No speech recognizer on this watch.") }
    }

    private fun show(t: String) = runOnUiThread { status.text = t }

    /** Hand the sentence to the phone. The Data Layer keeps it until the phone can take it, even if it is out of range now. */
    private fun send(words: String) {
        val id = UUID.randomUUID().toString()
        waitingFor = id
        data.putDataItem(
            PutDataMapRequest.create(RelayPaths.SAY + id).apply {
                dataMap.putString("text", words)
                dataMap.putLong("at", System.currentTimeMillis())
            }.asPutDataRequest().setUrgent(),
        ).addOnFailureListener { show("Could not hand that to the phone. Try again.") }
        show("Sent to your phone…")
        Wearable.getNodeClient(this).connectedNodes.addOnSuccessListener { nodes ->
            if (nodes.isEmpty() && waitingFor == id) show("Your phone is not connected right now. Saved: it will be added when it is.")
        }
        handler.postDelayed({
            if (waitingFor == id) show("Sent. It will be added as soon as your phone has it.")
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
            data.deleteDataItems(uri)
            if (uri.lastPathSegment == waitingFor) {
                waitingFor = null
                show(message)
                if (ok) buzz()
            }
        }
    }

    private fun buzz() {
        (getSystemService(VIBRATOR_SERVICE) as? Vibrator)?.vibrate(VibrationEffect.createOneShot(80, VibrationEffect.DEFAULT_AMPLITUDE))
    }
}
