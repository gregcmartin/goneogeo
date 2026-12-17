package io.github.gregcmartin.goneo;

import static android.view.ViewGroup.LayoutParams.*;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.hardware.input.InputManager;
import android.net.Uri;
import android.os.Bundle;
import android.provider.OpenableColumns;
import android.text.TextUtils;
import android.util.AtomicFile;
import android.util.Log;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.Arrays;
import java.util.Locale;

public final class MainActivity extends Activity implements InputManager.InputDeviceListener {
    private static final String BAJA = "neodrift.zip";
    private static final int PICK = 1;
    private enum Page { BUSY, LIBRARY, PLAY, PAUSE, CONFIRM }
    private Page page = Page.BUSY;
    private FrameLayout root;
    private Player player;
    private File folder, bundled, current;
    private boolean active;
    private int slot = 1;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        root = new FrameLayout(this);
        root.setBackgroundColor(0xff0c1120);
        player = new Player(this);
        root.addView(player, MATCH_PARENT, MATCH_PARENT);
        setContentView(root);
        getSystemService(InputManager.class).registerInputDeviceListener(this, null);
        folder = getExternalFilesDir("roms");
        if (folder == null)
            folder = getDir("roms", MODE_PRIVATE);
        try {
            if (Arrays.asList(getAssets().list("")).contains(BAJA)) {
                bundled = new File(getCacheDir(), BAJA);
            }
        } catch (IOException e) {
            notice(e.getMessage());
        }
        if (bundled != null)
            open(bundled);
        else
            library();
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (bundled != null && page != Page.BUSY && !bundled.equals(current)) {
            player.stop(true);
            open(bundled);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        active = true;
        if (page == Page.PLAY)
            player.play();
    }

    @Override
    protected void onPause() {
        active = false;
        if (page == Page.PLAY)
            player.stop(false);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        getSystemService(InputManager.class).unregisterInputDeviceListener(this);
        player.stop(true);
        super.onDestroy();
    }

    @Override
    public void onWindowFocusChanged(boolean focused) {
        super.onWindowFocusChanged(focused);
        if (!focused)
            player.controls.clear();
        else
            root.setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
    }

    @Override
    public void onInputDeviceAdded(int id) {}
    @Override
    public void onInputDeviceChanged(int id) {}
    @Override
    public void onInputDeviceRemoved(int id) {
        player.controls.disconnect(id);
    }

    void notice(String text) {
        if (text == null)
            return;
        Log.i("goneo", text);
        runOnUiThread(() -> {
            if (!isDestroyed())
                Toast.makeText(this, text, Toast.LENGTH_LONG).show();
        });
    }

    private void open(File file) {
        busy("Loading " + title(file));
        Player.worker.post(() -> {
            try {
                if (file.equals(bundled)) {
                    long updated = getPackageManager().getPackageInfo(getPackageName(), 0).lastUpdateTime;
                    if (!file.isFile() || file.lastModified() < updated)
                        copy(getAssets().open(BAJA), file);
                }
                notice(Core.open(
                        getFilesDir().getAbsolutePath(), file.getAbsolutePath(), file.equals(bundled)));
                if (Core.ready()) {
                    Log.i("goneo", file.equals(bundled) ? "Opened Baja Tour" : "Opened cartridge");
                    runOnUiThread(() -> {
                        if (isDestroyed())
                            return;
                        current = file;
                        slot = 1;
                        play();
                    });
                    return;
                }
            } catch (Exception e) {
                notice(e.toString());
            }
            runOnUiThread(this::library);
        });
    }

    private String title(File file) {
        return file.equals(bundled) ? "Baja Tour" : file.getName();
    }

    private void library() {
        if (isDestroyed())
            return;
        current = null;
        page = Page.LIBRARY;
        Panel panel = new Panel("Cartridges",
                "Choose a game or import a MAME ZIP. Keep parent sets and neogeo.zip in the same folder.",
                "ROM FOLDER", folder.getAbsolutePath());
        if (bundled != null)
            panel.action("Baja Tour", () -> open(bundled));
        File[] files = folder.listFiles(f
                -> f.isFile() && f.getName().toLowerCase(Locale.ROOT).endsWith(".zip")
                        && !f.getName().equalsIgnoreCase("neogeo.zip"));
        if (files != null) {
            Arrays.sort(files, (a, b) -> a.getName().compareToIgnoreCase(b.getName()));
            for (File file : files) panel.action(title(file), () -> open(file));
        }
        panel.action("Import ZIP…", this::pick);
        panel.action("Refresh folder", this::library);
        panel.action("Exit", this::finish);
    }

