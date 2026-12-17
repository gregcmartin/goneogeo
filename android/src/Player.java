package io.github.gregcmartin.goneo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioTrack;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.Log;
import android.view.Choreographer;
import android.view.View;
import java.nio.ByteBuffer;

// Serialize all core operations across Activity recreation. The UI draws
// the most recent bitmap and never waits for ZIP loading, audio or disk I/O.
final class Player extends View implements Runnable, Choreographer.FrameCallback {
    static final Handler worker;
    static {
        HandlerThread thread = new HandlerThread("goneo");
        thread.start();
        worker = new Handler(thread.getLooper());
    }
    final Controls controls = new Controls();
    private final int[] input = new int[3];
    private final ByteBuffer pixels = ByteBuffer.allocateDirect(320 * 224 * 4);
    private final ByteBuffer audio = ByteBuffer.allocateDirect(48000 / 60 * 4);
    private final Bitmap bitmap = Bitmap.createBitmap(320, 224, Bitmap.Config.ARGB_8888);
    private final Rect target = new Rect();
    private final Paint paint = new Paint();
    private final MainActivity owner;
    private AudioTrack track;
    private long next, started, frames;
    private boolean running, drawing;
    private long published, drawn;
    private volatile long displayed;
    private long lastDisplayed;
    private Choreographer vsync;

    Player(MainActivity owner) {
        super(owner);
        this.owner = owner;
        setBackgroundColor(0xff000000);
        bitmap.setHasAlpha(false);
        paint.setFilterBitmap(false);
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldW, int oldH) {
        float scale = Math.min(w / 320f, h / 224f);
        int x = Math.round((w - 320 * scale) / 2), y = Math.round((h - 224 * scale) / 2);
        target.set(x, y, w - x, h - y);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        synchronized (bitmap) {
            canvas.drawBitmap(bitmap, null, target, paint);
            if (published != drawn) {
                drawn = published;
                displayed++;
            }
        }
        // Request the next refresh here. A worker-side invalidation can be
        // coalesced with the current traversal and cost an entire vsync.
        if (drawing)
            postInvalidateOnAnimation();
    }

    void play() {
        // Follow the TV clock on 59.94/60 Hz panels. Use a timed loop on
        // other displays so a 50 Hz or 120 Hz mode can't change game speed.
        float rate = getDisplay() != null ? getDisplay().getRefreshRate() : 0;
        boolean sync = Math.abs(rate - 60) < 0.15f;
        drawing = true;
        postInvalidateOnAnimation();
        worker.post(() -> {
            if (running || !Core.ready())
                return;
            running = true;
            vsync = sync ? Choreographer.getInstance() : null;
            try {
                int mask = AudioFormat.CHANNEL_OUT_STEREO, format = AudioFormat.ENCODING_PCM_16BIT;
                int sampleRate = sync ? Math.round(rate * 800) : 48000;
                int min = AudioTrack.getMinBufferSize(sampleRate, mask, format);
                track = new AudioTrack(
                        new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_GAME).build(),
                        new AudioFormat.Builder()
                                .setSampleRate(sampleRate)
                                .setEncoding(format)
                                .setChannelMask(mask)
                                .build(),
                        Math.max(min, audio.capacity() * 5), AudioTrack.MODE_STREAM,
                        AudioManager.AUDIO_SESSION_ID_GENERATE);
                // Prime with silence to absorb hardware mix periods larger than
                // a video frame. Otherwise a blocking write can stall rendering.
                int prime = audio.capacity() * 2;
                track.write(new byte[prime], 0, prime);
                track.play();
            } catch (RuntimeException error) {
                silence();
                owner.notice("Audio unavailable");
                Log.w("goneo", "AudioTrack", error);
            }
            next = started = System.nanoTime();
            frames = 0;
            lastDisplayed = displayed;
            if (vsync == null)
                run();
            else
                vsync.postFrameCallback(this);
        });
    }

    private void silence() {
        if (track != null) {
            track.release();
            track = null;
        }
    }

    void stop(boolean close) {
        drawing = false;
        controls.clear();
        worker.post(() -> {
            running = false;
            worker.removeCallbacks(this);
            if (vsync != null)
                vsync.removeFrameCallback(this);
            silence();
            owner.notice(Core.pause(close));
        });
    }

    @Override
    public void doFrame(long timeNanos) {
        if (!running)
            return;
        vsync.postFrameCallback(this);
        run();
    }

    @Override
    public void run() {
        if (!running)
            return;
        controls.sample(input);
        owner.notice(Core.step(input[0], input[1], input[2], pixels, audio));
        pixels.rewind();
        synchronized (bitmap) {
            bitmap.copyPixelsFromBuffer(pixels);
            published++;
        }
        if (track != null) {
            audio.rewind();
            if (track.write(audio, audio.capacity(), AudioTrack.WRITE_BLOCKING) < 0) {
                silence();
                owner.notice("Audio disconnected");
            }
        }
        long now = System.nanoTime();
        if (++frames == 600) {
            Log.i("goneo",
                    "600 frames in " + (now - started) / 1000000 + " ms, displayed="
                            + (displayed - lastDisplayed) + ", audio=" + (track != null));
            frames = 0;
            lastDisplayed = displayed;
            started = now;
        }
        if (vsync != null)
            return;
        next = Math.max(next + 1000000000L / 60, now - 50000000L);
        worker.postDelayed(this, Math.max(0, (next - now) / 1000000L));
    }
}
