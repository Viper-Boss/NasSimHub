package local.nassimhub;

import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.spec.MGF1ParameterSpec;
import java.security.GeneralSecurityException;
import java.util.Base64;
import java.util.Locale;
import javax.crypto.Cipher;
import javax.crypto.spec.OAEPParameterSpec;
import javax.crypto.spec.PSource;
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;

final class Protocol {
    static final String LABEL = "nassimhub.mobile.enrollment.v1";
    static final String EXCHANGE = "/api/v1/mobile/enrollment/exchange";
    static final String COOKIE = "__Host-nassimhub-mobile";

    static String origin(String text) {
        URI uri = URI.create(text);
        if (uri.isOpaque() || (!uri.getRawPath().isEmpty() && !"/".equals(uri.getRawPath())) ||
            uri.getRawQuery() != null || uri.getRawFragment() != null) throw new IllegalArgumentException();
        return authority(uri);
    }

    private static String authority(URI uri) {
        String host = uri.getHost();
        int port = uri.getPort();
        if (!"https".equalsIgnoreCase(uri.getScheme()) || uri.getRawUserInfo() != null ||
            host == null || host.contains("%") || uri.getRawAuthority().endsWith(":") ||
            port == 0 || port > 65535) throw new IllegalArgumentException();
        return "https://" + host.toLowerCase(Locale.ROOT) + (port < 0 || port == 443 ? "" : ":" + port);
    }

    static boolean same(String origin, String url) {
        try { return origin != null && origin.equals(authority(URI.create(url))); }
        catch (RuntimeException bad) { return false; }
    }

    static long retryDelay(int attempt) {
        return attempt < 0 || attempt >= 6 ? -1 : 1000L << attempt;
    }

    static String readQR(byte[] nv21, int width, int height) throws ReaderException {
        PlanarYUVLuminanceSource y = new PlanarYUVLuminanceSource(nv21, width, height, 0, 0, width, height, false);
        return new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(y))).getText();
    }

    static KeyPair ephemeralKey() throws GeneralSecurityException {
        KeyPairGenerator generator = KeyPairGenerator.getInstance("RSA");
        generator.initialize(2048);
        return generator.generateKeyPair();
    }

    static final OAEPParameterSpec OAEP = new OAEPParameterSpec("SHA-256", "MGF1", MGF1ParameterSpec.SHA256,
        new PSource.PSpecified(LABEL.getBytes(StandardCharsets.UTF_8)));

    static String unwrap(KeyPair key, String encoded) throws GeneralSecurityException {
        Cipher cipher = Cipher.getInstance("RSA/ECB/OAEPPadding");
        cipher.init(Cipher.DECRYPT_MODE, key.getPrivate(), OAEP);
        String value = new String(cipher.doFinal(Base64.getDecoder().decode(encoded)), StandardCharsets.US_ASCII);
        if (!value.matches("md_ios_[A-Za-z0-9_-]{43}")) throw new GeneralSecurityException();
        return value;
    }
}
