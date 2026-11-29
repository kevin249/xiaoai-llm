// Public adaptation: configurable room routing and deployment-neutral packaging.
package cn.xiaoseek.lx04;

/** Explicit close lasts until the next play request. Model turns only borrow the guard. */
final class MusicBlock {
  boolean stopped;
  private long verifyUntil;

  boolean monitor(long now) { return now < verifyUntil; }
  boolean active(long now) { return stopped || monitor(now); }

  void update(String command, long now) {
    switch (command) {
      case "NATIVE_MUSIC_CLOSED":
        stopped = true;
        verifyUntil = now + 120_000;
        break;
      case "NATIVE_MUSIC_BLOCK":
        verifyUntil = now + 120_000;
        break;
      case "NATIVE_MUSIC_RELEASE":
        stopped = false;
        verifyUntil = 0;
        break;
    }
  }
}
