package com.andiapps.todonevoice.wear

import android.content.Context
import com.andiapps.todonevoice.Config
import com.andiapps.todonevoice.Prefs
import com.google.android.gms.wearable.DataEvent
import com.google.android.gms.wearable.DataEventBuffer
import com.google.android.gms.wearable.DataItem
import com.google.android.gms.wearable.DataMapItem
import com.google.android.gms.wearable.WearableListenerService

/** Keeps a local copy of the settings the phone app pushes (the UI reads that copy, never the Data Layer). */
class DataLayerListenerService : WearableListenerService() {
    override fun onDataChanged(events: DataEventBuffer) {
        for (e in events) {
            if (e.type == DataEvent.TYPE_CHANGED && e.dataItem.uri.path == PATH) store(this, e.dataItem)
        }
    }

    companion object {
        const val PATH = "/todone/config"

        fun store(ctx: Context, item: DataItem) {
            val m = DataMapItem.fromDataItem(item).dataMap
            Prefs.save(ctx, Config(m.getString("server") ?: "", m.getString("token") ?: "", m.getString("list") ?: "Inbox"))
        }
    }
}
