package local.nassimhub;

import android.app.Activity;
import android.content.Intent;
import android.hardware.Camera;
import android.os.Bundle;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.WindowManager;
import android.widget.Toast;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

@SuppressWarnings("deprecation")
public final class ScanActivity extends Activity implements SurfaceHolder.Callback {
    private final ExecutorService decoder = Executors.newSingleThreadExecutor();
    private final AtomicBoolean busy = new AtomicBoolean();
    private Camera camera;
    private SurfaceHolder holder;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        SurfaceView preview = new SurfaceView(this);
        preview.getHolder().addCallback(this);
        setContentView(preview);
        Toast.makeText(this, "将一次性配对码放在取景框中央", Toast.LENGTH_SHORT).show();
    }

    @Override public void surfaceCreated(SurfaceHolder target) { holder = target; start(); }
    @Override public void surfaceChanged(SurfaceHolder target, int format, int w, int h) {}
    @Override public void surfaceDestroyed(SurfaceHolder target) { holder = null; stop(); }
    @Override protected void onResume() { super.onResume(); start(); }
    @Override protected void onPause() { stop(); super.onPause(); }
    @Override protected void onDestroy() { decoder.shutdownNow(); super.onDestroy(); }

    private void stop() {
        if (camera == null) return;
        camera.setPreviewCallback(null);
        camera.release();
        camera = null;
    }

    private void start() {
        if (holder == null || camera != null || isFinishing()) return;
        try {
            camera = Camera.open();
            Camera.Parameters parameters = camera.getParameters();
            if (parameters.getSupportedFocusModes().contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) {
                parameters.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
                camera.setParameters(parameters);
            }
            Camera.Size size = parameters.getPreviewSize();
            Camera.CameraInfo info = new Camera.CameraInfo();
            Camera.getCameraInfo(0, info);
            camera.setDisplayOrientation((info.orientation - 90 * getWindowManager().getDefaultDisplay().getRotation() + 360) % 360);
            camera.setPreviewDisplay(holder);
            camera.setPreviewCallback((pixels, source) -> {
                if (source != camera || pixels == null || !busy.compareAndSet(false, true)) return;
                byte[] copy = pixels.clone();
                decoder.execute(() -> {
                    try {
                        String raw = Protocol.readQR(copy, size.width, size.height);
                        if (raw.length() <= 4096) runOnUiThread(() -> {
                            if (source != camera || isFinishing()) return;
                            setResult(RESULT_OK, new Intent().putExtra("payload", raw));
                            stop();
                            finish();
                        });
                    } catch (Exception unreadable) {
                        // Partial QR frames are normal. No frame or credential is logged.
                    } finally { busy.set(false); }
                });
            });
            camera.startPreview();
        } catch (Exception unavailable) {
            stop();
            Toast.makeText(this, "无法打开相机，请检查授权或改用网页登录", Toast.LENGTH_LONG).show();
            finish();
        }
    }
}
