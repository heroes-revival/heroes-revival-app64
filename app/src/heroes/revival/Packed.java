package heroes.revival;

import android.content.Context;
import java.io.*;
import java.nio.file.*;
import java.util.zip.*;

/** The game files the patcher put inside this app, when it did. */
final class Packed {
    static boolean inside(Context c) {
        try (InputStream in = c.getAssets().open("game-libs.zip")) {
            return true;
        } catch (IOException ex) {
            return false;
        }
    }
    private static File root(Context c) { return new File(c.getFilesDir(), "root"); }
    static File game(Context c) { return new File(root(c), "data/app/game.apk"); }

    /** Changes every time the app is installed or updated. */
    private static String version(Context c) throws Exception {
        return "" + c.getPackageManager().getPackageInfo(c.getPackageName(), 0).lastUpdateTime;
    }
    static boolean ready(Context c) {
        try {
            return new String(Files.readAllBytes(new File(root(c), "ready-packed").toPath()), "UTF-8").equals(version(c));
        } catch (Exception ex) {
            return false;
        }
    }
    static void unpack(Context c) throws Exception {
        File root = root(c), lib = new File(root, "data/lib");
        if (c.getFilesDir().getUsableSpace() < (300L << 20)) throw new IOException("Free at least 300 MB on this phone.");
        for (File dir : new File[]{lib, game(c).getParentFile(), new File(root, "data/files"), new File(root, "tmp")})
            Files.createDirectories(dir.toPath());
        try (InputStream in = c.getAssets().open("game.apk")) {
            Files.copy(in, game(c).toPath(), StandardCopyOption.REPLACE_EXISTING);
        }
        try (ZipInputStream z = new ZipInputStream(c.getAssets().open("game-libs.zip"))) {
            for (ZipEntry e; (e = z.getNextEntry()) != null;) {
                if (!e.getName().matches("lib[A-Za-z0-9_-]+\\.so")) throw new IOException("Unexpected file " + e.getName());
                Files.copy(z, new File(lib, e.getName()).toPath(), StandardCopyOption.REPLACE_EXISTING);
            }
        }
        Files.write(new File(root, "ready-packed").toPath(), version(c).getBytes("UTF-8")); // last
    }
}
