package heroes.revival;

import android.content.Context;
import java.io.*;
import java.net.*;

/** The game server, as a program of its own next to the game: no computer needed. */
final class Server {
    static final int PORT = 18080;
    private static Process process;

    /** Starts it when its folder holds the game files. Returns the address the game must use. */
    static String start(Context c) throws Exception {
        File home = new File(c.getFilesDir(), "server");
        if (!answers()) { // one from before may still be there
            ProcessBuilder b = new ProcessBuilder(c.getApplicationInfo().nativeLibraryDir + "/libplay.so");
            b.environment().put("REVIVAL_HOME", home.getPath());
            b.environment().put("HOME", home.getPath());
            b.environment().put("TMPDIR", c.getCacheDir().getPath());
            b.environment().put("TZ", java.util.TimeZone.getDefault().getID());
            if (Packed.inside(c)) { // the server reads the game files where they are
                b.environment().put("REVIVAL_DATA", c.getPackageCodePath());
                b.environment().put("REVIVAL_APP", Packed.game(c).getPath());
            }
            home.mkdirs();
            b.directory(home).redirectErrorStream(true).redirectOutput(new File(home, "server.txt"));
            process = b.start();
            process.getOutputStream().close();
            long end = System.currentTimeMillis() + 20000;
            while (!answers()) {
                if (!process.isAlive() || System.currentTimeMillis() > end)
                    throw new IOException("The game server did not start; see server.txt");
                Thread.sleep(50);
            }
        }
        return "127.0.0.1:" + PORT;
    }
    static void stop() {
        if (process != null) process.destroy(); // it saves after every step
        process = null;
    }
    private static boolean answers() {
        try (Socket s = new Socket()) {
            s.connect(new InetSocketAddress("127.0.0.1", PORT), 200);
            return true;
        } catch (IOException e) {
            return false;
        }
    }
}
