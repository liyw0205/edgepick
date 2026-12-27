package com.edgepick.app;

import android.Manifest;
import android.app.Activity;
import android.content.*;
import android.content.pm.PackageManager;
import android.graphics.Insets;
import android.net.Uri;
import android.os.*;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import org.json.*;
import java.io.*;

public final class MainActivity extends Activity {
    private WebView console;
    private CoreService service;
    private boolean bound, ready;
    private String endpoint = "";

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
        root.addView(console);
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
        }
    }

    private void update() {
        if (!ready || service == null) return;
        endpoint = service.url();
        try {
            console.evaluateJavascript("window.edgeUpdate(" + service.snapshot() + ")", null);
        } catch (JSONException e) { toast(e.getMessage()); }
    }

    private void toast(String text) { Toast.makeText(this, text, Toast.LENGTH_LONG).show(); }

    @Override protected void onDestroy() {
        if (service != null) service.setListener(null);
        if (bound) unbindService(connection);
        ((ViewGroup) console.getParent()).removeView(console);
        console.destroy();
        super.onDestroy();
    }
}
