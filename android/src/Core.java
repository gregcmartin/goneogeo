package io.github.gregcmartin.goneo;

import java.nio.ByteBuffer;

// Thread-confined to Player's HandlerThread. A null message means success.
final class Core {
    static {
        System.loadLibrary("goneo");
    }
    static native String open(String filesDir, String path, boolean baja);
    static native boolean ready();
    static native String step(int p1, int p2, int remote, ByteBuffer pixels, ByteBuffer pcm);
    static native String pause(boolean close);
    static native void reset();
    static native String slot(int number, boolean save);
}
