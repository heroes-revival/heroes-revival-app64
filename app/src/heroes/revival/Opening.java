package heroes.revival;

import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.view.*;
import android.widget.FrameLayout;
import java.io.*;
import java.nio.file.*;
import java.util.zip.*;

/** UI-thread playback. Only extraction of the nested APK asset runs off-thread. */
final class Opening extends FrameLayout implements TextureView.SurfaceTextureListener {
    final Main owner;
    final TextureView picture;
    MediaPlayer player;
    Surface surface;
    File clip;
    boolean ended, prepared, suspended;
    int movieW, movieH;

    Opening(Main owner,String name) {
        super(owner);
        this.owner=owner;
        setBackgroundColor(0xff000000);
        setClickable(true);
        setOnClickListener(v->finish());
        picture=new TextureView(owner);
        picture.setSurfaceTextureListener(this);
        addView(picture,new LayoutParams(-1,-1,Gravity.CENTER));
        owner.layout.addView(this);
        new Thread(()->extract(name),"Opening asset").start();
    }
    void extract(String name) {
        File tmp=null;
        try(ZipFile apk=new ZipFile(new File(owner.root,"data/app/game.apk"))) {
            String path=name.startsWith("assets/")?name:"assets/"+name;
            ZipEntry entry=apk.getEntry(path);
            if(entry==null) throw new FileNotFoundException(path);
            tmp=File.createTempFile("opening-",".mp4",owner.getCacheDir());
            try(InputStream in=apk.getInputStream(entry)) {
                Files.copy(in,tmp.toPath(),StandardCopyOption.REPLACE_EXISTING);
            }
            File ready=tmp;
            owner.runOnUiThread(()->{
                if(ended) { ready.delete(); return; }
                clip=ready;
                prepare();
            });
        } catch(Exception ex) {
            if(tmp!=null) tmp.delete();
            owner.note("Opening "+name+": "+ex);
            owner.runOnUiThread(this::finish);
        }
    }
    void prepare() {
        if(ended || clip==null || surface==null || player!=null) return;
        try {
            player=new MediaPlayer();
            player.setSurface(surface);
            player.setDataSource(clip.getPath());
            player.setOnVideoSizeChangedListener((p,w,h)->{movieW=w;movieH=h;fit();});
            player.setOnPreparedListener(p->{prepared=true;resumeIfReady();});
            player.setOnCompletionListener(p->finish());
            player.setOnErrorListener((p,what,extra)->{
                owner.note("MediaPlayer error "+what+"/"+extra);
                finish();
                return true;
            });
            player.prepareAsync();
        } catch(Exception ex) { owner.note("Opening: "+ex); finish(); }
    }
    void fit() {
        if(movieW<=0 || movieH<=0 || getWidth()==0 || getHeight()==0) return;
        float scale=Math.min((float)getWidth()/movieW,(float)getHeight()/movieH);
        picture.setLayoutParams(new LayoutParams(Math.round(movieW*scale),
            Math.round(movieH*scale),Gravity.CENTER));
    }
    @Override protected void onSizeChanged(int w,int h,int ow,int oh) { fit(); }
    void resumeIfReady() {
        if(!ended && !suspended && prepared && surface!=null) player.start();
    }
    void suspend(boolean value) {
        suspended=value;
        if(value && prepared && !ended && player.isPlaying()) player.pause();
        if(!value) resumeIfReady();
    }
    void finish() {
        if(ended) return;
        ended=true;
        if(player!=null) { player.release(); player=null; }
        if(clip!=null) clip.delete();
        owner.layout.removeView(this);
        owner.opening=null;
        owner.view.queueEvent(Main::videoDone);
    }
    public void onSurfaceTextureAvailable(SurfaceTexture t,int w,int h) {
        surface=new Surface(t);
        if(player==null) prepare();
        else { player.setSurface(surface); resumeIfReady(); }
    }
    public boolean onSurfaceTextureDestroyed(SurfaceTexture t) {
        if(player!=null) {
            if(prepared && player.isPlaying()) player.pause();
            player.setSurface(null);
        }
        if(surface!=null) { surface.release(); surface=null; }
        return true;
    }
    public void onSurfaceTextureSizeChanged(SurfaceTexture t,int w,int h) {}
    public void onSurfaceTextureUpdated(SurfaceTexture t) {}
}
