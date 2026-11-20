package com.andiapps.todonevoice

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import java.util.concurrent.TimeUnit

/** A warning to show: something said on this phone or the watch has not reached ToDone. */
data class StuckNote(val title: String, val text: String)

/** How long items may wait for a connection before it is worth telling someone (a short drop-out is normal). */
const val STUCK_AFTER_MS = 2 * 60 * 60 * 1000L

/**
 * When to warn. Nothing waiting: never. The connection code was refused: at once, because waiting will not fix
 * it. Otherwise only once something has been waiting a couple of hours (tunnels and lifts are not worth a ping).
 */
fun stuckNote(items: List<PendingItem>, why: Outcome?, now: Long): StuckNote? {
    if (items.isEmpty()) return null
    val n = items.size
    val things = if (n == 1) "1 item is" else "$n items are"
    if (why == Outcome.AUTH) {
        return StuckNote("ToDone Voice needs a new connection code", "$things waiting. Open the app, go to Admin and enter a new code.")
    }
    val oldest = items.mapNotNull { it.at.takeIf { t -> t > 0 } }.minOrNull() ?: return null
    val hours = (now - oldest) / (60 * 60 * 1000L)
    if (now - oldest < STUCK_AFTER_MS) return null
    return StuckNote("Some of what you said hasn't reached ToDone", "$things waiting, the oldest for $hours hours. Check your connection or the ToDone address in Admin.")
}

/** Shows or clears the warning, and remembers why sending stopped. */
object StuckNotifier {
    private const val CHANNEL = "todone_stuck"
    private const val ID = 7
    private const val WORK = "todone-stuck-check"

    fun remember(ctx: Context, why: Outcome?) {
        ctx.getSharedPreferences("todone_state", Context.MODE_PRIVATE).edit().putString("stuck", why?.name ?: "").apply()
    }

    private fun why(ctx: Context): Outcome? =
        ctx.getSharedPreferences("todone_state", Context.MODE_PRIVATE).getString("stuck", "").let { s -> Outcome.entries.firstOrNull { it.name == s } }

    fun update(ctx: Context) {
        val app = ctx.applicationContext
        val items = Outbox(PrefsStore(app)).all()
        val nm = app.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        val note = stuckNote(items, why(app), System.currentTimeMillis())
        if (items.isNotEmpty()) schedulePeriodicCheck(app) else WorkManager.getInstance(app).cancelUniqueWork(WORK)
        if (note == null) { nm.cancel(ID); return }
        if (Build.VERSION.SDK_INT >= 33 && app.checkSelfPermission("android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED) return
        if (Build.VERSION.SDK_INT >= 26) {
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "Items that could not be sent", NotificationManager.IMPORTANCE_DEFAULT))
        }
        val open = app.packageManager.getLaunchIntentForPackage(app.packageName)
        val tap = open?.let { PendingIntent.getActivity(app, 0, it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT) }
        val b = if (Build.VERSION.SDK_INT >= 26) android.app.Notification.Builder(app, CHANNEL) else @Suppress("DEPRECATION") android.app.Notification.Builder(app)
        nm.notify(ID, b.setSmallIcon(android.R.drawable.stat_notify_error).setContentTitle(note.title).setContentText(note.text)
            .setStyle(android.app.Notification.BigTextStyle().bigText(note.text)).setContentIntent(tap).setAutoCancel(true).build())
    }

    /** While anything is waiting, look again every hour even with no connection (the sending job only runs online). */
    private fun schedulePeriodicCheck(app: Context) {
        val req = PeriodicWorkRequestBuilder<StuckWorker>(1, TimeUnit.HOURS).setConstraints(Constraints.NONE).build()
        WorkManager.getInstance(app).enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.KEEP, req)
    }
}

class StuckWorker(ctx: Context, params: WorkerParameters) : Worker(ctx, params) {
    override fun doWork(): Result {
        StuckNotifier.update(applicationContext)
        return Result.success()
    }
}
