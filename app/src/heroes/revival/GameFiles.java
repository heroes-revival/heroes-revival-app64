package heroes.revival;

import java.io.*;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.Enumeration;
import java.util.zip.*;

/** Private installation paths. No cleanup ever traverses the server or the guest root. */
final class GameFiles {
    static final long LIMIT = 2L << 30;
    static final long MIN_FREE = 1536L << 20;
    private static final String PREFIX = "game-files/";
    private static final String ABI = "lib/armeabi-v7a/";
    final File home, root, live, staging, old, ready;
    private final byte[] buffer = new byte[65536];

    GameFiles(File files) {
        home = new File(files, "server");
        root = new File(files, "root");
        live = new File(home, "game-files");
        staging = new File(home, "new");
        old = new File(home, "old");
        ready = new File(root, "ready-1");
    }

    interface Progress { void update(String name, long bytes); }

    private static void removeTree(File tree) throws IOException {
        if (!Files.exists(tree.toPath(), LinkOption.NOFOLLOW_LINKS)) return;
        // walkFileTree does not follow symlinks.
        Files.walkFileTree(tree.toPath(), new SimpleFileVisitor<Path>() {
            @Override public FileVisitResult visitFile(Path p, BasicFileAttributes a) throws IOException {
                Files.delete(p);
                return FileVisitResult.CONTINUE;
            }
            @Override public FileVisitResult postVisitDirectory(Path p, IOException problem) throws IOException {
                if (problem != null) throw problem;
                Files.delete(p);
                return FileVisitResult.CONTINUE;
            }
        });
    }

    boolean existing() { return new File(live, "index.json").isFile(); }

    void recover() throws IOException {
        Files.createDirectories(home.toPath());
        removeTree(staging);
        if (old.exists() && !ready.isFile()) {
            // Crash between renames or during patching. Keep the previous copy.
            if (live.exists()) Files.move(live.toPath(), staging.toPath());
            Files.move(old.toPath(), live.toPath());
            removeTree(staging);
        }
    }

    void checkSpace() throws IOException {
        if (home.getUsableSpace() < MIN_FREE)
            throw new IOException("Free at least 1.5 GB of storage, then try again.");
    }

    static File client(File dir) throws IOException {
        if (!new File(dir, "index.json").isFile())
            throw new IOException("The zip is missing game-files/index.json.");
        File[] apks = new File(dir, "client").listFiles(f ->
            f.getName().endsWith(".apk") && Files.isRegularFile(f.toPath(), LinkOption.NOFOLLOW_LINKS));
        if (apks == null || apks.length != 1)
            throw new IOException("Expected exactly one APK in game-files/client/.");
        return apks[0];
    }

    // Read even skipped entries through the same limit. ZipInputStream.closeEntry()
    // would otherwise inflate arbitrary amounts of uncounted data.
    void importZip(InputStream source, Progress progress) throws IOException {
        Files.createDirectory(staging.toPath());
        Path base = staging.toPath().toAbsolutePath().normalize();
        long total = 0;
        try (ZipInputStream zip = new ZipInputStream(new BufferedInputStream(source, buffer.length))) {
            for (ZipEntry entry; (entry = zip.getNextEntry()) != null;) {
                String name = entry.getName();
                if (name.startsWith("/") || name.indexOf('\\') >= 0 || name.indexOf('\0') >= 0 ||
                    ("/" + name + "/").contains("/../"))
                    throw new IOException("Unsafe path in zip.");
                if (entry.getSize() > LIMIT - total) throw tooLarge();
                Path file = null;
                if (name.startsWith(PREFIX) && !name.equals(PREFIX)) {
                    String relative = name.substring(PREFIX.length());
                    Path dest = base.resolve(relative).normalize();
                    if (!dest.startsWith(base) || dest.equals(base))
                        throw new IOException("Unsafe path in zip.");
                    if (entry.isDirectory()) Files.createDirectories(dest);
                    else {
                        Files.createDirectories(dest.getParent());
                        file = dest;
                    }
                }
                try (OutputStream out = file == null ? null :
                        Files.newOutputStream(file, StandardOpenOption.CREATE_NEW)) {
                    for (int count; (count = zip.read(buffer)) != -1;) {
                        total += count;
                        if (total > LIMIT) throw tooLarge();
                        if (out != null) out.write(buffer, 0, count);
                        progress.update(name, total);
                    }
                }
            }
        }
        client(staging);
        if (live.exists()) Files.move(live.toPath(), old.toPath());
        Files.move(staging.toPath(), live.toPath());
    }

    private static IOException tooLarge() {
        return new IOException("The uncompressed files exceed 2 GB.");
    }

    void prepareDirectories() throws IOException {
        for (String d : new String[]{"data/app", "data/lib", "data/files", "tmp"})
            Files.createDirectories(new File(root, d).toPath());
        Files.createDirectories(new File(home, "rules").toPath());
    }

    void extractLibraries(File original) throws IOException {
        File dir = new File(root, "data/lib");
        int found = 0;
        long total = 0;
        try (ZipFile zip = new ZipFile(original)) {
            for (Enumeration<? extends ZipEntry> it = zip.entries(); it.hasMoreElements();) {
                ZipEntry entry = it.nextElement();
                String name = entry.getName();
                if (!name.startsWith(ABI) || !name.endsWith(".so") || entry.isDirectory()) continue;
                String leaf = name.substring(ABI.length());
                if (leaf.contains("/") || leaf.contains("\\")) continue;
                File tmp = File.createTempFile("library-", ".tmp", dir);
                try {
                    try (InputStream in = zip.getInputStream(entry);
                         OutputStream out = new FileOutputStream(tmp)) {
                        for (int n; (n = in.read(buffer)) != -1;) {
                            total += n;
                            if (total > LIMIT) throw tooLarge();
                            out.write(buffer, 0, n);
                        }
                    }
                    Files.move(tmp.toPath(), new File(dir, leaf).toPath(), StandardCopyOption.REPLACE_EXISTING);
                    found++;
                } finally { tmp.delete(); }
            }
        }
        if (found == 0) throw new IOException("No ARM libraries in the original APK.");
    }

    void commit() throws IOException {
        if (!new File(root, "data/app/game.apk").isFile())
            throw new IOException("The patched APK was not created.");
        Files.createFile(ready.toPath());
    }

    void discardOld() throws IOException { removeTree(old); }
}
