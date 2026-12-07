package dev.tuios.qa.updist;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.IBinder;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;

/**
 * A push server on 127.0.0.1:18090 of the device. POST /up/TOKEN hands the
 * body to the app that registered TOKEN, as a MESSAGE broadcast, and
 * answers 201. A token nobody registered is 404, which a Web Push sender
 * reads as gone.
 */
public class Server extends Service {
    static final int PORT = 18090;
    private Thread thread;

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel("updist", "QA push", NotificationManager.IMPORTANCE_MIN));
        Notification n = new Notification.Builder(this, "updist").setSmallIcon(android.R.drawable.stat_notify_sync)
                .setContentTitle("QA push server").build();
        startForeground(1, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        if (thread == null) {
            thread = new Thread(this::serve, "updist");
            thread.start();
        }
        return START_STICKY;
    }

    private void serve() {
        try (ServerSocket ss = new ServerSocket(PORT, 16, InetAddress.getByName("127.0.0.1"))) {
            Log.i(Distributor.TAG, "listening on " + PORT);
            while (true) {
                try (Socket s = ss.accept()) {
                    handle(s);
                } catch (Exception e) {
                    Log.w(Distributor.TAG, "request: " + e);
                }
            }
        } catch (Exception e) {
            Log.e(Distributor.TAG, "server: " + e);
        }
    }

    private static String line(InputStream in) throws java.io.IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        int c;
        while ((c = in.read()) != -1 && c != '\n') {
            if (c != '\r') b.write(c);
        }
        return b.toString("UTF-8");
    }

    private void handle(Socket s) throws Exception {
        InputStream in = new BufferedInputStream(s.getInputStream());
        String[] req = line(in).split(" ");
        int length = 0;
        for (String h = line(in); !h.isEmpty(); h = line(in)) {
            int i = h.indexOf(':');
            if (i > 0 && h.substring(0, i).trim().equalsIgnoreCase("content-length")) {
                length = Integer.parseInt(h.substring(i + 1).trim());
            }
        }
        byte[] body = new byte[Math.min(length, 8192)];
        int got = 0;
        while (got < body.length) {
            int n = in.read(body, got, body.length - got);
            if (n < 0) break;
            got += n;
        }
        int status = 404;
        if (req.length >= 2 && "POST".equals(req[0]) && req[1].startsWith("/up/")) {
            String token = req[1].substring(4).split("\\?")[0];
            String app = Distributor.prefs(this).getString(token, null);
            if (app != null) {
                sendBroadcast(new Intent("org.unifiedpush.android.connector.MESSAGE").setPackage(app)
                        .addFlags(Intent.FLAG_INCLUDE_STOPPED_PACKAGES)
                        .putExtra("token", token).putExtra("bytesMessage", body).putExtra("id", Long.toString(System.nanoTime())));
                status = 201;
            }
            Log.i(Distributor.TAG, "POST " + got + " bytes for " + (app != null ? app : "nobody") + ": " + status);
        }
        OutputStream out = s.getOutputStream();
        String reason = status == 201 ? "Created" : "Not Found";
        out.write(("HTTP/1.1 " + status + " " + reason + "\r\nContent-Length: 0\r\nConnection: close\r\n\r\n").getBytes(StandardCharsets.US_ASCII));
        out.flush();
    }

    @Override
    public IBinder onBind(Intent i) {
        return null;
    }
}
