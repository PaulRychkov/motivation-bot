package dev.rychkov.motivator

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context

class PhoneJob : JobService() {
    override fun onStartJob(params: JobParameters): Boolean {
        ChatReceiver.arm(applicationContext)
        ChatAlerts.ask(applicationContext)
        FocusCollector.ensure(applicationContext)
        PhoneCollector.collect(applicationContext, force = true, background = true) {
            BandFetch.run(applicationContext) { jobFinished(params, false) }
        }
        return true
    }

    override fun onStopJob(params: JobParameters) = false

    companion object {
        private const val ID = 1
        private const val EVERY_MS = 15L * 60 * 1000

        fun schedule(context: Context) {
            val jobs = context.getSystemService(JobScheduler::class.java)
            if (jobs.getPendingJob(ID) != null) return
            jobs.schedule(
                JobInfo.Builder(ID, ComponentName(context, PhoneJob::class.java))
                    .setPeriodic(EVERY_MS)
                    .setPersisted(true)
                    .build(),
            )
        }
    }
}
