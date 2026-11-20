package com.andiapps.todonevoice.wear

import android.app.Service
import android.content.Intent
import android.os.IBinder
import android.util.Log

/**
 * Started by the watch when the Action button gesture mapped to it in install-wear.sh (any gesture; it acts on the single press)
 * happens. It just opens the ToDone watch app, which starts listening at once. Same trick as
 * health-tracker's ActionButtonService: the system starts this service by component name, and the
 * SYSTEM_ALERT_WINDOW App Op (granted by install-wear.sh) lets it start an activity from the background.
 */
class ActionButtonService : Service() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // One setting carries every gesture. Measured on the watch: a single press sends 0,1,2 (2 = single
        // press, what health-tracker acts on); a double press sends 0,1,0,5,1 (5 = double press). Only 2 (single press) opens the app.
        val event = intent?.getIntExtra("ACTION_KEY_EVENT", -1) ?: -1
        Log.i(TAG, "Action button event: $event")
        if (event != SINGLE_PRESS) {
            stopSelf(startId)
            return START_NOT_STICKY
        }
        try {
            val launch = packageManager.getLaunchIntentForPackage(packageName)
            if (launch != null) {
                launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                startActivity(launch)
            } else {
                Log.e(TAG, "No launch intent found")
            }
        } catch (e: Exception) {
            Log.e(TAG, "Launch failed", e)
        }
        stopSelf(startId)
        return START_NOT_STICKY
    }

    private companion object {
        const val TAG = "ToDoneActionButton"
        const val SINGLE_PRESS = 2
    }
}
