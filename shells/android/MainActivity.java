package com.edgepick.app;

import android.Manifest;
import android.app.Activity;
import android.content.*;
import android.content.pm.PackageManager;
import android.graphics.Insets;
import android.net.Uri;
import android.os.*;
import android.util.Base64;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import org.json.*;
import java.io.*;

public final class MainActivity extends Activity {
    private static final int IMPORT = 11, EXPORT = 12;
    private WebView console, page;
    private CoreService service;
    private boolean bound, ready;
    private String endpoint = "";
    private ValueCallback<Uri[]> chooser;
    private byte[] saveData;

    private final ServiceConnection connection = new ServiceConnection() {
        @Override public void onServiceConnected(ComponentName name, IBinder binder) {
            service = ((CoreService.LocalBinder) binder).getService();
            service.setListener(MainActivity.this::update);
            if (service.shouldAutoStart() && service.url().isEmpty()) {
                startForegroundService(new Intent(MainActivity.this, CoreService.class).setAction(CoreService.START)
                    .putExtra("port", service.savedPort()).putExtra("bind", service.savedBind()));
            }
            update();
        }
        @Override public void onServiceDisconnected(ComponentName name) { service = null; }
    };

    @Override protected void onCreate(Bundle bundle) {
        super.onCreate(bundle);
        FrameLayout root = new FrameLayout(this);
        if (Build.VERSION.SDK_INT >= 35) {
            // Target 35 enforces edge-to-edge drawing, including underneath the keyboard.
            root.setOnApplyWindowInsetsListener((view, insets) -> {
                Insets bars = insets.getInsets(WindowInsets.Type.systemBars() |
                    WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                view.setPadding(bars.left, bars.top, bars.right, bars.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        console = webView();
        page = webView();
        root.addView(console);
        root.addView(page);
        page.setVisibility(View.GONE);
        setContentView(root);

        // The native bridge is only exposed to the packaged, offline console.
        console.getSettings().setBlockNetworkLoads(true);
        console.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) { return true; }
        });
        console.addJavascriptInterface(new Bridge(), "EdgePick");
        try (InputStream input = getAssets().open("console.html")) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buffer = new byte[8192];
            for (int n; (n = input.read(buffer)) != -1;) out.write(buffer, 0, n);
            console.loadDataWithBaseURL("https://console.edgepick.invalid/", out.toString("UTF-8"), "text/html", "UTF-8", null);
        } catch (IOException e) { toast("无法加载控制台：" + e.getMessage()); }

        page.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                String url = req.getUrl().toString();
                // Some WebView versions report a blob: download as navigation.
                if (req.isForMainFrame() && url.startsWith("blob:")) saveBlob(url);
                return !local(url);
            }
        });
        page.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
                if (!local(view.getUrl())) return false;
                if (chooser != null) chooser.onReceiveValue(null);
                chooser = callback;
                try {
                    startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("*/*")
                        .addCategory(Intent.CATEGORY_OPENABLE), IMPORT);
                } catch (ActivityNotFoundException e) {
                    chooser = null;
                    return false;
                }
                return true;
            }
        });
        page.setDownloadListener((url, agent, disposition, mime, length) -> saveBlob(url));
        bound = bindService(new Intent(this, CoreService.class), connection, BIND_AUTO_CREATE);
    }

    private WebView webView() {
        WebView view = new WebView(this);
        WebSettings settings = view.getSettings();
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        return view;
    }

    private boolean local(String url) {
        return !endpoint.isEmpty() && url != null && url.startsWith(endpoint);
    }

    private final class Bridge {
        @JavascriptInterface public void postMessage(String json) {
            runOnUiThread(() -> {
                if (isDestroyed()) return;
                try { handle(new JSONObject(json)); }
                catch (JSONException | RuntimeException e) { toast("操作失败：" + e.getMessage()); }
            });
        }
    }

    private void handle(JSONObject msg) throws JSONException {
        String type = msg.getString("type");
        if (type.equals("ready")) { ready = true; update(); return; }
        if (service == null) return;
        switch (type) {
            case "start": case "restart":
                int port = msg.getInt("port");
                if (port < 1 || port > 65535) { toast("端口应在 1 至 65535 之间"); return; }
                startForegroundService(new Intent(this, CoreService.class).setAction(type).putExtra("port", port).putExtra("bind", msg.optString("bind", "127.0.0.1")));
                if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
                    requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
                break;
            case "stop": startService(new Intent(this, CoreService.class).setAction(type)); break;
            case "autostart": startService(new Intent(this, CoreService.class).setAction(type).putExtra("enabled", msg.optBoolean("enabled"))); break;
            case "clear": service.clear(); break;
            case "open":
                if (!endpoint.isEmpty()) startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(endpoint)));
                break;
            case "page":
                if (!msg.optBoolean("visible") || endpoint.isEmpty()) { page.setVisibility(View.GONE); break; }
                float scale = getResources().getDisplayMetrics().density;
                int w = Math.round((float) msg.getDouble("width") * scale);
                int h = Math.round((float) msg.getDouble("height") * scale);
                FrameLayout.LayoutParams rect = new FrameLayout.LayoutParams(w, h);
                rect.leftMargin = Math.round((float) msg.getDouble("x") * scale);
                rect.topMargin = Math.round((float) msg.getDouble("y") * scale);
                page.setLayoutParams(rect);
                if (msg.optBoolean("reload") || !local(page.getUrl())) page.loadUrl(endpoint);
                page.setVisibility(View.VISIBLE);
                break;
        }
    }

    private void update() {
        if (!ready || service == null) return;
        if (!endpoint.equals(service.url())) {
            page.setVisibility(View.GONE);
            page.stopLoading();
            page.loadUrl("about:blank");
            endpoint = service.url();
        }
        try {
            console.evaluateJavascript("window.edgeUpdate(" + service.snapshot() + ")", null);
        } catch (JSONException e) { toast(e.getMessage()); }
    }

    // Android DownloadManager cannot resolve WebView blob: URLs. Use a message
    // channel scoped to the current loopback origin, then the system save dialog.
    private void saveBlob(String url) {
        if (!local(page.getUrl()) || url == null || !url.startsWith("blob:" + endpoint) || saveData != null) return;
        WebMessagePort[] ports = page.createWebMessageChannel();
        ports[0].setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
            @Override public void onMessage(WebMessagePort port, WebMessage msg) {
                port.close();
                String data = msg.getData();
                if (isDestroyed() || saveData != null) return;
                if (data == null || data.isEmpty() || data.length() > 12 * 1024 * 1024) {
                    toast("无法下载备份，请使用外部浏览器"); return;
                }
                try {
                    saveData = Base64.decode(data, Base64.DEFAULT);
                    startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT).setType("application/zip")
                        .addCategory(Intent.CATEGORY_OPENABLE).putExtra(Intent.EXTRA_TITLE, "edgepick-backup.zip"), EXPORT);
                } catch (RuntimeException e) { saveData = null; toast("无法创建文件：" + e.getMessage()); }
            }
        });
        Uri origin = Uri.parse(endpoint);
        page.evaluateJavascript("window.addEventListener('message',function(e){const p=e.ports[0];" +
            "fetch(e.data).then(r=>r.blob()).then(b=>{const f=new FileReader();" +
            "f.onload=()=>p.postMessage(f.result.split(',')[1]);f.onerror=()=>p.postMessage('');" +
            "f.readAsDataURL(b)}).catch(()=>p.postMessage(''))},{once:true});", ignored -> {
                if (!isDestroyed()) page.postWebMessage(new WebMessage(url, new WebMessagePort[]{ports[1]}), origin);
            });
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        Uri uri = result == RESULT_OK && data != null ? data.getData() : null;
        if (uri != null && !"content".equals(uri.getScheme())) uri = null;
        if (request == IMPORT && chooser != null) {
            chooser.onReceiveValue(uri == null ? null : new Uri[]{uri});
            chooser = null;
        } else if (request == EXPORT && saveData != null) {
            final byte[] bytes = saveData;
            saveData = null;
            final Uri destination = uri;
            if (destination != null) new Thread(() -> {
                try (OutputStream out = getContentResolver().openOutputStream(destination)) {
                    if (out == null) throw new IOException("无法打开文件");
                    out.write(bytes);
                } catch (IOException | RuntimeException e) {
                    runOnUiThread(() -> toast("保存失败：" + e.getMessage()));
                }
            }, "backup-export").start();
        }
    }

    private void toast(String text) { Toast.makeText(this, text, Toast.LENGTH_LONG).show(); }

    @Override protected void onDestroy() {
        if (service != null) service.setListener(null);
        if (bound) unbindService(connection);
        if (chooser != null) chooser.onReceiveValue(null);
        ((ViewGroup) console.getParent()).removeView(console);
        ((ViewGroup) page.getParent()).removeView(page);
        console.destroy();
        page.destroy();
        super.onDestroy();
    }
}
