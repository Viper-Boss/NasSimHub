package local.nassimhub;

import com.google.zxing.BarcodeFormat;
import com.google.zxing.common.BitMatrix;
import com.google.zxing.qrcode.QRCodeWriter;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.util.Base64;
import javax.crypto.Cipher;

public class ClientTest {
    public static void main(String[] args) throws Exception {
        String host = "https://hub.test";
        assert Protocol.origin("HTTPS://Hub.Test:443/").equals(host);
        assert Protocol.origin("https://hub.test:8443").equals(host + ":8443");
        assert Protocol.same(host, host + "/api/v1/session");
        for (String value : new String[]{"file:///tmp", "http://hub.test", "https://any@hub.test",
            "https://hub.test:", "https://hub.test:65536", "https://hub.test/a", "https://hub.test#x",
            "https://hub.test?q", "https://hub.test\\@other.test"}) {
            try { Protocol.origin(value); throw new AssertionError(value); }
            catch (IllegalArgumentException expected) {}
        }
        assert !Protocol.same(host, "https://hub.test.evil/api");
        assert !Protocol.same(host, "https://hub.test:8443/api");
        assert Protocol.retryDelay(0) == 1000 && Protocol.retryDelay(5) == 32000 && Protocol.retryDelay(6) < 0;
        String payload = "{\"type\":\"nassimhub.mobile.enrollment\",\"version\":1,\"server_url\":\"https://hub.test\"}";
        BitMatrix image = new QRCodeWriter().encode(payload, BarcodeFormat.QR_CODE, 400, 400);
        byte[] frame = new byte[160000];
        for (int y = 0; y < 400; y++) for (int x = 0; x < 400; x++) frame[y*400+x] = image.get(x,y) ? 0 : (byte)255;
        assert Protocol.readQR(frame, 400, 400).equals(payload);
        KeyPair key = Protocol.ephemeralKey();
        String token = "md_ios_" + new String(new char[43]).replace('\0','A');
        Cipher c = Cipher.getInstance("RSA/ECB/OAEPPadding");
        c.init(Cipher.ENCRYPT_MODE, key.getPublic(), Protocol.OAEP);
        String encrypted = Base64.getEncoder().encodeToString(c.doFinal(token.getBytes(StandardCharsets.US_ASCII)));
        assert Protocol.unwrap(key, encrypted).equals(token);
        System.out.println("Origin isolation, bounded retry, QR decode and mobile credential round trip passed");
    }
}
