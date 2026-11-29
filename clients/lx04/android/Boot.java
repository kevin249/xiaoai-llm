// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.lx04;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.app.ActivityOptions;
import android.util.Log;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;

public final class Boot extends BroadcastReceiver {
  @Override
  public void onReceive(Context context, Intent intent) {
    if (Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())
        || Intent.ACTION_MY_PACKAGE_REPLACED.equals(intent.getAction())) {
      android.util.Log.i(Bridge.TAG, "starting voice service after " + intent.getAction());
      context.startForegroundService(new Intent(context, Bridge.class));
      // The stock receiver may be reclaimed before it publishes the saved choices.
      // The vendor settings activity reapplies them on start, including unchecked entries.
      if ("LX04".equalsIgnoreCase(android.os.Build.MODEL)) {
        Intent settings = new Intent("com.mediatek.runningboosterapp_ENTRANCE")
            .setPackage("com.mediatek.duraspeed")
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT
                | Intent.FLAG_ACTIVITY_MULTIPLE_TASK | Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS
                | Intent.FLAG_ACTIVITY_NO_HISTORY);
        try {
          context.startActivity(settings, ActivityOptions.makeTaskLaunchBehind().toBundle());
          Log.i(Bridge.TAG, "requested saved background permissions from DuraSpeed");
          // The single-task vendor activity can ignore launch-behind on the speaker firmware.
          // Return to the speaker home only if that activity still owns the foreground.
          new android.os.Handler(android.os.Looper.getMainLooper()).postDelayed(
              () -> new Thread(() -> leaveSettings(context), "duraspeed-return").start(), 2500);
        } catch (RuntimeException e) {
          Log.w(Bridge.TAG, "DuraSpeed settings unavailable: " + e.getClass().getSimpleName());
        }
      }
    }
  }

  private static void leaveSettings(Context context) {
    try {
      Process reader = new ProcessBuilder("/system/bin/logcat", "-b", "events", "-d", "-t",
          "500", "-v", "raw", "-s", "am_set_resumed_activity:I").start();
      String last = "";
      try (BufferedReader r = new BufferedReader(
          new InputStreamReader(reader.getInputStream(), StandardCharsets.UTF_8))) {
        String line;
        while ((line = r.readLine()) != null) {
          if (line.startsWith("[0,")) last = line;
        }
      }
      if (reader.waitFor() == 0 && last.startsWith("[0,com.mediatek.duraspeed/")) {
        context.startActivity(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        Log.i(Bridge.TAG, "returned to speaker home after loading background permissions");
      }
    } catch (Exception e) {
      Log.w(Bridge.TAG, "could not check settings foreground: " + e.getClass().getSimpleName());
    }
  }
}
