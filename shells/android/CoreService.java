package com.edgepick.app;

import android.app.*;
import android.content.*;
import android.net.*;
import android.content.Intent;
import android.os.*;
import org.json.*;
import java.io.*;
import java.lang.Process;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.concurrent.TimeUnit;

/** The started service owns the child, not the Activity or its WebViews. */
public final class CoreService extends Service {
    static final String START = "start", STOP = "stop", RESTART = "restart", POLICY = "policy";
    private static final String CHANNEL = "core";
    private static final int NOTIFICATION = 1;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final ArrayDeque<String> logs = new ArrayDeque<>();
    private String state = "stopped", error = "";
    private int port, restartPort;
    private String bind = "127.0.0.1";
    private boolean autoStart;
    private boolean wifiOnly, chargingOnly, pendingStart, receiverRegistered;
    private int lowBatteryLimit;
    private Process child;
    private Runnable listener;
    private boolean destroyed;
    private final BroadcastReceiver conditionReceiver = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) { reevaluateStart(); }
    };
    private ConnectivityManager.NetworkCallback networkCallback;

    final class LocalBinder extends Binder {
        CoreService getService() { return CoreService.this; }
    }

    @Override public IBinder onBind(Intent intent) { return new LocalBinder(); }

    @Override public void onCreate() {
        super.onCreate();
            port = getSharedPreferences("core", MODE_PRIVATE).getInt("port", 19199);
            bind = getSharedPreferences("core", MODE_PRIVATE).getString("bind", "127.0.0.1");
            autoStart = getSharedPreferences("core", MODE_PRIVATE).getBoolean("autostart", false);
            wifiOnly = getSharedPreferences("core", MODE_PRIVATE).getBoolean("wifiOnly", false);
            chargingOnly = getSharedPreferences("core", MODE_PRIVATE).getBoolean("chargingOnly", false);
            lowBatteryLimit = getSharedPreferences("core", MODE_PRIVATE).getInt("lowBatteryLimit", 0);
        getSystemService(NotificationManager.class).createNotificationChannel(
            new NotificationChannel(CHANNEL, "本地服务", NotificationManager.IMPORTANCE_LOW));
        registerConditions();
    }

    private Notification notification() {
        int flags = PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT;
        PendingIntent show = PendingIntent.getActivity(this, 0,
            new Intent(this, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP), flags);
        PendingIntent stop = PendingIntent.getService(this, 1,
            new Intent(this, CoreService.class).setAction(STOP), flags);
        String text = "starting".equals(state) ? "正在启动" : "stopping".equals(state) ? "正在停止"
            : "waiting".equals(state) ? waitingReason() : "运行中";
        return new Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.logo)
            .setContentTitle("EdgePick · " + text).setContentText(bind + ":" + port)
            .setOngoing(true).setOnlyAlertOnce(true).setContentIntent(show)
            .addAction(new Notification.Action.Builder(null, "停止服务", stop).build()).build();
    }

    @Override public int onStartCommand(Intent intent, int flags, int id) {
        String action = intent == null ? STOP : intent.getAction();
        int requested = intent == null ? port : intent.getIntExtra("port", port);
        String requestedBind = intent == null ? bind : intent.getStringExtra("bind");
        if (!"127.0.0.1".equals(requestedBind) && !"0.0.0.0".equals(requestedBind)) requestedBind = bind;
        if ("autostart".equals(action)) {
            autoStart = intent.getBooleanExtra("enabled", false);
            getSharedPreferences("core", MODE_PRIVATE).edit().putBoolean("autostart", autoStart).apply();
            if (autoStart && child == null && state.equals("stopped")) launch(port, bind);
        } else if (POLICY.equals(action)) {
            wifiOnly = intent.getBooleanExtra("wifiOnly", wifiOnly);
            chargingOnly = intent.getBooleanExtra("chargingOnly", chargingOnly);
            lowBatteryLimit = Math.max(0, Math.min(100, intent.getIntExtra("lowBatteryLimit", lowBatteryLimit)));
            getSharedPreferences("core", MODE_PRIVATE).edit().putBoolean("wifiOnly", wifiOnly)
                .putBoolean("chargingOnly", chargingOnly).putInt("lowBatteryLimit", lowBatteryLimit).apply();
            reevaluateStart();
            changed();
        } else if (STOP.equals(action)) {
            restartPort = 0;
            pendingStart = false;
            if (child != null) stopChild(); else { state = "stopped"; stopForeground(STOP_FOREGROUND_REMOVE); event("本地服务已停止", "服务已停止"); stopSelf(); }
        } else if (START.equals(action) || RESTART.equals(action)) {
            if (child == null) launch(requested, requestedBind);
            else if (RESTART.equals(action)) {
                restartPort = requested;
                bind = requestedBind;
                stopChild();
            }
        }
        return START_NOT_STICKY;
    }

    private void launch(int requested, String requestedBind) {
        port = requested;
        bind = requestedBind;
        getSharedPreferences("core", MODE_PRIVATE).edit().putInt("port", port).putString("bind", bind).apply();
        String blocked = blockedReason();
        if (!blocked.isEmpty()) {
            pendingStart = true;
            state = "waiting";
            error = blocked;
            startForeground(NOTIFICATION, notification());
            log("等待启动条件：" + blocked);
            changed();
            return;
        }
        pendingStart = false;
        error = "";
        state = "starting";
        log("正在启动本地服务，端口 " + port);
        try {
            startForeground(NOTIFICATION, notification());
            File executable = new File(getApplicationInfo().nativeLibraryDir, "libedgepick.so");
            File dir = new File(getFilesDir(), "edgepick");
            ProcessBuilder builder = new ProcessBuilder(executable.getPath(), "--data-dir", dir.getPath(),
                "shell", Integer.toString(port), bind).directory(getFilesDir()).redirectErrorStream(true);
            builder.environment().put("TMPDIR", getCacheDir().getPath());
            builder.environment().put("HOME", getFilesDir().getPath());
            // Android's Go child has no /etc/localtime; pass the device zone so
            // console timestamps render in the user's local time instead of UTC.
            builder.environment().put("TZ", java.util.TimeZone.getDefault().getID());
            final Process p = builder.start();
            child = p;
            new Thread(() -> readOutput(p), "core-output").start();
        } catch (RuntimeException | IOException e) {
            finishChild("服务启动失败：" + e.getMessage());
        }
    }

    private void registerConditions() {
        IntentFilter filter = new IntentFilter(Intent.ACTION_BATTERY_CHANGED);
        filter.addAction(Intent.ACTION_POWER_CONNECTED);
        filter.addAction(Intent.ACTION_POWER_DISCONNECTED);
        registerReceiver(conditionReceiver, filter);
        receiverRegistered = true;
        ConnectivityManager cm = getSystemService(ConnectivityManager.class);
        if (cm != null) {
            networkCallback = new ConnectivityManager.NetworkCallback() {
                @Override public void onAvailable(Network network) { reevaluateStart(); }
                @Override public void onLost(Network network) { reevaluateStart(); }
                @Override public void onCapabilitiesChanged(Network network, NetworkCapabilities caps) { reevaluateStart(); }
            };
            try { cm.registerDefaultNetworkCallback(networkCallback); } catch (RuntimeException ignored) { }
        }
    }

    private boolean onWifi() {
        ConnectivityManager cm = getSystemService(ConnectivityManager.class);
        if (cm == null) return false;
        Network network = cm.getActiveNetwork();
        NetworkCapabilities caps = network == null ? null : cm.getNetworkCapabilities(network);
        return caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI);
    }

    private boolean isCharging() {
        Intent battery = registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        if (battery == null) return false;
        int status = battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1);
        return status == BatteryManager.BATTERY_STATUS_CHARGING || status == BatteryManager.BATTERY_STATUS_FULL;
    }

    private int batteryPercent() {
        Intent battery = registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        if (battery == null) return 100;
        int level = battery.getIntExtra(BatteryManager.EXTRA_LEVEL, -1);
        int scale = battery.getIntExtra(BatteryManager.EXTRA_SCALE, -1);
        return level < 0 || scale <= 0 ? 100 : Math.max(0, Math.min(100, level * 100 / scale));
    }

    private String blockedReason() {
        if (wifiOnly && !onWifi()) return "等待 Wi‑Fi 网络";
        if (chargingOnly && !isCharging()) return "等待充电";
        if (lowBatteryLimit > 0 && batteryPercent() < lowBatteryLimit) return "电量低于 " + lowBatteryLimit + "%";
        return "";
    }

    private String waitingReason() { return error.isEmpty() ? "等待启动条件" : error; }

    private void reevaluateStart() {
        if (destroyed || child != null) return;
        if (pendingStart) {
            String blocked = blockedReason();
            if (blocked.isEmpty()) launch(port, bind);
            else if (!blocked.equals(error)) { error = blocked; log("等待启动条件：" + blocked); startForeground(NOTIFICATION, notification()); changed(); }
        } else if (autoStart && state.equals("stopped") && blockedReason().isEmpty()) {
            launch(port, bind);
        }
    }

    private void readOutput(Process p) {
        try (BufferedReader reader = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
            for (String line; (line = reader.readLine()) != null;) {
                final String text = line;
                main.post(() -> {
                    if (child != p || destroyed) return;
                    if (text.equals("READY " + endpoint())) {
                        if (!state.equals("starting")) return;
                        state = "running";
                        getSharedPreferences("core", MODE_PRIVATE).edit().putInt("port", port).putString("bind", bind).apply();
                        startForeground(NOTIFICATION, notification());
                        log("本地服务已启动：" + endpoint());
                    } else log(text);
                });
            }
        } catch (IOException e) {
            main.post(() -> { if (child == p) log("日志读取失败：" + e.getMessage()); });
        }
        try {
            int code = p.waitFor();
            main.post(() -> {
                if (child == p && !destroyed) finishChild(state.equals("stopping") ? "" : "服务意外退出，退出码 " + code + "，请查看日志");
            });
        } catch (InterruptedException e) { Thread.currentThread().interrupt(); }
    }

    private void stopChild() {
        if (state.equals("stopping")) return;
        state = "stopping";
        startForeground(NOTIFICATION, notification());
        log("正在停止本地服务");
        // A same-port restart can finish inside the log debounce window. Let
        // the Activity discard the old page before the new endpoint is ready.
        if (listener != null) listener.run();
        final Process p = child;
        new Thread(() -> {
            try (OutputStream input = p.getOutputStream()) {
                input.write("stop\n".getBytes(StandardCharsets.UTF_8));
            } catch (IOException ignored) { /* Already exited. */ }
            try {
                if (!p.waitFor(12, TimeUnit.SECONDS)) p.destroyForcibly();
            } catch (InterruptedException e) { Thread.currentThread().interrupt(); }
        }, "core-stop").start();
    }

    private void finishChild(String failure) {
        child = null;
        state = failure.isEmpty() ? "stopped" : "error";
        error = failure;
        log(failure.isEmpty() ? "本地服务已停止" : failure);
        if (restartPort != 0) {
            int next = restartPort;
            restartPort = 0;
            launch(next, bind);
        } else {
            stopForeground(STOP_FOREGROUND_REMOVE);
            event(failure.isEmpty() ? "本地服务已停止" : "本地服务启动失败", failure.isEmpty() ? "服务已停止" : failure);
            stopSelf();
        }
    }

    @Override public void onDestroy() {
        destroyed = true;
        if (receiverRegistered) unregisterReceiver(conditionReceiver);
        if (networkCallback != null) {
            try { getSystemService(ConnectivityManager.class).unregisterNetworkCallback(networkCallback); }
            catch (RuntimeException ignored) { }
        }
        if (child != null) child.destroy();
        super.onDestroy();
    }

    private String endpoint() {
        // The embedded WebView must use a routable local destination even when
        // the socket listens on every interface.
        String host = "0.0.0.0".equals(bind) ? "127.0.0.1" : bind;
        return "http://" + host + ":" + port + "/";
    }
    String url() { return state.equals("running") ? endpoint() : ""; }
    String currentState() { return state; }
    String errorText() { return error; }
    boolean shouldAutoStart() { return autoStart; }
    int savedPort() { return port; }
    String savedBind() { return bind; }
    void setListener(Runnable value) { listener = value; }
    void clear() { logs.clear(); changed(); }
    boolean wifiOnly() { return wifiOnly; }
    boolean chargingOnly() { return chargingOnly; }
    int lowBatteryLimit() { return lowBatteryLimit; }

    private void event(String title, String text) {
        int flags = PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT;
        PendingIntent show = PendingIntent.getActivity(this, 0,
            new Intent(this, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP), flags);
        Notification n = new Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.logo)
            .setContentTitle("EdgePick · " + title).setContentText(text).setAutoCancel(true)
            .setOnlyAlertOnce(true).setContentIntent(show).build();
        getSystemService(NotificationManager.class).notify((int) (System.currentTimeMillis() & 0x7fffffff), n);
    }

    private void log(String line) {
        if (logs.size() == 200) logs.removeFirst();
        logs.addLast(line.length() > 2000 ? line.substring(0, 2000) + "…" : line);
        changed();
    }

    private boolean updatePending;
    private void changed() {
        if (updatePending) return;
        updatePending = true;
        main.postDelayed(() -> {
            updatePending = false;
            if (listener != null) listener.run();
        }, 100);
    }

    JSONObject snapshot() throws JSONException {
        return new JSONObject().put("state", state).put("port", port).put("bind", bind).put("url", url())
            .put("error", error).put("autostart", autoStart).put("wifiOnly", wifiOnly)
            .put("chargingOnly", chargingOnly).put("lowBatteryLimit", lowBatteryLimit).put("logs", new JSONArray(logs));
    }
}
