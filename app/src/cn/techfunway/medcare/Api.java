package cn.techfunway.medcare;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/**
 * 极简 HTTP 客户端：只依赖 JDK 与 Android 内置 org.json，无第三方库。
 * 所有请求都带 Authorization: Bearer <token>，token 由 /api/v1/auth 用 API Key 换取。
 */
public class Api {

    public static class ApiError extends Exception {
        public final int code;   // 0 = 网络层错误

        ApiError(int code, String msg) {
            super(msg);
            this.code = code;
        }
    }

    private final String base;
    private String token;

    public Api(String server) {
        this.base = normalize(server);
    }

    public String base() {
        return base;
    }

    public void setToken(String t) {
        this.token = t;
    }

    static String normalize(String s) {
        if (s == null) return "";
        s = s.trim();
        if (s.isEmpty()) return "";
        if (!s.startsWith("http://") && !s.startsWith("https://")) {
            s = "https://" + s;
        }
        while (s.endsWith("/")) {
            s = s.substring(0, s.length() - 1);
        }
        return s;
    }

    public JSONObject get(String path) throws ApiError {
        return request("GET", path, null);
    }

    public JSONObject post(String path, JSONObject body) throws ApiError {
        return request("POST", path, body);
    }

    private JSONObject request(String method, String path, JSONObject body) throws ApiError {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(base + path).openConnection();
            c.setRequestMethod(method);
            c.setConnectTimeout(12000);
            c.setReadTimeout(20000);
            c.setRequestProperty("Accept", "application/json");
            if (token != null && !token.isEmpty()) {
                c.setRequestProperty("Authorization", "Bearer " + token);
            }
            if (body != null) {
                c.setDoOutput(true);
                c.setRequestProperty("Content-Type", "application/json; charset=utf-8");
                byte[] raw = body.toString().getBytes(StandardCharsets.UTF_8);
                c.setFixedLengthStreamingMode(raw.length);
                OutputStream os = c.getOutputStream();
                try {
                    os.write(raw);
                } finally {
                    os.close();
                }
            }
            int code = c.getResponseCode();
            InputStream is = code >= 400 ? c.getErrorStream() : c.getInputStream();
            String text = readAll(is);
            JSONObject json;
            try {
                json = new JSONObject(text);
            } catch (Exception e) {
                json = new JSONObject();
            }
            if (code >= 400) {
                String msg = json.optString("message", "");
                if (msg.isEmpty()) msg = "HTTP " + code;
                throw new ApiError(code, msg);
            }
            return json;
        } catch (ApiError e) {
            throw e;
        } catch (Exception e) {
            String m = e.getMessage();
            if (m == null || m.isEmpty()) m = e.getClass().getSimpleName();
            throw new ApiError(0, "网络错误：" + m);
        } finally {
            if (c != null) c.disconnect();
        }
    }

    private static String readAll(InputStream is) throws IOException {
        if (is == null) return "";
        ByteArrayOutputStream bo = new ByteArrayOutputStream();
        byte[] buf = new byte[4096];
        int n;
        while ((n = is.read(buf)) > 0) {
            bo.write(buf, 0, n);
        }
        return new String(bo.toByteArray(), StandardCharsets.UTF_8);
    }
}
