// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.x08e;

import android.app.*;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.media.AudioManager;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Build;
import android.os.IBinder;
import android.util.AtomicFile;
import android.util.Log;
import cn.xiaoseek.audio.ModelSpeechPlayer;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import org.json.JSONObject;

/** Android lifecycle and music output for the original LX04 conversation client. */
public final class Bridge extends Service {
  static final String TAG = "XiaoSeekX08E";
  static final String FOCUS_NAME = "cn.xiaoseek.x08e.music_focus";
  static final String SPEECH_NAME = "cn.xiaoseek.x08e.model_speech";
  volatile boolean running;
  volatile Process client;
  private RoomSkillCard skillCard;
  LocalServerSocket musicSocket;
  ModelSpeechPlayer speech;
  Player player;
  String peerRoom;
  NativeMusicGuard nativeMusic;

  @Override
  public void onCreate() {
    super.onCreate();
    NotificationManager nm = getSystemService(NotificationManager.class);
    nm.createNotificationChannel(
        new NotificationChannel("voice", "X08E语音服务", NotificationManager.IMPORTANCE_LOW));
    startForeground(
        1,
        new Notification.Builder(this, "voice")
            .setSmallIcon(android.R.drawable.ic_btn_speak_now)
            .setContentTitle("XiaoSeek X08E语音")
            .setContentText("X08E 语音客户端")
            .build());
    try (BufferedReader r =
        new BufferedReader(
            new InputStreamReader(
                new FileInputStream(new File(getFilesDir(), "bridge.json")),
                StandardCharsets.UTF_8))) {
      if (!"X08E".equalsIgnoreCase(Build.MODEL)) throw new IOException();
      RecoveryJob.schedule(this);
      restorePreviousClientVolume();
      StringBuilder json = new StringBuilder();
      String configLine;
      while ((configLine = r.readLine()) != null) json.append(configLine);
      JSONObject cfg = new JSONObject(json.toString());
      peerRoom = cfg.optString("peer_room", "").trim();
      File endpoint = new File(getFilesDir(), "ha-endpoint");
      AtomicFile file = new AtomicFile(endpoint);
      FileOutputStream out = file.startWrite();
      try {
        out.write(cfg.getString("webhook").getBytes(StandardCharsets.UTF_8));
        file.finishWrite(out);
      } catch (Exception e) {
        file.failWrite(out);
        throw e;
      }
      musicSocket = new LocalServerSocket(FOCUS_NAME);
      speech = new ModelSpeechPlayer(SPEECH_NAME, getFilesDir(), TAG);
      new Thread(speech, "model-speech").start();
      skillCard = new RoomSkillCard(this);
      running = true;
      nativeMusic = new NativeMusicGuard(this);
      nativeMusic.connect();
      player = new Player(this, cfg);
      new Thread(this::musicFocusLoop, "music-focus").start();
      player.start();
      new Thread(() -> supervise(endpoint), "lx04-client").start();
    } catch (Exception e) {
      Log.e(TAG, "startup failed: " + e.getClass().getSimpleName());
      stopSelf();
    }
  }

  void restorePreviousClientVolume() {
    SharedPreferences old = getSharedPreferences("audio", MODE_PRIVATE);
    if (!old.getBoolean("restore", false)) return;
    AudioManager am = getSystemService(AudioManager.class);
    int stream = AudioManager.STREAM_MUSIC;
    int saved = old.getInt("volume", -1);
    if (am.getStreamVolume(stream) == am.getStreamMinVolume(stream)
        && saved > am.getStreamMinVolume(stream)
        && saved <= am.getStreamMaxVolume(stream)) {
      am.setStreamVolume(stream, saved, 0);
      if (am.getStreamVolume(stream) != saved) throw new IllegalStateException("volume recovery");
      Log.i(TAG, "restored volume saved by previous client");
    }
    old.edit().remove("volume").remove("restore").apply();
  }

