package io.github.gregcmartin.goneo;

import static android.view.KeyEvent.*;

import android.view.InputDevice;
import android.view.KeyEvent;
import android.view.MotionEvent;
import java.util.Arrays;

// Positive bits here, converted to active-low ports by internal/tv.
// Preserve very short taps across the UI / emulation thread boundary.
final class Controls {
    static final int UP = 1, DOWN = 2, LEFT = 4, RIGHT = 8, A = 16, B = 32, C = 64, D = 128;
    static final int START = 256, COIN = 512, SELECT = 1024;
    private static final int REMOTE = 2;
    private final int[] pads = {-1, -1};
    private final int[] keys = new int[3], axes = new int[3], pending = new int[3];

    private int player(int id) {
        for (int i = 0; i < 2; i++)
            if (pads[i] == id)
                return i;
        for (int i = 0; i < 2; i++) {
            if (pads[i] == -1) {
                pads[i] = id;
                return i;
            }
        }
        return -1;
    }

    synchronized void disconnect(int id) {
        for (int i = 0; i < 2; i++) {
            if (pads[i] == id) {
                pads[i] = -1;
                keys[i] = axes[i] = pending[i] = 0;
            }
        }
    }

    synchronized void clear() {
        Arrays.fill(keys, 0);
        Arrays.fill(axes, 0);
        Arrays.fill(pending, 0);
    }

    synchronized void sample(int[] out) {
        for (int i = 0; i < 3; i++) {
            out[i] = keys[i] | axes[i] | pending[i];
            pending[i] = 0;
        }
    }

    synchronized void pulse(int bit) {
        pending[0] |= bit;
    }

    synchronized boolean motion(MotionEvent e) {
        if (!e.isFromSource(InputDevice.SOURCE_JOYSTICK) || e.getAction() != MotionEvent.ACTION_MOVE)
            return false;
        int p = player(e.getDeviceId());
        if (p < 0)
            return true;
        float x = e.getAxisValue(MotionEvent.AXIS_X) + e.getAxisValue(MotionEvent.AXIS_HAT_X);
        float y = e.getAxisValue(MotionEvent.AXIS_Y) + e.getAxisValue(MotionEvent.AXIS_HAT_Y);
        axes[p] = (x < -.4f ? LEFT : x > .4f ? RIGHT : 0) | (y < -.4f ? UP : y > .4f ? DOWN : 0);
        return true;
    }

    synchronized boolean key(KeyEvent e) {
        int bit;
        switch (e.getKeyCode()) {
            case KEYCODE_DPAD_UP:
                bit = UP;
                break;
            case KEYCODE_DPAD_DOWN:
                bit = DOWN;
                break;
            case KEYCODE_DPAD_LEFT:
                bit = LEFT;
                break;
            case KEYCODE_DPAD_RIGHT:
                bit = RIGHT;
                break;
            case KEYCODE_DPAD_CENTER:
            case KEYCODE_BUTTON_A:
            case KEYCODE_Z:
                bit = A;
                break;
            case KEYCODE_MEDIA_REWIND:
            case KEYCODE_BUTTON_B:
            case KEYCODE_X:
                bit = B;
                break;
            case KEYCODE_MEDIA_FAST_FORWARD:
            case KEYCODE_BUTTON_X:
            case KEYCODE_C:
                bit = C;
                break;
            case KEYCODE_BUTTON_Y:
            case KEYCODE_V:
                bit = D;
                break;
            case KEYCODE_BUTTON_SELECT:
            case KEYCODE_BUTTON_L1:
            case KEYCODE_5:
                bit = COIN;
                break;
            case KEYCODE_BUTTON_R1:
            case KEYCODE_3:
                bit = SELECT;
                break;
            case KEYCODE_BUTTON_START:
            case KEYCODE_ENTER:
            case KEYCODE_1:
            case KEYCODE_MEDIA_PLAY_PAUSE:
            case KEYCODE_MEDIA_PLAY:
            case KEYCODE_MEDIA_PAUSE:
                bit = START;
                break;
            default:
                return false;
        }
        InputDevice device = e.getDevice();
        boolean pad = device != null
                && (device.supportsSource(InputDevice.SOURCE_GAMEPAD)
                        || device.supportsSource(InputDevice.SOURCE_JOYSTICK));
        int p;
        if (e.getKeyCode() == KEYCODE_DPAD_CENTER)
            p = REMOTE;
        else if (pad)
            p = player(e.getDeviceId());
        else if (e.getKeyCode() >= KEYCODE_DPAD_UP && e.getKeyCode() <= KEYCODE_DPAD_RIGHT)
            p = REMOTE;
        else
            p = 0;
        if (p < 0)
            return true;
        if (e.getAction() == ACTION_DOWN && e.getRepeatCount() == 0) {
            keys[p] |= bit;
            pending[p] |= bit;
        } else if (e.getAction() == ACTION_UP) {
            keys[p] &= ~bit;
        }
        return true;
    }
}
