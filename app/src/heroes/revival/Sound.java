package heroes.revival;

import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioTrack;
import android.os.Process;
import java.nio.ByteBuffer;

/** The worker owns the track. The UI never waits for the guest CPU. */
final class Sound extends Thread {
    private final Main owner;
    private volatile boolean active, quit;

    Sound(Main owner) { super("FMOD PCM"); this.owner=owner; }
    synchronized void enable(boolean value) { active=value; notifyAll(); }
    synchronized void finish() { quit=true; notifyAll(); }
    private synchronized void awaitActive() throws InterruptedException {
        while (!active && !quit) wait();
    }
    @Override public void run() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO);
        try {
            while (!quit) {
                awaitActive();
                if (quit) return;
                int mixer=Main.audioInfo(3);
                if (mixer<0) return;
                if (mixer==0) { Thread.sleep(40); continue; }
                int rate=Main.audioInfo(0), frames=Main.audioInfo(1);
                int blocks=Main.audioInfo(2), channels=Main.audioInfo(4);
                owner.note("FMOD rate="+rate+" frames="+frames+" blocks="+blocks+" channels="+channels);
                if (rate<8000 || rate>192000 || frames<1 || frames>65536 ||
                    blocks<1 || blocks>256 || (channels!=1 && channels!=2)) {
                    owner.note("FMOD: unsupported PCM configuration");
                    return;
                }
                int mask=channels==1 ? AudioFormat.CHANNEL_OUT_MONO : AudioFormat.CHANNEL_OUT_STEREO;
                int pcm=AudioFormat.ENCODING_PCM_16BIT;
                int size=frames*channels*2;
                int min=AudioTrack.getMinBufferSize(rate,mask,pcm);
                if (min<=0) throw new IllegalStateException("AudioTrack minimum="+min);
                ByteBuffer buffer=ByteBuffer.allocateDirect(size);
                AudioTrack track=new AudioTrack.Builder()
                    .setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_GAME)
                        .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                    .setAudioFormat(new AudioFormat.Builder().setSampleRate(rate)
                        .setChannelMask(mask).setEncoding(pcm).build())
                    .setBufferSizeInBytes(Math.max(min,size*blocks))
                    .setTransferMode(AudioTrack.MODE_STREAM).build();
                try {
                    track.play();
                    while (active && !quit && Main.audioInfo(3)>0) {
                        buffer.clear();
                        if (Main.audioBlock(buffer)!=size) return;
                        while (active && !quit && buffer.hasRemaining()) {
                            int n=track.write(buffer,buffer.remaining(),AudioTrack.WRITE_BLOCKING);
                            if(n<0) throw new IllegalStateException("AudioTrack write="+n);
                            if(n==0) Thread.sleep(2);
                        }
                    }
                } finally {
                    track.release();
                }
            }
        } catch(Exception ex) { owner.note("FMOD stopped: "+ex); }
    }
}
