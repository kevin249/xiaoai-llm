// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.x08e;

import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.util.Log;
import java.util.concurrent.TimeUnit;

public final class RecoveryJob extends JobService {
  static final int JOB_ID = 808;

  static void schedule(Context context) {
    JobScheduler scheduler = context.getSystemService(JobScheduler.class);
    if (scheduler.getPendingJob(JOB_ID) != null) return;
    JobInfo job =
        new JobInfo.Builder(JOB_ID, new ComponentName(context, RecoveryJob.class))
            .setPersisted(true)
            .setPeriodic(TimeUnit.MINUTES.toMillis(15))
            .build();
    if (scheduler.schedule(job) != JobScheduler.RESULT_SUCCESS)
      Log.w(Bridge.TAG, "system could not schedule service recovery");
  }

  @Override
  public boolean onStartJob(JobParameters params) {
    startForegroundService(new Intent(this, Bridge.class));
    return false;
  }

  @Override
  public boolean onStopJob(JobParameters params) {
    return false;
  }
}
