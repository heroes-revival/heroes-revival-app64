package heroes.revival;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import android.view.Gravity;
import android.view.View;
import android.widget.*;
import java.io.*;
import java.nio.file.*;
import java.util.Locale;

/** The worker owns only the application context. Activities attach to its UI state. */
final class Setup {
    static final int PICK = 401;
    private enum State { CHECKING, CHOOSE, WORKING, ERROR, READY }
    private static final Handler UI = new Handler(Looper.getMainLooper());
    private static Setup current;
    private static State state;
    // Android can deliver a picker result before a recreated process finishes checking storage.
    private static Uri pendingSelection;
    private static String message = "";

    private final Main activity;
    private final TextView intro, detail;
    private final ProgressBar progress;
    private final Button button;

    static boolean installed(Context c) {
        return Packed.inside(c) ? Packed.ready(c) : new File(c.getFilesDir(), "root/ready-1").isFile();
    }

    Setup(Main activity) {
        this.activity = activity;
        ScrollView scroll = new ScrollView(activity);
        scroll.setFillViewport(true);
        scroll.setBackgroundColor(0xff101824);
        LinearLayout box = new LinearLayout(activity);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER_VERTICAL);
        int pad = (int)(28 * activity.getResources().getDisplayMetrics().density);
        box.setPadding(pad, pad, pad, pad);
        scroll.addView(box);
        TextView title = text("Heroes Revival", 29, 0xffffffff);
        title.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
        box.addView(title);
        intro = text("This app does not include the game. Choose your heroes-game-files zip.", 17, 0xffdfe8f5);
        intro.setPadding(0, pad, 0, pad);
        box.addView(intro);
        progress = new ProgressBar(activity, null, android.R.attr.progressBarStyleHorizontal);
        progress.setIndeterminate(true);
        box.addView(progress, -1, -2);
        detail = text("", 15, 0xffc6d9ee);
        detail.setPadding(0, pad/2, 0, pad);
        box.addView(detail);
        button = new Button(activity);
        button.setAllCaps(false);
        button.setOnClickListener(v -> {
            if (state == State.ERROR) run(activity.getApplicationContext(), null, true);
            else if (state == State.CHOOSE) choose();
        });
        box.addView(button, -1, -2);
        activity.setContentView(scroll);
    }

    private TextView text(String s, int size, int color) {
        TextView t = new TextView(activity);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(color);
        t.setLineSpacing(0, 1.15f);
        return t;
    }

    void attach() {
        current = this;
        if (state == null) run(activity.getApplicationContext(), null, false);
        else render();
    }

    void detach() { if (current == this) current = null; }
    boolean busy() { return state == State.CHECKING || state == State.WORKING; }

    private static void show(State next, String text) {
        if (next == State.READY || next == State.ERROR) pendingSelection = null;
        state = next;
        message = text;
        if (current != null) current.render();
    }

    void render() {
        if (state == State.READY) {
            if (activity.foreground && !activity.isFinishing() && !activity.isDestroyed()) {
                detach();
                activity.startGameView();
            }
            return;
        }
        intro.setVisibility(state == State.CHOOSE ? View.VISIBLE : View.GONE);
        detail.setText(message);
        detail.setVisibility(message.isEmpty() ? View.GONE : View.VISIBLE);
        progress.setVisibility(busy() ? View.VISIBLE : View.GONE);
        button.setVisibility(busy() ? View.GONE : View.VISIBLE);
        button.setText(state == State.ERROR ? "Try again" : "Choose file");
    }

    private void choose() {
        try {
            Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
            activity.startActivityForResult(i, PICK);
        } catch (RuntimeException ex) { show(State.ERROR, failure(ex)); }
    }

    void result(int code, Intent data) {
        if (state == State.CHECKING) {
            if (code == Activity.RESULT_OK && data != null) pendingSelection = data.getData();
            return;
        }
        if (state == State.WORKING || state == State.READY) return;
        if (code != Activity.RESULT_OK || data == null || data.getData() == null) {
            show(State.CHOOSE, "");
            return;
        }
        run(activity.getApplicationContext(), data.getData(), false);
    }

    private static String failure(Exception ex) {
        Log.e("HeroesSetup", "Installation failed", ex);
        String msg = ex.getMessage();
        if (msg == null || msg.trim().isEmpty()) msg = "Check your game files and free storage.";
        return "Could not continue: " + msg;
    }

    private static void status(String msg) {
        UI.post(() -> show(State.WORKING, msg));
    }

    // Only the main looper changes state, including after a configuration change.
    private static void run(Context context, Uri uri, boolean retry) {
        if (state == State.WORKING || state == State.CHECKING) return;
        show(State.CHECKING, "Checking files…");
        new Thread(() -> {
            if (Packed.inside(context)) {
                try {
                    status("Preparing game files…");
                    Packed.unpack(context);
                    UI.post(() -> show(State.READY, ""));
                } catch (Exception ex) {
                    String error = failure(ex);
                    UI.post(() -> show(State.ERROR, error));
                }
                return;
            }
            GameFiles files = new GameFiles(context.getFilesDir());
            boolean imported = false;
            try {
                if (!files.ready.isFile()) {
                    files.recover();
                    if (!files.existing()) {
                        files.checkSpace();
                        if (uri == null) {
                            UI.post(() -> {
                                show(State.CHOOSE, "");
                                if (pendingSelection != null) {
                                    Uri selected = pendingSelection;
                                    pendingSelection = null;
                                    run(context, selected, false);
                                } else if (retry && current != null && current.activity.foreground) current.choose();
                            });
                            return;
                        }
                        status("Opening zip…");
                        try (InputStream in = context.getContentResolver().openInputStream(uri)) {
                            if (in == null) throw new IOException("Cannot open the selected zip.");
                            files.importZip(in, new CopyProgress());
                            imported = true;
                        }
                    }
                    prepare(context, files);
                    files.commit();
                }
                try { files.discardOld(); }
                catch (IOException cleanup) { Log.w("HeroesSetup", "Backup retained", cleanup); }
                UI.post(() -> show(State.READY, ""));
            } catch (Exception ex) {
                if (!files.ready.isFile()) {
                    try {
                        if (imported && !files.old.exists())
                            Files.move(files.live.toPath(), files.staging.toPath());
                        files.recover();
                    } catch (Exception rollback) { ex.addSuppressed(rollback); }
                }
                String error = failure(ex);
                UI.post(() -> show(State.ERROR, error));
            }
        }, "Install game files").start();
    }

    private static final class CopyProgress implements GameFiles.Progress {
        long last;
        @Override public void update(String name, long bytes) {
            long now = android.os.SystemClock.elapsedRealtime();
            if (last != 0 && now - last < 120) return;
            last = now;
            String file = name.substring(name.lastIndexOf('/') + 1);
            if (file.length() > 80) file = file.substring(0, 77) + "…";
            status(String.format(Locale.US, "Copying %.1f MB\n%s", bytes / 1048576.0, file));
        }
    }

    private static void prepare(Context context, GameFiles files) throws Exception {
        status("Preparing game files…");
        File original = GameFiles.client(files.live);
        files.prepareDirectories();
        try (InputStream in = context.getAssets().open("known-builds.json")) {
            Files.copy(in, new File(files.home, "rules/known-builds.json").toPath(),
                StandardCopyOption.REPLACE_EXISTING);
        }
        File output = new File(files.root, "data/app/game.apk");
        ProcessBuilder b = new ProcessBuilder(context.getApplicationInfo().nativeLibraryDir + "/libpatch.so",
            "-out", output.getPath(), original.getPath(), "http://127.0.0.1:" + Server.PORT);
        b.environment().put("REVIVAL_HOME", files.home.getPath());
        b.environment().put("TMPDIR", context.getCacheDir().getPath());
        Process patch = b.directory(files.home).redirectErrorStream(true).start();
        String last = "";
        try {
            patch.getOutputStream().close();
            try (BufferedReader lines = new BufferedReader(new InputStreamReader(patch.getInputStream(), "UTF-8"))) {
                for (String line; (line = lines.readLine()) != null;)
                    if (!line.trim().isEmpty()) last = line.trim();
            }
            int code = patch.waitFor();
            if (code != 0) throw new IOException(last.isEmpty() ? "Patch failed (exit " + code + ")." : last);
        } finally {
            if (patch.isAlive()) patch.destroy();
        }
        status("Installing libraries…");
        files.extractLibraries(original);
    }
}
