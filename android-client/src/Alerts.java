package local.nassimhub;

import android.Manifest;
import android.app.*;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import java.util.HashSet;
import java.util.Set;

final class Alerts {
    private final MainActivity activity;
    private final NotificationManager manager;
    private final Set<String> pending = new HashSet<>();

    Alerts(MainActivity owner) {
        activity = owner;
        manager = owner.getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel("calls", "来电", NotificationManager.IMPORTANCE_HIGH));
        manager.createNotificationChannel(new NotificationChannel("events", "短信与设备", NotificationManager.IMPORTANCE_DEFAULT));
    }

    boolean enabled() {
        return activity.getPreferences(Context.MODE_PRIVATE).getBoolean("notify", false)
            && manager.areNotificationsEnabled() && (Build.VERSION.SDK_INT < 33 ||
            activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED);
    }

    private PendingIntent action(String verb, String id) {
        Intent intent = new Intent(activity, MainActivity.class).setAction(verb + ":" + id);
        return PendingIntent.getActivity(activity, 0, intent, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT);
    }

    String consume(Intent intent) {
        String action = intent.getAction();
        if (action == null || !action.matches("(open|answer|reject):[0-9a-f]{32}")) return null;
        String id = action.split(":")[1];
        if (!pending.remove(id)) return null;
        manager.cancel(id, 1);
        return action;
    }

    void clear() { pending.clear(); manager.cancelAll(); }

    void accept(String command) {
        if (command == null || !command.matches("(call|sms|fleet|end):[0-9a-f]{32}")) return;
        String[] parts = command.split(":");
        String kind = parts[0], id = parts[1];
        if ("end".equals(kind)) {
            pending.remove(id);
            manager.cancel(id, 1);
            return;
        }
        if (!enabled() || pending.contains(id)) return;
        if (pending.size() >= 128) clear();
        pending.add(id);
        boolean call = "call".equals(kind);
        Notification.Builder builder = new Notification.Builder(activity, call ? "calls" : "events")
            .setVisibility(Notification.VISIBILITY_SECRET).setOnlyAlertOnce(true)
            .setSmallIcon(call ? android.R.drawable.sym_action_call : android.R.drawable.ic_dialog_info)
            .setCategory(call ? Notification.CATEGORY_CALL : Notification.CATEGORY_MESSAGE)
            .setContentTitle(call ? "NasSimHub 来电" : "sms".equals(kind) ? "收到新短信" : "设备状态变化")
            .setContentText("打开 NasSimHub 查看").setContentIntent(action("open", id))
            .setAutoCancel(true).setTimeoutAfter(call ? 45000 : 1800000);
        if (call) {
            PendingIntent decline = action("reject", id), answer = action("answer", id);
            if (Build.VERSION.SDK_INT >= 31) {
                builder.setStyle(Notification.CallStyle.forIncomingCall(
                    new Person.Builder().setName("NasSimHub 来电").build(), decline, answer));
            } else {
                builder.addAction(new Notification.Action.Builder(null, "拒接", decline).build());
                builder.addAction(new Notification.Action.Builder(null, "接听", answer).build());
            }
        }
        try { manager.notify(id, 1, builder.build()); }
        catch (SecurityException denied) { pending.remove(id); }
    }
}
