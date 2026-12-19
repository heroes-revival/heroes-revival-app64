package heroes.revival;

import android.app.Activity;
import android.graphics.PixelFormat;
import android.opengl.GLSurfaceView;
import android.os.Bundle;
import android.view.*;
import android.widget.*;
import java.io.*;
import android.content.Intent;
import java.util.concurrent.ConcurrentLinkedQueue;
import javax.microedition.khronos.egl.EGLConfig;
import javax.microedition.khronos.opengles.GL10;

public final class Main extends Activity implements GLSurfaceView.Renderer {
    Setup setup;
    static native String start(String root, String libs, String net, String log, int w, int h);
    static native String frame();
    static native void touch(int id, int action, int x, int y);
    static native String lifecycle(int op, int w, int h);
    static native int audioInfo(int index);
    static native int audioBlock(java.nio.ByteBuffer buffer);
    static native String video();
    static native void videoDone();

    final ConcurrentLinkedQueue<float[]> events = new ConcurrentLinkedQueue<>();
    FrameLayout layout;
    GLSurfaceView view;
    TextView status;
    File root, log;
    boolean started, failed, first = true, newContext, paused;
    int width, height;
    long nextFrame;
    volatile Sound sound;
    Opening opening;
    boolean foreground;
    volatile boolean destroyed;

    void note(String text) {
        android.util.Log.i("HeroesRevival",text);
        try(PrintWriter out=new PrintWriter(new FileWriter(log,true))) {out.println(text);}
        catch(IOException ex) {android.util.Log.e("HeroesRevival","log",ex);}
    }

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        root = new File(getFilesDir(), "root");
        log = new File(getFilesDir(), "log.txt");
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        WindowManager.LayoutParams screen=getWindow().getAttributes();
        screen.preferredRefreshRate=60; // the game was made for 60 pictures a second
        getWindow().setAttributes(screen);
        immersive();
        if (Setup.installed(this)) startGameView();
        else {
            setup = new Setup(this);
            setup.attach();
        }
    }
    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request,result,data);
        if(request==Setup.PICK && setup!=null) setup.result(result,data);
    }
    @Override public void onBackPressed() {
        if(setup==null || !setup.busy()) super.onBackPressed();
    }
    void startGameView() {
        if(view!=null || destroyed) return;
        setup=null;
        System.loadLibrary("heroes");
        layout = new FrameLayout(this);
        view = new GLSurfaceView(this);
        view.setEGLContextClientVersion(1);
        view.setEGLConfigChooser(8,8,8,8,16,0);
        view.getHolder().setFormat(PixelFormat.RGBA_8888);
        view.setPreserveEGLContextOnPause(true);
        view.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob) -> {
            int w=r-l, h=b-t;
            if (w<=0 || h<=0 || (w==or-ol && h==ob-ot)) return;
            float scale=Math.min(1f, Math.min(960f/w,1440f/h));
            view.getHolder().setFixedSize(Math.round(w*scale),Math.round(h*scale));
        });
        view.setOnTouchListener(this::input);
        layout.addView(view);
        status = new TextView(this);
        status.setGravity(Gravity.CENTER);
        status.setTextColor(0xffffffff);
        status.setBackgroundColor(0xff000000);
        status.setText("Starting...");
        layout.addView(status);
        view.setRenderer(this);
        setContentView(layout);
    }
    void immersive() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN |
            View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY |
            View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN |
            View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }
    @Override public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (focus) immersive();
    }
    boolean input(View v, MotionEvent e) {
        int action=e.getActionMasked();
        boolean all=action==MotionEvent.ACTION_MOVE || action==MotionEvent.ACTION_CANCEL;
        int a=action==MotionEvent.ACTION_MOVE ? 2 :
            (action==MotionEvent.ACTION_DOWN || action==MotionEvent.ACTION_POINTER_DOWN ? 0 : 1);
        for(int i=0;i<e.getPointerCount();i++) if(all || i==e.getActionIndex())
            events.add(new float[]{e.getPointerId(i),a,e.getX(i)/v.getWidth(),e.getY(i)/v.getHeight()});
        return true;
    }
    boolean error(String msg) {
        if(msg==null) return false;
        failed=true;
        if(sound!=null) sound.finish();
        runOnUiThread(()->{status.setText(msg);status.setVisibility(View.VISIBLE);});
        return true;
    }
    public void onSurfaceCreated(GL10 gl,EGLConfig config) { newContext=true; }
    public void onSurfaceChanged(GL10 gl,int w,int h) {
        if(failed || w<=0 || h<=0) return;
        if(started && !newContext && w==width && h==height) return;
        width=w; height=h; newContext=false;
        if(started) {error(lifecycle(2,w,h));return;}
        try {
            started=!error(start(root.getPath(),new File(root,"data/lib").getPath(),
                Server.start(this),log.getPath(),w,h));
        } catch(Exception ex) {
            try(PrintWriter out=new PrintWriter(new FileWriter(log,true))) {ex.printStackTrace(out);}
            catch(IOException ignored) {android.util.Log.e("HeroesRevival","log",ignored);}
            error(ex.toString());
        }
    }
    public void onDrawFrame(GL10 gl) {
        if(!started || failed || destroyed) return;
        // Some screens stay at 90 or 120 Hz whatever the app asks.
        long now=System.nanoTime();
        if(nextFrame-now>2000000L && nextFrame-now<20000000L) {
            try {Thread.sleep((nextFrame-now)/1000000L);} catch(InterruptedException ignored) {}
            now=System.nanoTime();
        }
        nextFrame=Math.max(nextFrame,now-4000000L)+16666667L;
        if(paused) {
            paused=false;
            if(error(lifecycle(1,0,0))) return;
            if(sound!=null) sound.enable(true);
        }
        for(int n=0;n<256;n++) {
            float[] e=events.poll();
            if(e==null) break;
            touch((int)e[0],(int)e[1],(int)(e[2]*width),(int)(e[3]*height));
        }
        if(error(frame())) return;
        if(first) {
            first=false;
            sound=new Sound(this);
            sound.start();
            runOnUiThread(()->{
                status.setVisibility(View.GONE);
                if(destroyed) sound.finish();
                else sound.enable(foreground);
            });
        }
        String file=video();
        if(file!=null) runOnUiThread(()->{
            if(destroyed) return;
            if(opening!=null) opening.finish();
            opening=new Opening(this,file);
            opening.suspend(!foreground);
        });
    }
    @Override protected void onPause() {
        foreground=false;
        if(view==null) {super.onPause();return;}
        if(opening!=null) opening.suspend(true);
        if(sound!=null) sound.enable(false);
        view.queueEvent(()->{
            if(started && !failed && !paused) {
                paused=true;
                error(lifecycle(0,0,0));
            }
        });
        view.onPause();
        super.onPause();
    }
    @Override protected void onResume() {
        super.onResume();
        foreground=true;
        if(setup!=null) setup.render();
        if(view!=null) view.onResume();
        if(opening!=null) opening.suspend(false);
    }
    @Override protected void onDestroy() {
        destroyed=true;
        if(setup!=null) setup.detach();
        if(sound!=null) sound.finish();
        if(opening!=null) opening.finish();
        if(isFinishing()) Server.stop();
        super.onDestroy();
    }
}
