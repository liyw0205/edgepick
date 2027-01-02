package com.edgepick.app;

import android.Manifest;
import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.ConnectivityManager;
import android.net.NetworkCapabilities;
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
    private FrameLayout root;
    private LinearLayout serviceProgress;
    private TextView progressText;
    private Button cancelStart;
    private Button policyButton;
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
        root = new FrameLayout(this);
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
        policyButton = new Button(this);
        policyButton.setText("启动策略");
        policyButton.setOnClickListener(v -> showPolicy());
        FrameLayout.LayoutParams policyLayout = new FrameLayout.LayoutParams(
            ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP | Gravity.END);
        root.addView(policyButton, policyLayout);
        serviceProgress = new LinearLayout(this);
        serviceProgress.setOrientation(LinearLayout.HORIZONTAL);
        serviceProgress.setGravity(Gravity.CENTER_VERTICAL);
        serviceProgress.setPadding(dp(16), dp(10), dp(10), dp(10));
        serviceProgress.setBackgroundColor(0xF2122633);
        serviceProgress.setVisibility(View.GONE);
        ProgressBar spinner = new ProgressBar(this);
        spinner.setIndeterminate(true);
        serviceProgress.addView(spinner, new LinearLayout.LayoutParams(dp(24), dp(24)));
        progressText = new TextView(this);
        progressText.setTextColor(0xFFFFFFFF);
        progressText.setTextSize(14);
        progressText.setPadding(dp(12), 0, dp(8), 0);
        serviceProgress.addView(progressText, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        cancelStart = new Button(this);
        cancelStart.setText("取消启动");
        cancelStart.setOnClickListener(v -> {
            if (service != null && "starting".equals(service.currentState()))
                startService(new Intent(this, CoreService.class).setAction(CoreService.STOP));
        });
        serviceProgress.addView(cancelStart);
        FrameLayout.LayoutParams progressLayout = new FrameLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM);
        root.addView(serviceProgress, progressLayout);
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
            case "policy":
                startService(new Intent(this, CoreService.class).setAction(CoreService.POLICY)
                    .putExtra("wifiOnly", msg.optBoolean("wifiOnly"))
                    .putExtra("chargingOnly", msg.optBoolean("chargingOnly"))
                    .putExtra("lowBatteryLimit", msg.optInt("lowBatteryLimit", 0)));
                break;
            case "clear": service.clear(); break;
            case "open":
                if (!endpoint.isEmpty()) startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(endpoint)));
                break;
            case "page":
                if (msg.optBoolean("visible") && !endpoint.isEmpty())
                    startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(endpoint)));
                break;
        }
    }

    private void update() {
        if (!ready || service == null) return;
        endpoint = service.url();
        String state = service.currentState();
        boolean starting = "starting".equals(state);
        boolean waiting = "waiting".equals(state);
        boolean transitioning = starting || waiting || "stopping".equals(state);
        serviceProgress.setVisibility(transitioning ? View.VISIBLE : View.GONE);
        cancelStart.setVisibility(starting || waiting ? View.VISIBLE : View.GONE);
        cancelStart.setText(waiting ? "取消等待" : "取消启动");
        progressText.setText(starting ? "正在启动本地服务…" : waiting ? "等待条件：" + service.errorText() : "正在停止本地服务…");
        try {
            console.evaluateJavascript("window.edgeUpdate(" + service.snapshot() + ")", null);
        } catch (JSONException e) { toast(e.getMessage()); }
    }

    private void toast(String text) { Toast.makeText(this, text, Toast.LENGTH_LONG).show(); }

    private int dp(int value) { return Math.round(value * getResources().getDisplayMetrics().density); }

    private void showPolicy() {
        if (service == null) return;
        boolean wifi = service.wifiOnly(), charging = service.chargingOnly();
        int limit = service.lowBatteryLimit();
        LinearLayout body = new LinearLayout(this);
        body.setPadding(dp(20), dp(8), dp(20), 0);
        body.setOrientation(LinearLayout.VERTICAL);
        CheckBox wifiBox = new CheckBox(this); wifiBox.setText("仅 Wi‑Fi 网络时启动"); wifiBox.setChecked(wifi); body.addView(wifiBox);
        CheckBox chargeBox = new CheckBox(this); chargeBox.setText("仅充电时启动"); chargeBox.setChecked(charging); body.addView(chargeBox);
        CheckBox batteryBox = new CheckBox(this); batteryBox.setText("低电量时暂缓启动"); batteryBox.setChecked(limit > 0); body.addView(batteryBox);
        EditText limitBox = new EditText(this);
        limitBox.setInputType(android.text.InputType.TYPE_CLASS_NUMBER);
        limitBox.setHint("电量阈值百分比（默认 20）");
        limitBox.setText(limit > 0 ? Integer.toString(limit) : "20");
        body.addView(limitBox);
        TextView hint = new TextView(this);
        hint.setText("策略只控制本地服务是否启动，不限制 Web 控制台提交的优化任务。关闭 Wi‑Fi 限制时，移动网络可能产生流量。");
        body.addView(hint);
        new AlertDialog.Builder(this).setTitle("本地服务启动策略").setView(body)
            .setNegativeButton("取消", null).setPositiveButton("保存", (d, which) -> {
                int value = 0;
                try { value = Integer.parseInt(limitBox.getText().toString().trim()); } catch (NumberFormatException ignored) { }
                if (batteryBox.isChecked() && (value < 1 || value > 100)) { toast("电量阈值需为 1–100%；未保存"); return; }
                startService(new Intent(this, CoreService.class).setAction(CoreService.POLICY)
                    .putExtra("wifiOnly", wifiBox.isChecked()).putExtra("chargingOnly", chargeBox.isChecked())
                    .putExtra("lowBatteryLimit", batteryBox.isChecked() ? value : 0));
                toast("启动策略已保存");
            }).show();
    }

    @Override protected void onDestroy() {
        if (service != null) service.setListener(null);
        if (bound) unbindService(connection);
        ((ViewGroup) console.getParent()).removeView(console);
        console.destroy();
        super.onDestroy();
    }
}
