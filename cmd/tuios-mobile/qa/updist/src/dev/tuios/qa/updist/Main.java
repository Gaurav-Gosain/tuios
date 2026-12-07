package dev.tuios.qa.updist;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;

/** Starts the push server, then goes away. */
public class Main extends Activity {
    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        startForegroundService(new Intent(this, Server.class));
        finish();
    }
}
