package dev.tuios.qa.updist;

import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Build;
import android.util.Log;

/**
 * The distributor side of the UnifiedPush Android spec: REGISTER gives the
 * app the endpoint http://127.0.0.1:18090/up/TOKEN on this device, and
 * UNREGISTER ends it. adb forward makes the same address reach it from the
 * computer.
 */
public class Distributor extends BroadcastReceiver {
    static final String TAG = "updist";

    static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("apps", Context.MODE_PRIVATE);
    }

    @Override
    public void onReceive(Context c, Intent i) {
        String token = i.getStringExtra("token");
        if (token == null) return;
        String app = null;
        if (Build.VERSION.SDK_INT >= 34) app = getSentFromPackage();
        PendingIntent pi = i.getParcelableExtra("pi");
        if (app == null && pi != null) app = pi.getCreatorPackage();
        if (app == null) app = i.getStringExtra("application");
        String action = i.getAction();
        if ("org.unifiedpush.android.distributor.REGISTER".equals(action)) {
            if (app == null) {
                Log.w(TAG, "REGISTER from an app that does not say who it is");
                return;
            }
            prefs(c).edit().putString(token, app).apply();
            Log.i(TAG, "REGISTER " + app + " vapid=" + (i.getStringExtra("vapid") != null));
            c.sendBroadcast(new Intent("org.unifiedpush.android.connector.NEW_ENDPOINT").setPackage(app)
                    .putExtra("token", token).putExtra("endpoint", "http://127.0.0.1:" + Server.PORT + "/up/" + token)
                    .putExtra("id", Long.toString(System.nanoTime())));
        } else if ("org.unifiedpush.android.distributor.UNREGISTER".equals(action)) {
            String had = prefs(c).getString(token, null);
            prefs(c).edit().remove(token).apply();
            Log.i(TAG, "UNREGISTER " + had);
            if (had != null) {
                c.sendBroadcast(new Intent("org.unifiedpush.android.connector.UNREGISTERED").setPackage(had).putExtra("token", token));
            }
        } else {
            Log.i(TAG, "MESSAGE_ACK " + i.getStringExtra("id"));
        }
    }
}