    private void pick() {
        try {
            startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT)
                                           .addCategory(Intent.CATEGORY_OPENABLE)
                                           .setType("*/*"),
                    PICK);
        } catch (ActivityNotFoundException e) {
            notice("No file picker on this TV. Copy ZIPs to the ROM folder with ADB, then refresh.");
        }
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request != PICK || result != RESULT_OK || data == null || data.getData() == null)
            return;
        Uri uri = data.getData();
        busy("Importing ZIP");
        Player.worker.post(() -> {
            try (Cursor c = getContentResolver().query(
                         uri, new String[] {OpenableColumns.DISPLAY_NAME}, null, null, null)) {
                String name = c != null && c.moveToFirst() ? c.getString(0) : null;
                if (name == null || name.contains("/") || !name.toLowerCase(Locale.ROOT).endsWith(".zip"))
                    throw new IOException("Choose a ZIP file");
                File file = new File(folder, name);
                if (file.exists())
                    throw new IOException("Already imported: " + name);
                copy(getContentResolver().openInputStream(uri), file);
            } catch (Exception e) {
                notice(e.getMessage());
            }
            runOnUiThread(this::library);
        });
    }

    private static void copy(InputStream source, File file) throws IOException {
        AtomicFile dst = new AtomicFile(file);
        try (InputStream in = source) {
            if (in == null)
                throw new IOException("Cannot open ZIP");
            FileOutputStream out = dst.startWrite();
            try {
                byte[] buffer = new byte[65536];
                for (int n; (n = in.read(buffer)) != -1;) out.write(buffer, 0, n);
                dst.finishWrite(out);
            } catch (IOException e) {
                dst.failWrite(out);
                throw e;
            }
        }
    }

    private void play() {
        if (isDestroyed())
            return;
        page = Page.PLAY;
        clearPanel();
        player.setKeepScreenOn(true);
        if (active)
            player.play();
    }

    private void pauseMenu() {
        if (page == Page.PLAY)
            player.stop(false);
        page = Page.PAUSE;
        boolean baja = current.equals(bundled);
        Panel panel = new Panel(title(current),
                baja ? "OK starts and confirms. During a race, tap OK to toggle the gas. Steer left or "
                       + "right. Down brakes and Up boosts."
                     : "Move with the D-pad or left stick. OK presses A. Play/Pause sends Start. Back "
                       + "opens this menu.",
                "GAMEPAD",
                baja ? "A   Gas       B   Brake       X   Boost\nStart   Start or pause"
                     : "A   B   X   Y     →     A   B   C   D\nSelect or L1   Coin       R1   Select");
        panel.action("Resume", this::play);
        panel.action("Press Start", () -> pulse(Controls.START));
        if (!baja)
            panel.action("Insert coin", () -> pulse(Controls.COIN));
        TextView choose = panel.action("Slot   ‹   " + slot + "   ›", () -> changeSlot(1));
        choose.setOnKeyListener((v, key, event) -> {
            if (key != KeyEvent.KEYCODE_DPAD_LEFT && key != KeyEvent.KEYCODE_DPAD_RIGHT)
                return false;
            if (event.getAction() == KeyEvent.ACTION_DOWN)
                changeSlot(key == KeyEvent.KEYCODE_DPAD_LEFT ? -1 : 1);
            return true;
        });
        slotButton = choose;
        panel.action("Save game",
                ()
                        -> confirm("Save to slot " + slot + "?", "This replaces any save in that slot.",
                                () -> state(true)));
        panel.action("Load game", () -> state(false));
        panel.action("Restart", () -> confirm("Restart game?", "Manual saves will be kept.", () -> {
            busy("Restarting");
            Player.worker.post(() -> {
                Core.reset();
                runOnUiThread(this::play);
            });
        }));
        panel.action("Cartridges", () -> {
            player.stop(true);
            library();
        });
        panel.action("Exit", this::finish);
    }

    private TextView slotButton;
    private void changeSlot(int delta) {
        slot = (slot - 1 + delta + 9) % 9 + 1;
        slotButton.setText("Slot   ‹   " + slot + "   ›");
    }

    private void pulse(int bit) {
        player.controls.pulse(bit);
        play();
    }

    private void confirm(String title, String detail, Runnable yes) {
        page = Page.CONFIRM;
        Panel panel = new Panel(title, detail, "", "");
        panel.action("Cancel", this::pauseMenu);
        panel.action("Confirm", yes);
    }

    private void state(boolean save) {
        busy(save ? "Saving" : "Loading");
        Player.worker.post(() -> {
            String error = Core.slot(slot, save);
            notice(error == null ? (save ? "Saved" : "Loaded") + " slot " + slot : error);
            runOnUiThread(() -> {
                if (isDestroyed())
                    return;
                if (error == null)
                    play();
                else
                    pauseMenu();
            });
        });
    }

    @Override
    public void onBackPressed() {
        switch (page) {
            case PLAY:
                pauseMenu();
                break;
            case PAUSE:
                play();
                break;
            case LIBRARY:
                finish();
                break;
            case CONFIRM:
                pauseMenu();
                break;
            case BUSY:
                break;
        }
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent e) {
        int key = e.getKeyCode();
        if (key == KeyEvent.KEYCODE_BACK || key == KeyEvent.KEYCODE_ESCAPE || key == KeyEvent.KEYCODE_MENU
                || (key == KeyEvent.KEYCODE_BUTTON_B && page != Page.PLAY
                        && e.getAction() == KeyEvent.ACTION_DOWN)) {
            if (e.getAction() == KeyEvent.ACTION_DOWN && e.getRepeatCount() == 0)
                onBackPressed();
            return true;
        }
        if (page == Page.PLAY && player.controls.key(e))
            return true;
        return super.dispatchKeyEvent(e);
    }

    @Override
    public boolean dispatchGenericMotionEvent(MotionEvent e) {
        if (page == Page.PLAY && player.controls.motion(e))
            return true;
        return super.dispatchGenericMotionEvent(e);
    }

    private static final int PAPER = 0xfff0f5ff, MUTED = 0xffb1c3db, AQUA = 0xff4ee0cf, GOLD = 0xffffbe3e,
                             INK = 0xff0c1120;
    private int dp(int n) {
        return Math.round(n * getResources().getDisplayMetrics().density);
    }

    private TextView text(String label, int size, int color, boolean bold) {
        TextView view = new TextView(this);
        view.setText(label);
        view.setTextColor(color);
        view.setTextSize(size);
        if (bold)
            view.setTypeface(Typeface.DEFAULT_BOLD);
        return view;
    }

    private void clearPanel() {
        slotButton = null;
        if (root.getChildCount() > 1)
            root.removeViewAt(1);
        player.setKeepScreenOn(false);
    }

    private void busy(String title) {
        page = Page.BUSY;
        clearPanel();
        TextView label = text(title + "…", 24, AQUA, true);
        label.setGravity(Gravity.CENTER);
        label.setBackgroundColor(INK);
        root.addView(label, MATCH_PARENT, MATCH_PARENT);
    }

    private final class Panel {
        final LinearLayout list = new LinearLayout(MainActivity.this);

        Panel(String title, String detail, String hint, String help) {
            clearPanel();
            LinearLayout row = new LinearLayout(MainActivity.this);
            row.setBackgroundColor(page == Page.LIBRARY ? INK : 0xed0c1120);
            row.setPadding(dp(60), dp(42), dp(60), dp(42));
            row.setGravity(Gravity.CENTER_VERTICAL);
            root.addView(row, MATCH_PARENT, MATCH_PARENT);
            LinearLayout info = new LinearLayout(MainActivity.this);
            info.setOrientation(LinearLayout.VERTICAL);
            info.setPadding(0, 0, dp(52), 0);
            row.addView(info, new LinearLayout.LayoutParams(0, WRAP_CONTENT, 1.22f));
            TextView brand = text(page == Page.LIBRARY ? "GONEO    /    NEO GEO" : "GONEO    /    PAUSED",
                    14, AQUA, true);
            brand.setLetterSpacing(.16f);
            info.addView(brand);
            TextView name = text(title, 36, PAPER, true);
            name.setMaxLines(2);
            name.setEllipsize(TextUtils.TruncateAt.END);
            name.setPadding(0, dp(9), 0, dp(18));
            info.addView(name);
            info.addView(text(detail, 18, MUTED, false));
            TextView heading = text(hint, 13, GOLD, true);
            heading.setLetterSpacing(.14f);
            heading.setPadding(0, dp(25), 0, dp(7));
            info.addView(heading);
            info.addView(text(help, 16, PAPER, false));
            ScrollView scroll = new ScrollView(MainActivity.this);
            row.addView(scroll, new LinearLayout.LayoutParams(0, WRAP_CONTENT, 1));
            list.setOrientation(LinearLayout.VERTICAL);
            scroll.addView(list, MATCH_PARENT, WRAP_CONTENT);
        }

        TextView action(String title, Runnable run) {
            TextView button = text(title, 19, PAPER, true);
            button.setFocusable(true);
            button.setSingleLine();
            button.setEllipsize(TextUtils.TruncateAt.END);
            button.setGravity(Gravity.CENTER_VERTICAL);
            button.setPadding(dp(22), 0, dp(16), 0);
            button.setOnClickListener(v -> run.run());
            button.setOnFocusChangeListener((v, focus) -> {
                GradientDrawable bg = new GradientDrawable();
                bg.setColor(focus ? GOLD : 0xff1a2741);
                bg.setCornerRadius(dp(6));
                v.setBackground(bg);
                button.setTextColor(focus ? INK : PAPER);
            });
            button.getOnFocusChangeListener().onFocusChange(button, false);
            LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(MATCH_PARENT, dp(48));
            params.bottomMargin = dp(6);
            list.addView(button, params);
            if (list.getChildCount() == 1)
                button.requestFocus();
            return button;
        }
    }
}
