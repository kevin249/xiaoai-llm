// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.lx04;

import android.content.Context;
import android.media.*;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Log;
import java.net.URI;
import java.nio.ByteBuffer;
import java.util.concurrent.*;
import org.java_websocket.client.WebSocketClient;
import org.java_websocket.handshake.ServerHandshake;
import org.json.*;

final class Player {
  static final int RATE = 44100, CHUNK_LIMIT = 256;
  final Context context;
  final JSONObject config;
  volatile boolean live = true;
  volatile boolean handoffActive;
  volatile Connection connection;
  final Thread supervisor;

  Player(Context c, JSONObject cfg) {
    context = c;
    config = cfg;
    supervisor = new Thread(this::connectLoop, "music-link");
  }

  void start() {
    supervisor.start();
  }

  void finishHandoff() {
    handoffActive = false;
    Connection c = connection;
    Playback stream = c == null ? null : c.output;
    if (stream != null) stream.restoreMusicFocus();
  }

  void shutdown() {
    live = false;
    supervisor.interrupt();
    if (connection != null) connection.close();
  }

  void connectLoop() {
    while (live) {
      Connection c = null;
      try {
        c = new Connection(new URI(config.getString("sendspin")));
        connection = c;
        if (c.connectBlocking(6, TimeUnit.SECONDS)) {
          while (live && c.isOpen()) {
            c.clock();
            Thread.sleep(3000);
          }
        }
      } catch (Exception e) {
        if (live) Log.w(Bridge.TAG, "music link retry");
      } finally {
        if (c != null) {
          c.close();
          c.stopAudio();
        }
        connection = null;
      }
      if (live) SystemClock.sleep(2500);
    }
  }

  static long micros() {
    return SystemClock.elapsedRealtimeNanos() / 1000;
  }

  static JSONObject pairs(Object... kv) throws JSONException {
    JSONObject o = new JSONObject();
    for (int i = 0; i < kv.length; i += 2) o.put((String) kv[i], kv[i + 1]);
    return o;
  }

  final class Connection extends WebSocketClient {
    volatile long offset;
    volatile boolean synced;
    volatile Playback output;
    volatile float gain = 1f;
    volatile boolean muted;

    Connection(URI uri) {
      super(uri);
    }

    void msg(String type, JSONObject payload) throws JSONException {
      send(pairs("type", type, "payload", payload).toString());
    }

    void clock() throws JSONException {
      msg("client/time", pairs("client_transmitted", micros()));
    }

    void state() throws JSONException {
      msg(
          "client/state",
          pairs(
              "player",
              pairs("state", "synchronized", "volume", Math.round(gain * 100), "muted", muted)));
    }

    @Override
    public void onOpen(ServerHandshake info) {
      try {
        JSONObject format =
            pairs("codec", "pcm", "channels", 2, "sample_rate", RATE, "bit_depth", 16);
        JSONObject support =
            pairs(
                "supported_formats",
                new JSONArray().put(format),
                "buffer_capacity",
                524288,
                "supported_commands",
                new JSONArray().put("volume").put("mute"));
        msg(
            "client/hello",
            pairs(
                "client_id",
                config.getString("player_id"),
                "name",
                "XiaoSeek LX04",
                "version",
                1,
                "supported_roles",
                new JSONArray().put("player@v1"),
                "device_info",
                pairs(
                    "product_name",
                    "Xiaomi LX04",
                    "manufacturer",
                    "Xiaomi",
                    "software_version",
                    "1.0"),
                "player@v1_support",
                support));
      } catch (Exception e) {
        close();
      }
    }

    @Override
    public synchronized void onMessage(String message) {
      try {
        JSONObject m = new JSONObject(message), p = m.optJSONObject("payload");
        switch (m.getString("type")) {
          case "server/hello":
            clock();
            Log.i(Bridge.TAG, "music server connected");
            break;
          case "server/time":
            long now = micros(), sent = p.getLong("client_transmitted");
            offset =
                ((p.getLong("server_received") - sent) + (p.getLong("server_transmitted") - now))
                    / 2;
            if (!synced) {
              synced = true;
              state();
            }
            break;
          case "stream/start":
            JSONObject spec = p.optJSONObject("player");
            if (spec != null) {
              if (!"pcm".equals(spec.optString("codec"))
                  || spec.optInt("sample_rate") != RATE
                  || spec.optInt("bit_depth") != 16
                  || spec.optInt("channels") != 2) {
                close();
                break;
              }
              stopAudio();
              output = new Playback(this);
              output.start();
            }
            break;
          case "stream/clear":
            if (output != null) {
              stopAudio();
              output = new Playback(this);
              output.start();
            }
            break;
          case "stream/end":
            if (output != null) output.finishing = true;
            break;
          case "server/command":
            JSONObject cmd = p.optJSONObject("player");
            if (cmd != null) {
              if (cmd.has("volume")) gain = Math.max(0, Math.min(100, cmd.getInt("volume"))) / 100f;
              if (cmd.has("mute")) muted = cmd.getBoolean("mute");
              if (output != null) output.updateGain();
              state();
            }
            break;
        }
      } catch (Exception e) {
        Log.w(Bridge.TAG, "music control: " + e.getClass().getSimpleName());
      }
    }

    @Override
    public void onMessage(ByteBuffer data) {
      Playback dest = output;
      if (dest == null || data.remaining() <= 9 || data.get() != 4) return;
      long stamp = data.getLong();
      byte[] pcm = new byte[data.remaining()];
      data.get(pcm);
      if (!dest.queue.offer(new Chunk(stamp, pcm))) Log.w(Bridge.TAG, "music buffer full");
    }