  // X08E firmware 787 stops its TTS track before dispatching this silent
  // command. The client still waits for the player's actual stop notification.
  boolean quietNativeReply(String line) {
    final String prefix = "DIALOG_QUIET_NATIVE ";
    if (!line.startsWith(prefix)) return false;
    String id = line.substring(prefix.length());
    if (!id.matches("[A-Fa-f0-9]{32}")) {
      Log.w(TAG, "DIALOG_QUIET_FAILED " + id);
      return true;
    }
    Intent intent = new Intent(this, QuietNativeReply.class);
    intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NO_ANIMATION);
    intent.putExtra("turn", id);
    intent.putExtra("issued", android.os.SystemClock.elapsedRealtime());
    try {
      startActivity(intent);
    } catch (RuntimeException e) {
      Log.w(TAG, "DIALOG_QUIET_FAILED " + id);
    }
    return true;
  }

  void supervise(File endpoint) {
    File binary = new File(getApplicationInfo().nativeLibraryDir, "libxiaoseek_ha.so");
    while (running) {
      Process child = null;
      try {
        ProcessBuilder pb = new ProcessBuilder(binary.getPath(), endpoint.getPath());
        pb.redirectErrorStream(true);
        pb.environment()
            .put(
                "X08E_LOG_START",
                new SimpleDateFormat("MM-dd HH:mm:ss.SSS", Locale.US).format(new Date()));
        pb.environment().put("X08E_MUSIC_FOCUS", FOCUS_NAME);
        pb.environment().put("XIAOSEEK_PEER_ROOM", peerRoom);
        pb.environment().put("XIAOSEEK_SPEECH_SOCKET", SPEECH_NAME);
        child = pb.start();
        client = child;
        if (!running) child.destroy();
        try (BufferedReader r =
            new BufferedReader(
                new InputStreamReader(child.getInputStream(), StandardCharsets.UTF_8))) {
          String line;
          while ((line = r.readLine()) != null) {
            if (!skillCard.handle(line) && !quietNativeReply(line) && !DialogChime.handle(line) && !nativeMusic.command(line)) Log.i(TAG, "lx04-ha " + line);
          }
        }
        child.waitFor();
      } catch (Exception e) {
        if (running) Log.e(TAG, "client failed: " + e.getClass().getSimpleName());
      } finally {
        if (child != null) child.destroy();
        client = null;
      }
      if (running) android.os.SystemClock.sleep(3000);
    }
  }

  void musicFocusLoop() {
    AudioManager audio = (AudioManager) getSystemService(Context.AUDIO_SERVICE);
    while (running) {
      AudioManager.OnAudioFocusChangeListener focus = change -> {};
      boolean held = false;
      try (LocalSocket s = musicSocket.accept()) {
        if (s.getPeerCredentials().getUid() != android.os.Process.myUid()) continue;
        held =
            audio.requestAudioFocus(focus, AudioManager.STREAM_MUSIC, AudioManager.AUDIOFOCUS_GAIN)
                == AudioManager.AUDIOFOCUS_REQUEST_GRANTED;
        player.handoffActive = held;
        s.getOutputStream().write(held ? 1 : 0);
        if (held) {
          s.setSoTimeout(19000);
          s.getInputStream().read();
        }
      } catch (IOException e) {
        if (running) Log.w(TAG, "music focus connection closed");
      } finally {
        if (held) {
          audio.abandonAudioFocus(focus);
          player.finishHandoff();
        }
      }
    }
  }

  @Override
  public int onStartCommand(Intent intent, int flags, int id) {
    return START_STICKY;
  }

  @Override
  public IBinder onBind(Intent intent) {
    return null;
  }

  @Override
  public void onDestroy() {
    running = false;
    if(skillCard!=null)skillCard.cancel();
    if (nativeMusic != null) nativeMusic.close();
    Process child = client;
    if (child != null) child.destroy();
    if (speech != null) speech.close();
    if (musicSocket != null) {
      try {
        musicSocket.close();
      } catch (IOException ignored) {
      }
    }
    if (player != null) player.shutdown();
    super.onDestroy();
  }
}
