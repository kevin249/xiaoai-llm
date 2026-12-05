package cn.xiaoseek.x08e;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.os.SystemClock;
import android.util.Log;

/** Wait for the launcher's silent command handler to return. Audio completion is
 * independently confirmed by the voice client before it releases the volume. */
public final class QuietNativeReply extends Activity {
  private static final int QUIET = 1;
  private String turn;

  @Override protected void onCreate(Bundle savedState) {
    super.onCreate(savedState);
    turn = getIntent().getStringExtra("turn");
    if (turn == null || !turn.matches("[a-fA-F0-9]{32}")) { finish(); return; }
    if (savedState != null) return;
    if (SystemClock.elapsedRealtime() - getIntent().getLongExtra("issued", 0) > 1500) {
      finishCommand(false);
      return;
    }
    Intent command = new Intent("com.xiaomi.micolauncher.UBUS");
    command.setClassName("com.xiaomi.micolauncher",
        "com.xiaomi.micolauncher.common.schema.SchemaActivity");
    command.addFlags(Intent.FLAG_ACTIVITY_NO_ANIMATION);
    command.putExtra("path", "mibrain");
    command.putExtra("method", "ai_service");
    command.putExtra("payload", "{\"nlp\":true,\"tts\":false,\"nlp_text\":\"退出当前对话\"}");
    try { startActivityForResult(command, QUIET); }
    catch (RuntimeException e) { finishCommand(false); }
  }

  @Override protected void onActivityResult(int code, int result, Intent data) {
    super.onActivityResult(code, result, data);
    if (code == QUIET) finishCommand(true);
  }

  private void finishCommand(boolean returned) {
    Log.i(Bridge.TAG, (returned ? "DIALOG_QUIET_RETURNED " : "DIALOG_QUIET_FAILED ") + turn);
    finish();
    overridePendingTransition(0, 0);
  }
}
