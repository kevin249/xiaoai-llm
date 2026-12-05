package cn.xiaoseek.x08e;

import android.content.Context;
import android.content.Intent;
import android.os.SystemClock;
import android.util.Log;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/** Leave a claimed stock skill only while Android still reports that exact card in front. */
final class RoomSkillCard {
  private static final String STOCK = "com.xiaomi.micolauncher";
  private static final String HOME = STOCK + "/.Launcher";
  private final Context ctx;
  private volatile long generation;

  RoomSkillCard(Context ctx) { this.ctx = ctx; }
  void cancel() { generation++; }

  boolean handle(String cmd) {
    if (cmd.equals("DIALOG_CARD_CANCEL")) { cancel(); return true; }
    if (!cmd.startsWith("DIALOG_END_CARD ")) return false;
    String[] a = cmd.split(" ");
    if (a.length != 4 || !a[1].matches("[0-9a-f]{1,8}") ||
        !a[2].matches("[0-9]{1,9}") || !supported(a[3])) return true;
    long seq = ++generation;
    String token = Long.toString(Long.parseLong(a[1], 16));
    new Thread(() -> leaveWhenForeground(seq, token, a[2], a[3]), "owned-skill-card").start();
    return true;
  }

  private void leaveWhenForeground(long seq, String token, String task, String name) {
    long deadline = SystemClock.elapsedRealtime() + 3000;
    String since = new SimpleDateFormat("MM-dd HH:mm:ss.SSS", Locale.US)
        .format(new Date(System.currentTimeMillis() - 6500));
    try {
      while (seq == generation && SystemClock.elapsedRealtime() < deadline) {
        if (foreground(since, token, task, name) && seq == generation) {
          Intent i = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME);
          i.setClassName(STOCK, STOCK + ".Launcher");
          i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP
              | Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_NO_ANIMATION);
          ctx.startActivity(i);
          Log.i(Bridge.TAG, "dialog requested close of foreground native skill card");
          return;
        }
        SystemClock.sleep(80);
      }
    } catch (Exception e) { Log.w(Bridge.TAG, "dialog skill lifecycle unavailable: " + e.getClass().getSimpleName()); }
    Log.i(Bridge.TAG, "dialog did not close unconfirmed skill card");
  }

  static boolean supported(String s) {
    return s.equals(STOCK+"/.common.CommonSkillFragmentActivity") ||
        s.equals(STOCK+"/.common.player.view.ScrollTextActivity") ||
        s.equals(STOCK+"/.skills.ancientpoem.AncientPoemActivity");
  }

  private static boolean foreground(String since, String token, String task, String name) throws IOException {
    Process p = new ProcessBuilder("/system/bin/logcat", "-b", "events", "-d", "-T", since,
        "-v", "brief", "am_create_activity:I", "am_restart_activity:I", "am_resume_activity:I",
        "am_set_resumed_activity:I", "am_on_resume_called:I", "am_pause_activity:I",
        "am_new_intent:I", "am_finish_activity:I", "am_destroy_activity:I", "*:S").start();
    try (BufferedReader r = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
      return matches(r, token, task, name);
    } finally { p.destroy(); }
  }

  static boolean matches(BufferedReader r, String token, String task, String name) throws IOException {
    if (!supported(name)) return false;
    String full = name.replace("/.", ".");
    boolean created=false, fromHome=false, sameInstance=false, focused=false, resumed=false;
    String line;
    while ((line=r.readLine()) != null) {
      int slash=line.indexOf('/'), paren=line.indexOf('('), payload=line.indexOf("): [");
      if (slash<0 || paren<=slash || payload<0 || !line.endsWith("]")) continue;
      String event=line.substring(slash+1,paren).trim();
      String[] f=line.substring(payload+4,line.length()-1).split(",");
      if (f.length<2 || !f[0].equals("0")) continue;
      boolean exact=f.length>=4 && token.equals(f[1]) && task.equals(f[2]) && name.equals(f[3]);
      if (event.equals("am_create_activity")) {
        created=exact; fromHome=false; sameInstance=false; focused=false; resumed=false;
      } else if (created) {
        switch (event) {
          case "am_pause_activity":
            if(f.length>=3 && HOME.equals(f[2])) fromHome=true;
            else created=false;
            break;
          case "am_restart_activity": case "am_resume_activity":
            if(exact) sameInstance=true; else created=false;
            break;
          case "am_set_resumed_activity":
            if(name.equals(f[1])) focused=true; else created=false;
            break;
          case "am_on_resume_called":
            if(full.equals(f[1])) resumed=true; else created=false;
            break;
          case "am_finish_activity": case "am_destroy_activity":
            if(token.equals(f[1])) created=false;
            break;
          case "am_new_intent": created=false; break;
        }
      }
    }
    return created && fromHome && sameInstance && focused && resumed;
  }
}
