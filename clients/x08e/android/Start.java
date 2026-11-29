// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.x08e;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;

/** Exposes the client in the X08E system's per-app background settings. */
public final class Start extends Activity {
  @Override
  protected void onCreate(Bundle state) {
    super.onCreate(state);
    startForegroundService(new Intent(this, Bridge.class));
    finish();
  }
}