    synchronized void stopAudio() {
      if (output != null) {
        output.halt();
        output = null;
      }
    }

    @Override
    public void onClose(int code, String reason, boolean remote) {
      stopAudio();
      Log.i(Bridge.TAG, "music link closed " + code);
    }

    @Override
    public void onError(Exception e) {
      Log.w(Bridge.TAG, "music link: " + e.getClass().getSimpleName());
    }
  }

  static final class Chunk {
    final long stamp;
    final byte[] pcm;

    Chunk(long s, byte[] b) {
      stamp = s;
      pcm = b;
    }
  }

  final class Playback extends Thread {
    final Connection c;
    final ArrayBlockingQueue<Chunk> queue = new ArrayBlockingQueue<>(CHUNK_LIMIT);
    volatile boolean active = true, finishing;
    AudioTrack track;
    final AudioManager audio = (AudioManager) context.getSystemService(Context.AUDIO_SERVICE);
    boolean lostDuringHandoff;
    final Handler focusHandler = new Handler(Looper.getMainLooper());
    final Runnable retryFocus = this::reclaimMusicFocus;
    int retryDelayMs = 300;
    final AudioManager.OnAudioFocusChangeListener focus = this::focusChanged;

    synchronized void focusChanged(int change) {
      if (!active || c.output != this) return;
      if (change == AudioManager.AUDIOFOCUS_GAIN) {
        focusHandler.removeCallbacks(retryFocus);
        lostDuringHandoff = false;
        retryDelayMs = 300;
      } else if (change == AudioManager.AUDIOFOCUS_LOSS) {
        // The Xiaomi launcher can claim permanent focus again well into a track.
        // Only the stream owner ends playback. Keep consuming PCM during recovery.
        if (handoffActive) lostDuringHandoff = true;
        else scheduleFocusRecovery();
      }
    }

    private void scheduleFocusRecovery() {
      focusHandler.removeCallbacks(retryFocus);
      focusHandler.postDelayed(retryFocus, retryDelayMs);
      retryDelayMs = Math.min(4000, retryDelayMs * 2);
    }

    private synchronized void reclaimMusicFocus() {
      if (!active || c.output != this || track == null) return;
      int result =
          audio.requestAudioFocus(focus, AudioManager.STREAM_MUSIC, AudioManager.AUDIOFOCUS_GAIN);
      if (result == AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
        Log.i(Bridge.TAG, "music focus reclaimed; stream continued");
      } else {
        scheduleFocusRecovery();
      }
    }

    synchronized void restoreMusicFocus() {
      if (active && track != null && lostDuringHandoff) {
        lostDuringHandoff = false;
        scheduleFocusRecovery();
      }
    }

    Playback(Connection connection) {
      super("music-audio");
      c = connection;
    }

    synchronized void updateGain() {
      if (track != null) track.setVolume(c.muted ? 0 : c.gain);
    }

    synchronized void halt() {
      active = false;
      focusHandler.removeCallbacks(retryFocus);
      interrupt();
    }

    @Override
    public void run() {
      long bytesWritten = 0;
      try {
        boolean started = false;
        boolean announced = false;
        while (active) {
          Chunk chunk = queue.poll(100, TimeUnit.MILLISECONDS);
          if (chunk == null) {
            if (finishing) break;
            continue;
          }
          if (!started) {
            long delay = (chunk.stamp - c.offset - micros()) / 1000;
            if (c.synced && delay > 0 && delay < 5000) Thread.sleep(delay);
            if (!active) break;
            synchronized (this) {
              int min =
                  AudioTrack.getMinBufferSize(
                      RATE, AudioFormat.CHANNEL_OUT_STEREO, AudioFormat.ENCODING_PCM_16BIT);
              track =
                  new AudioTrack(
                      AudioManager.STREAM_MUSIC,
                      RATE,
                      AudioFormat.CHANNEL_OUT_STEREO,
                      AudioFormat.ENCODING_PCM_16BIT,
                      Math.max(min, 8192),
                      AudioTrack.MODE_STREAM);
              updateGain();
              if (audio.requestAudioFocus(
                      focus, AudioManager.STREAM_MUSIC, AudioManager.AUDIOFOCUS_GAIN)
                  != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) scheduleFocusRecovery();
              track.play();
            }
            started = true;
          }
          int pos = 0;
          while (active && pos < chunk.pcm.length) {
            int written = track.write(chunk.pcm, pos, chunk.pcm.length - pos);
            if (written <= 0) throw new IllegalStateException("audio write failed");
            pos += written;
            bytesWritten += written;
          }
          if (!announced && pos > 0) {
            Log.i(Bridge.TAG, "music PCM playing");
            announced = true;
          }
        }
      } catch (InterruptedException ignored) {
      } catch (RuntimeException e) {
        Log.w(Bridge.TAG, "music output: " + e.getClass().getSimpleName());
      } finally {
        synchronized (this) {
          boolean drain = active && finishing;
          active = false;
          focusHandler.removeCallbacks(retryFocus);
          if (track != null) {
            if (!drain) {
              track.pause();
              track.flush();
            }
            track.stop();
            track.release();
            track = null;
          }
          Log.i(
              Bridge.TAG,
              "music stream "
                  + (drain ? "finished" : "closed")
                  + "; seconds written="
                  + bytesWritten / (RATE * 4L));
        }
        audio.abandonAudioFocus(focus);
      }
    }
  }
}
