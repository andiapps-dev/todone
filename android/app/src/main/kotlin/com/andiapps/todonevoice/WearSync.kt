package com.andiapps.todonevoice

import android.content.Context
import com.google.android.gms.wearable.PutDataMapRequest
import com.google.android.gms.wearable.Wearable

/** Copies the settings to the paired watch, so there is nothing to type on a watch. */
object WearSync {
    const val PATH = "/todone/config"

    fun push(ctx: Context, c: Config) {
        val req = PutDataMapRequest.create(PATH).apply {
            dataMap.putString("server", c.server)
            dataMap.putString("token", c.token)
            dataMap.putString("list", c.list)
            dataMap.putLong("savedAt", System.currentTimeMillis()) // an identical item is not re-sent
        }.asPutDataRequest().setUrgent()
        Wearable.getDataClient(ctx).putDataItem(req)
    }
}
