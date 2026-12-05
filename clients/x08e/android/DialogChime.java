package cn.xiaoseek.x08e;

import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioTrack;
import android.os.SystemClock;
import android.util.Log;

/** Play a short damped two-harmonic bell and acknowledge only when the track drains. */
final class DialogChime {
  private static final int RATE = 16000;
  private static final int FRAMES = 4200;

  static boolean handle(String command) {
    if (!command.startsWith("DIALOG_CUE ")) return false;
    String ticket = command.substring("DIALOG_CUE ".length());
    if (!ticket.matches("[0-9a-f]{1,16}")) return true;
    boolean complete = false;
    AudioTrack track = null;
    try {
      short[] sound = new short[FRAMES];
      for (int i = 0; i < FRAMES; i++) {
        double t = (double) i / RATE;
        double envelope = Math.min(1, i / 90.0) * Math.exp(-18 * t)
            * Math.min(1, (FRAMES - 1 - i) / 180.0);
        double wave = Math.sin(2 * Math.PI * 480 * t) + 0.32 * Math.sin(2 * Math.PI * 770 * t);
        sound[i] = (short) (9500 * envelope * wave);
      }
      int minimum = AudioTrack.getMinBufferSize(RATE, AudioFormat.CHANNEL_OUT_MONO,
          AudioFormat.ENCODING_PCM_16BIT);
      if (minimum <= 0) return true;
      int frames = Math.max(FRAMES, (minimum + 1) / 2);
      short[] buffer = java.util.Arrays.copyOf(sound, frames);
      track = new AudioTrack(AudioManager.STREAM_MUSIC, RATE, AudioFormat.CHANNEL_OUT_MONO,
          AudioFormat.ENCODING_PCM_16BIT, frames * 2, AudioTrack.MODE_STREAM);
      if (track.getState() != AudioTrack.STATE_INITIALIZED) return true;
      track.play();
      if (track.write(buffer, 0, frames) != frames) return true;
      long deadline = SystemClock.elapsedRealtime() + 1600;
      while (SystemClock.elapsedRealtime() < deadline) {
        if (track.getPlaybackHeadPosition() >= frames) { complete = true; break; }
        SystemClock.sleep(8);
      }
    } catch (RuntimeException e) {
      Log.w(Bridge.TAG, "dialog cue output failed");
    } finally {
      try { if (track != null) track.release(); }
      finally { Log.i(Bridge.TAG, "DIALOG_CUE_RESULT " + ticket + (complete ? " ok" : " failed")); }
    }
    return true;
  }
}
