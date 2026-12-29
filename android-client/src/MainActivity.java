package local.nassimhub;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.net.*;
import android.os.*;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import java.io.ByteArrayInputStream;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class MainActivity extends Activity {
    private static final int CAMERA = 1, MIC = 2, NOTIFY = 3, SCAN = 4;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private volatile String origin;
    private SharedPreferences prefs;
    private LinearLayout root;
    private TextView status;
    private WebView web;
    private WebMessagePort port;
    private Alerts alerts;
    private PermissionRequest microphone;
    private String pendingAnswer;
    private boolean loading, failed, active, ready, microphoneApproved;
    private int generation, retries;
    private final Runnable retry = () -> {
        if (active && failed && !loading && origin != null) connect(null);
    };
    private final ConnectivityManager.NetworkCallback network = new ConnectivityManager.NetworkCallback() {
        @Override public void onAvailable(Network current) {
            handler.post(() -> {
                if (!active) return;
                if (failed) retry.run();
                else send("online");
            });
        }
    };

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        prefs = getPreferences(MODE_PRIVATE);
        alerts = new Alerts(this);
        alerts.clear();
        root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setOnApplyWindowInsetsListener((view, insets) -> {
            view.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
            return insets;
        });
        setContentView(root);
        getSystemService(ConnectivityManager.class).registerDefaultNetworkCallback(network);
        origin = prefs.getString("origin", null);
        if (origin == null) landing();
        else { workspace(); connect(null); }
    }

    private Button button(LinearLayout parent, String title, Runnable run) {
        Button button = new Button(this);
        button.setText(title);
        button.setOnClickListener(v -> run.run());
        parent.addView(button);
        return button;
    }

    private void landing() {
        root.removeAllViews();
        TextView intro = new TextView(this);
        intro.setText("\n  NasSimHub\n\n  扫描网页生成的五分钟配对码，或手动登录可信 HTTPS 站点。");
        intro.setTextSize(18);
        root.addView(intro);
        button(root, "扫码配对", () -> permission(Manifest.permission.CAMERA, CAMERA));
        EditText server = new EditText(this);
        server.setHint("https://nas.example.com");
        server.setSingleLine(true);
        root.addView(server);
        button(root, "网页登录", () -> {
            try { confirm(Protocol.origin(server.getText().toString().trim()), null); }
            catch (RuntimeException invalid) { toast("请输入 HTTPS 站点根地址，不含路径或账号"); }
        });
    }

    private void confirm(String host, Enrollment invitation) {
        new AlertDialog.Builder(this).setTitle(invitation == null ? "登录此站点？" : "配对到此站点？")
            .setMessage(host + "\n请核对域名与端口。仅连接自己信任的服务器。")
            .setNegativeButton("取消", null).setPositiveButton("确认", (dialog, which) -> {
                origin = host;
                prefs.edit().putBoolean("paired", invitation != null).apply();
                workspace();
                CookieManager.getInstance().removeAllCookies(done -> {
                    if (host.equals(origin) && !isDestroyed()) connect(invitation);
                });
            }).show();
    }

    private void workspace() {
        root.removeAllViews();
        LinearLayout bar = new LinearLayout(this);
        root.addView(bar);
        button(bar, "重连", () -> {
            if (loading) return;
            new AlertDialog.Builder(this).setMessage("重连将关闭当前网页和进行中的通话。")
                .setNegativeButton("取消", null).setPositiveButton("重连", (d, i) -> {
                    retries = 0;
                    disposeWeb();
                    connect(null);
                }).show();
        });
        button(bar, "通知", () -> {
            if (alerts.enabled()) setNotifications(false);
            else new AlertDialog.Builder(this).setMessage("在应用运行时接收来电、短信和设备提醒。系统暂停应用后可能收不到。")
                .setNegativeButton("取消", null).setPositiveButton("开启", (d, i) -> {
                    if (Build.VERSION.SDK_INT >= 33) permission(Manifest.permission.POST_NOTIFICATIONS, NOTIFY);
                    else setNotifications(true);
                }).show();
        });
        button(bar, "断开", () -> new AlertDialog.Builder(this).setMessage("清除此站点的本机数据，并尝试撤销扫码配对？")
            .setNegativeButton("取消", null).setPositiveButton("断开", (d, i) -> disconnect()).show());
        status = new TextView(this);
        status.setSingleLine(true);
        status.setText(origin);
        root.addView(status);
    }

    private void connect(Enrollment invitation) {
        if (origin == null || loading || isDestroyed()) return;
        handler.removeCallbacks(retry);
        failed = false;
        String host = origin;
        if (!prefs.getBoolean("paired", false)) {
            prefs.edit().putString("origin", host).apply();
            load();
            return;
        }
        loading = true;
        int current = ++generation;
        status.setText("正在连接 " + host);
        worker.execute(() -> {
            try {
                String token = Enrollment.vault(this, host, invitation == null ? null : invitation.exchange());
                String ticket = Enrollment.session(host, token, false);
                handler.post(() -> {
                    if (current != generation) return;
                    prefs.edit().putString("origin", host).apply();
                    CookieManager.getInstance().setCookie(host, Protocol.COOKIE + "=" + ticket +
                        "; Path=/; Secure; HttpOnly; SameSite=Strict", ok -> {
                            if (current != generation) return;
                            if (ok) load();
                            else offline("无法保存安全会话", false);
                        });
                });
            } catch (Exception error) {
                handler.post(() -> {
                    if (current != generation) return;
                    if (error instanceof SecurityException) offline("配对已撤销，请断开后重新扫码", false);
                    else if (invitation != null) offline("配对未完成，请检查服务端版本或重新生成二维码", false);
                    else offline("连接失败，请检查网络或重新配对", true);
                });
            }
        });
    }

    private void offline(String message, boolean recover) {
        loading = false;
        failed = recover;
        status.setText(message);
        long delay = Protocol.retryDelay(retries++);
        handler.removeCallbacks(retry);
        if (recover && delay > 0) handler.postDelayed(retry, delay);
    }

    private void load() {
        disposeWeb();
        loading = true;
        status.setText(origin);
        web = new WebView(this);
        root.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setUserAgentString(settings.getUserAgentString() + " NasSimHubAndroid/1");
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onPermissionRequest(PermissionRequest request) {
                if (!active || !Protocol.same(origin, request.getOrigin().toString()) || microphone != null ||
                    request.getResources().length != 1 ||
                    !PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(request.getResources()[0])) {
                    request.deny(); return;
                }
                microphone = request;
                requestAudio();
            }
            @Override public void onPermissionRequestCanceled(PermissionRequest request) {
                if (microphone == request) microphone = null;
            }
        });
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return !Protocol.same(origin, request.getUrl().toString());
            }
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                if (Protocol.same(origin, request.getUrl().toString())) return null;
                return new WebResourceResponse("text/plain", "UTF-8", new ByteArrayInputStream(new byte[0]));
            }
            @Override public void onPageStarted(WebView view, String url, android.graphics.Bitmap icon) {
                if (view != web) return;
                closePort();
                if (!Protocol.same(origin, url)) {
                    view.stopLoading();
                    offline("已阻止跨站跳转", false);
                }
            }
            @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (view == web && request.isForMainFrame()) offline("无法连接，请检查网络或证书", true);
            }
            @Override public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse response) {
                if (view == web && request.isForMainFrame()) offline("服务暂不可用", response.getStatusCode() >= 500);
            }
            @Override public void onPageFinished(WebView view, String url) {
                if (view != web || failed || !Protocol.same(origin, url)) return;
                loading = false;
                retries = 0;
                attachPort();
            }
        });
        web.loadUrl(origin + "/");
    }

    private void attachPort() {
        if (web == null || !Protocol.same(origin, web.getUrl())) return;
        closePort();
        WebMessagePort[] channel = web.createWebMessageChannel();
        port = channel[0];
        port.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
            @Override public void onMessage(WebMessagePort source, WebMessage message) {
                if (source != port) return;
                if ("ready".equals(message.getData())) {
                    ready = true;
                    send(alerts.enabled() ? "enabled" : "disabled");
                } else if ("detached".equals(message.getData())) {
                    closePort();
                    handler.postDelayed(() -> { if (web != null && active && !ready) attachPort(); }, 1500);
                } else if (ready) alerts.accept(message.getData());
            }
        });
        web.postWebMessage(new WebMessage("nassimhub.android/1", new WebMessagePort[]{channel[1]}), Uri.parse(origin));
        WebMessagePort expected = port;
        handler.postDelayed(() -> { if (port == expected && !ready && active) attachPort(); }, 1500);
    }

    private void send(String command) {
        if (ready && port != null) port.postMessage(new WebMessage(command));
    }

    private void setNotifications(boolean value) {
        prefs.edit().putBoolean("notify", value).apply();
        if (!alerts.enabled()) alerts.clear();
        send(alerts.enabled() ? "enabled" : "disabled");
        toast(alerts.enabled() ? "系统通知已开启" : "系统通知未开启");
    }

    private void closePort() {
        ready = false;
        if (port != null) port.close();
        port = null;
        pendingAnswer = null;
        alerts.clear();
    }

    private void disposeWeb() {
        closePort();
        if (microphone != null) microphone.deny();
        microphone = null;
        if (web == null) return;
        root.removeView(web);
        web.stopLoading();
        web.destroy();
        web = null;
    }

    private void disconnect() {
        generation++;
        String host = origin;
        boolean paired = prefs.getBoolean("paired", false);
        origin = null;
        microphoneApproved = false;
        if (web != null) web.clearCache(true);
        disposeWeb();
        handler.removeCallbacks(retry);
        failed = loading = false;
        retries = 0;
        prefs.edit().clear().apply();
        WebStorage.getInstance().deleteAllData();
        CookieManager.getInstance().removeAllCookies(done -> {
            CookieManager.getInstance().flush();
            if (!isDestroyed()) landing();
        });
        worker.execute(() -> {
            try {
                if (paired) Enrollment.session(host, Enrollment.vault(this, host, null), true);
            } catch (SecurityException revoked) {
                // Already disconnected.
            } catch (Exception offline) {
                handler.post(() -> toast("未确认远端撤销，请在网页的账号会话中检查"));
            } finally {
                try { Enrollment.vault(this, null, null); }
                catch (Exception error) { handler.post(() -> toast("请在系统设置中清除应用数据")); }
            }
        });
    }

    private void requestAudio() {
        if (microphoneApproved) {
            permission(Manifest.permission.RECORD_AUDIO, MIC);
            return;
        }
        String host = origin;
        new AlertDialog.Builder(this).setMessage("允许 " + host + " 在本次使用中为通话采集麦克风？")
            .setNegativeButton("拒绝", (d, i) -> result(MIC, false))
            .setOnCancelListener(d -> result(MIC, false))
            .setPositiveButton("允许", (d, i) -> {
                if (host.equals(origin)) permission(Manifest.permission.RECORD_AUDIO, MIC);
            }).show();
    }

    private void permission(String name, int code) {
        if (checkSelfPermission(name) == PackageManager.PERMISSION_GRANTED) result(code, true);
        else requestPermissions(new String[]{name}, code);
    }
    @Override public void onRequestPermissionsResult(int code, String[] permissions, int[] results) {
        super.onRequestPermissionsResult(code, permissions, results);
        result(code, results.length == 1 && results[0] == PackageManager.PERMISSION_GRANTED);
    }
    private void result(int code, boolean granted) {
        if (code == NOTIFY) setNotifications(granted);
        if (code == CAMERA && granted) startActivityForResult(new Intent(this, ScanActivity.class), SCAN);
        if (code == MIC) {
            microphoneApproved = granted && origin != null;
            if (microphone != null) {
                if (granted && Protocol.same(origin, microphone.getOrigin().toString()))
                    microphone.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                else microphone.deny();
                microphone = null;
            }
            if (pendingAnswer != null) {
                send(granted ? pendingAnswer : pendingAnswer.replace("answer:", "open:"));
                pendingAnswer = null;
            }
        }
        if (!granted) toast("权限未授予，可在系统设置中更改");
    }
    @Override protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code, result, data);
        if (code != SCAN || result != RESULT_OK || data == null || origin != null) return;
        try {
            Enrollment invite = new Enrollment(data.getStringExtra("payload"));
            confirm(invite.origin, invite);
        } catch (Exception invalid) { toast("二维码无效或已过期，请在网页重新生成"); }
    }
    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        String command = alerts.consume(intent);
        if (command == null || !ready) return;
        if (command.startsWith("answer:")) {
            pendingAnswer = command;
            requestAudio();
        } else send(command);
    }
    @Override protected void onResume() {
        super.onResume();
        active = true;
        if (failed) retry.run();
        else if (ready) { send(alerts.enabled() ? "enabled" : "disabled"); send("online"); }
        else if (!loading && web != null) attachPort();
    }
    @Override protected void onPause() { active = false; super.onPause(); }
    @Override public void onBackPressed() {
        if (web != null && web.canGoBack()) web.goBack();
        else moveTaskToBack(true);
    }
    @Override protected void onDestroy() {
        generation++;
        getSystemService(ConnectivityManager.class).unregisterNetworkCallback(network);
        handler.removeCallbacksAndMessages(null);
        disposeWeb();
        worker.shutdown();
        super.onDestroy();
    }
    private void toast(String message) { Toast.makeText(this, message, Toast.LENGTH_LONG).show(); }
}
