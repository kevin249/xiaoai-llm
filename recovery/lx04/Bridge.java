package cn.xiaoseek.lx04;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.os.Build;
import android.os.IBinder;
import android.os.SystemClock;
import android.util.Log;
import java.io.*;
import java.nio.charset.StandardCharsets;

/** Runs under the recovery APK's own UID, including when the voice APK is stopped. */
public final class Bridge extends Service {
  static final String TAG = "LX04Recovery";
  private volatile boolean running;
  private volatile Process child;

  @Override public void onCreate() {
    super.onCreate();
    getSystemService(NotificationManager.class).createNotificationChannel(
        new NotificationChannel("recovery", "LX04恢复服务", NotificationManager.IMPORTANCE_LOW));
    startForeground(1, new Notification.Builder(this, "recovery")
        .setSmallIcon(android.R.drawable.ic_menu_info_details)
        .setContentTitle("XiaoSeek LX04恢复").setContentText("局域网日志和启动服务").build());
    if (!"LX04".equalsIgnoreCase(Build.MODEL)) { stopSelf(); return; }
    RecoveryJob.schedule(this);
    running = true;
    new Thread(this::supervise, "room-recovery").start();
  }

  private void supervise() {
    File server = new File(getApplicationInfo().nativeLibraryDir, "libroom_recovery.so");
    while (running) {
      Process process = null;
      try {
        process = new ProcessBuilder(server.getPath(), new File(getFilesDir(), "recovery.json").getPath()).redirectErrorStream(true).start();
        child = process;
        if (!running) return;
        try (BufferedReader in = new BufferedReader(new InputStreamReader(
                 process.getInputStream(), StandardCharsets.UTF_8));
             BufferedWriter out = new BufferedWriter(new OutputStreamWriter(
                 process.getOutputStream(), StandardCharsets.UTF_8))) {
          String line;
          while ((line = in.readLine()) != null) {
            if (!line.equals("START_XIAOSEEK")) {
              if (line.equals("config unavailable")) Log.w(TAG, "recovery configuration unavailable or invalid");
              continue;
            }
            try {
              startActivity(new Intent(Intent.ACTION_MAIN)
                  .setClassName("cn.xiaoseek.lx04", "cn.xiaoseek.lx04.Start")
                  .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
              Log.i(TAG, "requested XiaoSeek start over Wi-Fi");
              out.write("OK\n");
            } catch (RuntimeException e) {
              Log.w(TAG, "XiaoSeek start failed: " + e.getClass().getSimpleName());
              out.write("ERROR\n");
            }
            out.flush();
          }
        }
      } catch (IOException e) {
        if (running) Log.w(TAG, "recovery server interrupted: " + e.getClass().getSimpleName());
      } finally {
        if (process != null) process.destroy();
        child = null;
      }
      if (running) SystemClock.sleep(10000);
    }
  }

  @Override public int onStartCommand(Intent intent, int flags, int id) { return START_STICKY; }
  @Override public IBinder onBind(Intent intent) { return null; }
  @Override public void onDestroy() {
    running = false;
    Process process = child;
    if (process != null) process.destroy();
    super.onDestroy();
  }
}
