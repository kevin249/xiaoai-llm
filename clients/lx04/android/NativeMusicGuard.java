// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.lx04;

import android.content.ComponentName;
import android.content.Context;
import android.media.browse.MediaBrowser;
import android.media.session.MediaController;
import android.media.session.PlaybackState;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Log;

/** Controls the stock music session independently of TTS and XiaoSeek's PCM player. */
final class NativeMusicGuard {
  private final MusicBlock block = new MusicBlock();
  private final Handler main = new Handler(Looper.getMainLooper());
  private final Context context;
  private MediaBrowser browser;
  private MediaController music;
  private boolean closed;
  private long lastPause;
  private final Runnable retry = this::connect;

  NativeMusicGuard(Context context) {
    this.context = context;
    block.stopped = context.getSharedPreferences("music", Context.MODE_PRIVATE)
        .getBoolean("userStopped", false);
  }

  void connect() {
    if (closed || browser != null) return;
    ComponentName service = new ComponentName("com.xiaomi.micolauncher",
        "com.xiaomi.micolauncher.skills.music.service.AudioPlayerService");
    browser = new MediaBrowser(context, service, new MediaBrowser.ConnectionCallback() {
      @Override public void onConnected() {
        try {
          music = new MediaController(context, browser.getSessionToken());
          music.registerCallback(callback, main);
          Log.i(Bridge.TAG, "native music session connected");
          if (protectedNow()) pause();
        } catch (RuntimeException ex) { reconnect(); }
      }
      @Override public void onConnectionFailed() { reconnect(); }
      @Override public void onConnectionSuspended() { reconnect(); }
    }, null);
    try { browser.connect(); } catch (RuntimeException ex) { reconnect(); }
  }

  private final MediaController.Callback callback = new MediaController.Callback() {
    @Override public void onSessionDestroyed() { reconnect(); }
    @Override public void onPlaybackStateChanged(PlaybackState state) {
      if (protectedNow() && active(state)) pause();
    }
  };

  private void disconnect() {
    if (music != null) music.unregisterCallback(callback);
    music = null;
    if (browser != null) browser.disconnect();
    browser = null;
  }

  private void reconnect() {
    disconnect();
    main.removeCallbacks(retry);
    if (!closed) main.postDelayed(retry, 2000);
  }

  private static boolean active(PlaybackState s) {
    return s != null && (s.getState() == PlaybackState.STATE_PLAYING
        || s.getState() == PlaybackState.STATE_BUFFERING
        || s.getState() == PlaybackState.STATE_FAST_FORWARDING
        || s.getState() == PlaybackState.STATE_REWINDING);
  }

  private boolean protectedNow() { return block.active(SystemClock.elapsedRealtime()); }

  private void pause() {
    long now = SystemClock.elapsedRealtime();
    if (music == null || now - lastPause < 200) return;
    lastPause = now;
    try {
      // This firmware implements playlist pause; its stop command also delegates to pause.
      music.getTransportControls().pause();
      Log.i(Bridge.TAG, "requested native playlist pause");
    } catch (RuntimeException ex) { reconnect(); }
  }

  private final Runnable verify = new Runnable() {
    @Override public void run() {
      if (!block.monitor(SystemClock.elapsedRealtime()) || closed) return;
      if (music != null && active(music.getPlaybackState())) pause();
      main.postDelayed(this, 500);
    }
  };

  // Only complete control lines emitted by our own child enter this channel.
  boolean command(String line) {
    if (!line.equals("NATIVE_MUSIC_BLOCK") && !line.equals("NATIVE_MUSIC_RELEASE")
        && !line.equals("NATIVE_MUSIC_STARTED") && !line.equals("NATIVE_MUSIC_CLOSED")) return false;
    main.post(() -> {
      if (closed) return;
      boolean wasStopped = block.stopped;
      block.update(line, SystemClock.elapsedRealtime());
      if (wasStopped != block.stopped) {
        context.getSharedPreferences("music", Context.MODE_PRIVATE).edit()
            .putBoolean("userStopped", block.stopped).apply();
      }
      if (line.equals("NATIVE_MUSIC_RELEASE")) {
        main.removeCallbacks(verify);
      } else if (!line.equals("NATIVE_MUSIC_STARTED")) {
        pause();
        main.removeCallbacks(verify);
        main.postDelayed(verify, 500);
      } else if (protectedNow()) {
        // The native audio log can precede the MediaSession state update.
        pause();
      }
    });
    return true;
  }

  void close() {
    closed = true;
    main.removeCallbacks(verify);
    main.removeCallbacks(retry);
    disconnect();
  }
}
