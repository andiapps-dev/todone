package com.andiapps.todonevoice

import com.google.android.gms.wearable.DataEvent
import com.google.android.gms.wearable.DataEventBuffer
import com.google.android.gms.wearable.DataMapItem
import com.google.android.gms.wearable.PutDataMapRequest
import com.google.android.gms.wearable.Wearable
import com.google.android.gms.wearable.WearableListenerService

/**
 * Receives what is said on the watch (over Bluetooth, even when this app is closed), adds it to ToDone exactly as
 * if it had been said here (so it is retried in the background if there is no connection), and answers the watch.
 */
class WatchRelayService : WearableListenerService() {
    override fun onDataChanged(events: DataEventBuffer) {
        val ctx = applicationContext
        val saved = Prefs.load(ctx)
        for (e in events) {
            if (e.type != DataEvent.TYPE_CHANGED) continue
            val uri = e.dataItem.uri
            val path = uri.path ?: continue
            if (!path.startsWith(RelayPaths.SAY)) continue
            val id = path.removePrefix(RelayPaths.SAY)
            val text = DataMapItem.fromDataItem(e.dataItem).dataMap.getString("text") ?: ""

            // This runs on a background thread and the service stays alive while it does, so a short network call is fine.
            val ack = ackFor(VoiceAdder.forContext(ctx).add(text, saved.list, id))
            val data = Wearable.getDataClient(ctx)
            data.putDataItem(
                PutDataMapRequest.create(RelayPaths.ACK + id).apply {
                    dataMap.putBoolean("ok", ack.ok)
                    dataMap.putString("message", ack.message)
                    dataMap.putString("signal", ack.signal)
                    dataMap.putLong("at", System.currentTimeMillis())
                }.asPutDataRequest().setUrgent(),
            )
            data.deleteDataItems(uri) // handled: do not see it again
        }
    }
}
