package cn.xiaoseek.audio;

import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioTrack;
import android.media.PlaybackParams;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.RandomAccessFile;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicBoolean;

/** Plays model speech under the installed application's audio identity. */
public final class ModelSpeechPlayer implements Runnable, AutoCloseable {
  private final LocalServerSocket server;
  private final File directory;
  private final String tag;
  private volatile LocalSocket active;
  private volatile boolean closed;

  public ModelSpeechPlayer(String name, File directory, String tag) throws IOException {
    server = new LocalServerSocket(name);
    this.directory = directory;
    this.tag = tag;
  }

  @Override
  public void run() {
    while (!closed) {
      try (LocalSocket socket = server.accept()) {
        active = socket;
        if (closed) return;
        if (socket.getPeerCredentials().getUid() == Process.myUid()) handle(socket);
      } catch (IOException | RuntimeException e) {
        if (!closed) Log.w(tag, "model speech connection failed", e);
      } finally {
        active = null;
      }
    }
  }

  @Override
  public void close() {
    closed = true;
    try {
      server.close();
    } catch (IOException ignored) {}
    LocalSocket socket = active;
    if (socket != null) {
      try {
        socket.shutdownInput();
        socket.close();
      } catch (IOException ignored) {}
    }
  }

  private void handle(LocalSocket socket) throws IOException {
    socket.setSoTimeout(2000);
    BufferedReader request = new BufferedReader(
        new InputStreamReader(socket.getInputStream(), StandardCharsets.US_ASCII));
    String name = request.readLine();
    String rate = request.readLine();
    if (name == null || !name.matches("model-speech-[0-9]+\\.wav") ||
        rate == null || !rate.matches("[5-9]|1[0-5]")) {
      socket.getOutputStream().write(0);
      return;
    }
    socket.setSoTimeout(0);
    AtomicBoolean cancelled = new AtomicBoolean();
    Thread watcher = new Thread(() -> {
      try {
        request.read();
      } catch (IOException ignored) {
      } finally {
        cancelled.set(true);
      }
    }, "model-speech-cancel");
    watcher.start();
    try {
      playWave(new File(directory, name), Integer.parseInt(rate), cancelled);
      if (!cancelled.get()) socket.getOutputStream().write(1);
    } catch (IOException | RuntimeException e) {
      if (!cancelled.get()) {
        Log.w(tag, "model speech playback failed", e);
        socket.getOutputStream().write(0);
      }
    } finally {
      socket.shutdownInput();
    }
  }

  private static int littleInt(RandomAccessFile f) throws IOException {
    return Integer.reverseBytes(f.readInt());
  }

  private void playWave(File file, int tenths, AtomicBoolean cancelled) throws IOException {
    try (RandomAccessFile f = new RandomAccessFile(file, "r")) {
      if (f.readInt() != 0x52494646) throw new IOException("expected RIFF");
      f.skipBytes(4);
      if (f.readInt() != 0x57415645) throw new IOException("expected WAVE");
      int channels = 0, hz = 0;
      while (f.getFilePointer() + 8 <= f.length()) {
        int id = f.readInt();
        long size = Integer.toUnsignedLong(littleInt(f));
        long start = f.getFilePointer();
        if (id == 0x64617461 && channels != 0) {
          long available = f.length() - start;
          if (size == 0xffffffffL || size == 0) size = available;
          if (size > available || size < 2 || size % (2 * channels) != 0) {
            throw new IOException("incomplete wave");
          }
          play(f, size, channels, hz, tenths, cancelled);
          return;
        }
        if (size > f.length() - start) throw new IOException("incomplete chunk");
        if (id == 0x666d7420 && size >= 16) {
          int encoding = Short.reverseBytes(f.readShort());
          channels = Short.reverseBytes(f.readShort());
          hz = littleInt(f);
          f.skipBytes(6);
          if (encoding != 1 || Short.reverseBytes(f.readShort()) != 16 ||
              (channels != 1 && channels != 2) || hz < 8000 || hz > 96000) {
            throw new IOException("unsupported PCM format");
          }
        }
        f.seek(start + size + (size & 1));
      }
      throw new IOException("missing audio");
    }
  }

  private void play(RandomAccessFile f, long bytes, int channels, int hz, int tenths,
                    AtomicBoolean cancelled) throws IOException {
    if (cancelled.get()) return;
    int mask = channels == 1 ? AudioFormat.CHANNEL_OUT_MONO : AudioFormat.CHANNEL_OUT_STEREO;
    int buffer = AudioTrack.getMinBufferSize(hz, mask, AudioFormat.ENCODING_PCM_16BIT);
    if (buffer <= 0) throw new IOException("unsupported output");
    AudioTrack track = new AudioTrack(AudioManager.STREAM_MUSIC, hz, mask,
        AudioFormat.ENCODING_PCM_16BIT, buffer * 4, AudioTrack.MODE_STREAM);
    try {
      if (track.getState() != AudioTrack.STATE_INITIALIZED) throw new IOException("audio init failed");
      track.setPlaybackParams(new PlaybackParams().allowDefaults().setPitch(1f)
          .setSpeed(tenths / 10f).setAudioFallbackMode(PlaybackParams.AUDIO_FALLBACK_MODE_FAIL));
      long start = SystemClock.elapsedRealtime();
      long frames = bytes / (2 * channels);
      long duration = frames * 1000 / hz;
      track.play();
      Log.i(tag, "rated audio started speed=" + (tenths / 10f) + "x session=" + track.getAudioSessionId());
      byte[] block = new byte[4096];
      for (long left = bytes; left > 0;) {
        if (cancelled.get()) return;
        int count = (int)Math.min(left, block.length);
        f.readFully(block, 0, count);
        if (!write(track, block, count, cancelled)) return;
        left -= count;
      }
      // Supply trailing silence so short clips cross the startup threshold.
      byte[] padding = new byte[buffer * 4];
      if (!write(track, padding, padding.length, cancelled)) return;
      while (Integer.toUnsignedLong(track.getPlaybackHeadPosition()) < frames) {
        if (cancelled.get()) return;
        if (SystemClock.elapsedRealtime() - start > duration * 10 / tenths + 5000) {
          throw new IOException("audio did not drain");
        }
        SystemClock.sleep(10);
      }
    } finally {
      if (cancelled.get() && track.getPlayState() == AudioTrack.PLAYSTATE_PLAYING) {
        track.pause();
        track.flush();
      }
      track.release();
      if (cancelled.get()) Log.i(tag, "rated audio stopped on request");
    }
  }

  private static boolean write(AudioTrack track, byte[] block, int count,
                               AtomicBoolean cancelled) throws IOException {
    int offset = 0;
    while (offset < count) {
      if (cancelled.get()) return false;
      int written = track.write(block, offset, count - offset, AudioTrack.WRITE_NON_BLOCKING);
      if (written < 0) throw new IOException("audio write failed");
      if (written == 0) SystemClock.sleep(10);
      offset += written;
    }
    return true;
  }
}
