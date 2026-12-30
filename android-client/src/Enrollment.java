package local.nassimhub;

import android.content.Context;
import android.content.SharedPreferences;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.security.KeyStore;
import java.time.Instant;
import java.util.Base64;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONObject;

final class Enrollment {
    private static final String KEY = "nassimhub.pairing";
    final String origin, invitation;
    final Instant expires;

    Enrollment(String raw) throws Exception {
        if (raw == null || raw.length() > 4096) throw new IllegalArgumentException();
        JSONObject json = new JSONObject(raw);
        origin = Protocol.origin(json.getString("server_url"));
        invitation = json.getString("invitation");
        expires = Instant.parse(json.getString("expires_at"));
        if (!"nassimhub.mobile.enrollment".equals(json.getString("type")) ||
            json.getInt("version") != 1 || !"/api/v1".equals(json.getString("api_base")) ||
            !Protocol.EXCHANGE.equals(json.getString("exchange_path")) ||
            !"RSA-OAEP-256".equals(json.getString("key_exchange")) ||
            !invitation.matches("[A-Za-z0-9_-]{43}") || !expires.isAfter(Instant.now())) {
            throw new IllegalArgumentException();
        }
    }

    private static HttpsURLConnection connect(String origin, String path) throws IOException {
        HttpsURLConnection c = (HttpsURLConnection)new URL(Protocol.origin(origin) + path).openConnection();
        c.setConnectTimeout(8000);
        c.setReadTimeout(12000);
        c.setInstanceFollowRedirects(false);
        c.setUseCaches(false);
        c.setRequestProperty("Accept", "application/json");
        return c;
    }

    String exchange() throws Exception {
        KeyPair key = Protocol.ephemeralKey();
        String pem = "-----BEGIN PUBLIC KEY-----\n" +
            Base64.getEncoder().encodeToString(key.getPublic().getEncoded()) + "\n-----END PUBLIC KEY-----\n";
        byte[] body = new JSONObject().put("public_key", pem).put("invitation", invitation)
            .toString().getBytes(StandardCharsets.UTF_8);
        if (!expires.isAfter(Instant.now())) throw new IllegalArgumentException();
        HttpsURLConnection c = connect(origin, Protocol.EXCHANGE);
        try {
            c.setRequestMethod("POST");
            c.setDoOutput(true);
            c.setFixedLengthStreamingMode(body.length);
            c.setRequestProperty("Content-Type", "application/json");
            try (OutputStream stream = c.getOutputStream()) { stream.write(body); }
            if (c.getResponseCode() != 201) throw new IOException();
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            try (InputStream stream = c.getInputStream()) {
                byte[] buffer = new byte[1024];
                for (int n; (n = stream.read(buffer)) != -1; ) {
                    if (bytes.size() + n > 8192) throw new IOException();
                    bytes.write(buffer, 0, n);
                }
            }
            JSONObject reply = new JSONObject(bytes.toString("UTF-8"));
            if (!Protocol.LABEL.equals(reply.getString("label")) ||
                !"Bearer".equals(reply.getString("token_type")) ||
                !"RSA-OAEP-256".equals(reply.getString("algorithm"))) throw new IOException();
            return Protocol.unwrap(key, reply.getString("encrypted_token"));
        } finally { c.disconnect(); }
    }

    // Returns only the server-generated, short-lived opaque cookie value.
    static String session(String origin, String token, boolean revoke) throws Exception {
        HttpsURLConnection c = connect(origin, revoke ? "/api/v1/mobile/pairing" : "/api/v1/mobile/session");
        try {
            c.setRequestMethod(revoke ? "DELETE" : "GET");
            c.setRequestProperty("Authorization", "Bearer " + token);
            c.setRequestProperty("X-ModemDeck-OS-Name", "Android");
            c.setRequestProperty("X-ModemDeck-Device-Name", "NasSimHub Android");
            if (!revoke) c.setRequestProperty("X-NasSimHub-Web-Session", "1");
            int status = c.getResponseCode();
            if (status == 401) throw new SecurityException();
            if (revoke && status == 204) return "";
            if (revoke || status != 200) throw new IOException();
            String cookie = c.getHeaderField("Set-Cookie");
            if (cookie == null || !cookie.startsWith(Protocol.COOKIE + "=")) throw new IOException();
            String id = cookie.split(";", 2)[0].substring(Protocol.COOKIE.length() + 1);
            if (!id.matches("[A-Za-z0-9_-]{43}")) throw new IOException();
            return id;
        } finally { c.disconnect(); }
    }

    static synchronized String vault(Context ctx, String origin, String token) throws Exception {
        SharedPreferences prefs = ctx.getSharedPreferences(KEY, Context.MODE_PRIVATE);
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        if (origin == null) {
            prefs.edit().clear().commit();
            store.deleteEntry(KEY);
            return null;
        }
        if (token != null && !store.containsAlias(KEY)) {
            KeyGenerator generator = KeyGenerator.getInstance("AES", "AndroidKeyStore");
            generator.init(new KeyGenParameterSpec.Builder(KEY, KeyProperties.PURPOSE_ENCRYPT |
                KeyProperties.PURPOSE_DECRYPT).setBlockModes("GCM").setEncryptionPaddings("NoPadding").build());
            generator.generateKey();
        }
        SecretKey key = (SecretKey)store.getKey(KEY, null);
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        if (token != null) {
            cipher.init(Cipher.ENCRYPT_MODE, key);
            cipher.updateAAD(origin.getBytes(StandardCharsets.UTF_8));
            byte[] encrypted = cipher.doFinal(token.getBytes(StandardCharsets.US_ASCII));
            if (!prefs.edit().putString("iv", Base64.getEncoder().encodeToString(cipher.getIV()))
                .putString("data", Base64.getEncoder().encodeToString(encrypted)).commit()) throw new IOException();
            return token;
        }
        byte[] iv = Base64.getDecoder().decode(prefs.getString("iv", ""));
        cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, iv));
        cipher.updateAAD(origin.getBytes(StandardCharsets.UTF_8));
        return new String(cipher.doFinal(Base64.getDecoder().decode(prefs.getString("data", ""))), StandardCharsets.US_ASCII);
    }
}
