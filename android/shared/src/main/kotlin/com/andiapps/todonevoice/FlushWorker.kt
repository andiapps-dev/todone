package com.andiapps.todonevoice

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import java.util.concurrent.TimeUnit

/** Sends the items that were waiting for a connection, in the background, once the device is online. */
class FlushWorker(ctx: Context, params: WorkerParameters) : Worker(ctx, params) {
    override fun doWork(): Result {
        val r = VoiceAdder.forContext(applicationContext).flush()
        // A refused connection code cannot be fixed by retrying: stop, and the app sends them once it is replaced.
        return if (r.remaining == 0 || r.stuck == Outcome.AUTH) Result.success() else Result.retry() // else retried with a growing delay
    }

    companion object {
        fun schedule(ctx: Context) {
            val request = OneTimeWorkRequestBuilder<FlushWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(ctx.applicationContext).enqueueUniqueWork("todone-flush", ExistingWorkPolicy.KEEP, request)
        }
    }
}
