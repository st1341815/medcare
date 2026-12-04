package cn.techfunway.medcare;

import android.app.Activity;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * 单 Activity：登录（API Key 换 token）+ 今日打卡列表。
 * 零第三方依赖，纯 JDK + Android 原生控件。
 */
public class MainActivity extends Activity {

    private static final String PREFS = "medcare";
    private static final String K_SERVER = "server";
    private static final String K_TOKEN = "token";
    // 留空：首次启动让用户自己填服务端地址。
    // 不要在代码里写死某个人的域名 —— 这是会随 APK 一起公开的。
    private static final String DEFAULT_SERVER = "";

    // 颜色从资源取，深色模式由 values-night 覆盖
    private int C_INK, C_MUTED, C_AMBER, C_DANGER, C_GREEN, C_GHOST_TEXT;

    private SharedPreferences sp;
    private Api api;
    private final ExecutorService pool = Executors.newSingleThreadExecutor();
    private volatile boolean loading = false;

    private View loginPage, mainPage, statsPage;
    private EditText serverInput, keyInput;
    private TextView loginStatus, summary, doneHeader, missedHeader;
    private Button loginBtn, refreshBtn, exitBtn, statsBtn, statsBack, range7, range14, range30;
    private LinearLayout listPending, listDone, listMissed, statsBody;
    private int statsDays = 7;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(R.layout.activity_main);
        sp = getSharedPreferences(PREFS, MODE_PRIVATE);

        C_INK = getColor(R.color.ink);
        C_MUTED = getColor(R.color.muted);
        C_AMBER = getColor(R.color.amber);
        C_DANGER = getColor(R.color.danger);
        C_GREEN = getColor(R.color.green);
        C_GHOST_TEXT = getColor(R.color.ghost_text);

        loginPage = findViewById(R.id.loginPage);
        mainPage = findViewById(R.id.mainPage);
        statsPage = findViewById(R.id.statsPage);
        serverInput = findViewById(R.id.serverInput);
        keyInput = findViewById(R.id.keyInput);
        loginStatus = findViewById(R.id.loginStatus);
        summary = findViewById(R.id.summary);
        doneHeader = findViewById(R.id.doneHeader);
        missedHeader = findViewById(R.id.missedHeader);
        loginBtn = findViewById(R.id.loginBtn);
        refreshBtn = findViewById(R.id.refreshBtn);
        exitBtn = findViewById(R.id.exitBtn);
        statsBtn = findViewById(R.id.statsBtn);
        statsBack = findViewById(R.id.statsBack);
        range7 = findViewById(R.id.range7);
        range14 = findViewById(R.id.range14);
        range30 = findViewById(R.id.range30);
        listPending = findViewById(R.id.listPending);
        listDone = findViewById(R.id.listDone);
        listMissed = findViewById(R.id.listMissed);
        statsBody = findViewById(R.id.statsBody);

        serverInput.setText(sp.getString(K_SERVER, DEFAULT_SERVER));

        loginBtn.setOnClickListener(v -> doLogin());
        refreshBtn.setOnClickListener(v -> refresh());
        exitBtn.setOnClickListener(v -> logout("已退出"));
        statsBtn.setOnClickListener(v -> showStats());
        statsBack.setOnClickListener(v -> showMain());
        range7.setOnClickListener(v -> loadStats(7));
        range14.setOnClickListener(v -> loadStats(14));
        range30.setOnClickListener(v -> loadStats(30));

        String token = sp.getString(K_TOKEN, "");
        api = new Api(sp.getString(K_SERVER, DEFAULT_SERVER));
        if (token != null && !token.isEmpty()) {
            api.setToken(token);
            boolean wasStats = savedInstanceState != null && savedInstanceState.getBoolean("inStats", false);
            if (wasStats) {
                statsDays = savedInstanceState.getInt("statsDays", 7);
                showStats();
            } else {
                showMain();
                refresh();
            }
        } else {
            showLogin(null);
        }
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putBoolean("inStats", statsPage != null && statsPage.getVisibility() == View.VISIBLE);
        out.putInt("statsDays", statsDays);
    }

    @Override
    protected void onDestroy() {
        pool.shutdownNow();
        super.onDestroy();
    }

    // ---------------------------------------------------------------- 登录
    private void doLogin() {
        final String server = serverInput.getText().toString().trim();
        final String key = keyInput.getText().toString().trim();
        if (server.isEmpty()) {
            setLoginStatus("请填写服务器地址", true);
            return;
        }
        if (key.isEmpty()) {
            setLoginStatus("请填写 API Key", true);
            return;
        }
        setLoginStatus("正在连接…", false);
        loginBtn.setEnabled(false);

        final Api candidate = new Api(server);
        pool.execute(() -> {
            try {
                JSONObject body = new JSONObject();
                body.put("api_key", key);
                // 自报设备名，服务端设置页据此区分「哪台手机」
                body.put("device", deviceName());
                JSONObject r = candidate.post("/api/v1/auth", body);
                final String token = r.optString("token", "");
                if (token.isEmpty()) {
                    throw new Api.ApiError(0, "服务端没有返回令牌");
                }
                sp.edit()
                        .putString(K_SERVER, candidate.base())
                        .putString(K_TOKEN, token)
                        .apply();
                runOnUiThread(() -> {
                    loginBtn.setEnabled(true);
                    api = candidate;
                    api.setToken(token);
                    keyInput.setText("");
                    setLoginStatus("", false);
                    showMain();
                    refresh();
                });
            } catch (final Api.ApiError e) {
                runOnUiThread(() -> {
                    loginBtn.setEnabled(true);
                    String m = e.getMessage();
                    if (e.code == 401) m = "API Key 无效，请核对服务端 appkey";
                    setLoginStatus(m, true);
                });
            } catch (final Exception e) {
                runOnUiThread(() -> {
                    loginBtn.setEnabled(true);
                    setLoginStatus("连接失败：" + e.getMessage(), true);
                });
            }
        });
    }

    private void setLoginStatus(String msg, boolean error) {
        loginStatus.setTextColor(error ? C_DANGER : C_MUTED);
        loginStatus.setText(msg == null ? "" : msg);
    }

    /** 设备标识：机型 + Android 版本，例如 "Pixel 7 · Android 14" */
    private static String deviceName() {
        String model = android.os.Build.MODEL == null ? "" : android.os.Build.MODEL.trim();
        if (model.isEmpty()) {
            String maker = android.os.Build.MANUFACTURER == null ? "" : android.os.Build.MANUFACTURER.trim();
            model = maker.isEmpty() ? "Android 设备" : maker + " 设备";
        }
        String rel = android.os.Build.VERSION.RELEASE == null ? "" : android.os.Build.VERSION.RELEASE.trim();
        return rel.isEmpty() ? model : model + " · Android " + rel;
    }

    private void logout(String msg) {
        sp.edit().remove(K_TOKEN).apply();
        if (api != null) api.setToken(null);
        showLogin(msg);
    }

    private void showLogin(String msg) {
        loginPage.setVisibility(View.VISIBLE);
        mainPage.setVisibility(View.GONE);
        statsPage.setVisibility(View.GONE);
        if (msg != null) setLoginStatus(msg, true);
    }

    private void showMain() {
        loginPage.setVisibility(View.GONE);
        mainPage.setVisibility(View.VISIBLE);
        statsPage.setVisibility(View.GONE);
    }

    // ---------------------------------------------------------------- 数据
    private void refresh() {
        if (loading) return;
        loading = true;
        summary.setText(R.string.loading);
        pool.execute(() -> {
            try {
                final JSONObject today = api.get("/api/v1/today");
                runOnUiThread(() -> {
                    loading = false;
                    render(today);
                });
            } catch (final Api.ApiError e) {
                runOnUiThread(() -> {
                    loading = false;
                    if (e.code == 401) {
                        logout("登录已过期，请重新填写 API Key");
                    } else {
                        summary.setText("刷新失败：" + e.getMessage());
                    }
                });
            }
        });
    }

    private void checkin(final JSONObject item) {
        final int eid = item.optInt("event_id", 0);
        final int ver = item.optInt("version", 1);
        summary.setText("提交中…");
        pool.execute(() -> {
            try {
                JSONObject body = new JSONObject();
                body.put("event_id", eid);
                body.put("version", ver);
                final JSONObject r = api.post("/api/v1/checkin", body);
                runOnUiThread(() -> {
                    toast(r.optString("message", "已记录"));
                    JSONObject today = r.optJSONObject("today");
                    if (today != null) render(today);
                    else refresh();
                    WidgetProvider.notifyChanged(MainActivity.this);
                });
            } catch (final Exception e) {
                runOnUiThread(() -> {
                    String m = "打卡失败：" + e.getMessage();
                    toast(m);
                    summary.setText(m);
                });
            }
        });
    }

    private void undo(final JSONObject item) {
        final int eid = item.optInt("event_id", 0);
        pool.execute(() -> {
            try {
                JSONObject body = new JSONObject();
                body.put("event_id", eid);
                final JSONObject r = api.post("/api/v1/undo", body);
                runOnUiThread(() -> {
                    toast(r.optString("message", "已撤销"));
                    JSONObject today = r.optJSONObject("today");
                    if (today != null) render(today);
                    else refresh();
                    WidgetProvider.notifyChanged(MainActivity.this);
                });
            } catch (final Exception e) {
                runOnUiThread(() -> toast("撤销失败：" + e.getMessage()));
            }
        });
    }

    // ---------------------------------------------------------------- 统计
    private void showStats() {
        mainPage.setVisibility(View.GONE);
        statsPage.setVisibility(View.VISIBLE);
        loadStats(statsDays);
    }

    private void loadStats(int days) {
        statsDays = days;
        updateRangeButtons();
        statsBody.removeAllViews();
        statsBody.addView(hintView("加载中…"));
        pool.execute(() -> {
            try {
                final JSONObject s = api.get("/api/v1/stats?days=" + days);
                runOnUiThread(() -> renderStats(s));
            } catch (final Exception e) {
                runOnUiThread(() -> {
                    statsBody.removeAllViews();
                    statsBody.addView(hintView("加载失败：" + e.getMessage()));
                });
            }
        });
    }

    private void updateRangeButtons() {
        Button[] all = {range7, range14, range30};
        int[] vals = {7, 14, 30};
        for (int i = 0; i < all.length; i++) {
            boolean on = vals[i] == statsDays;
            all[i].setBackgroundResource(on ? R.drawable.bg_button_primary : R.drawable.bg_button_ghost);
            all[i].setTextColor(on ? Color.WHITE : C_GREEN);
        }
    }

    private void renderStats(JSONObject s) {
        statsBody.removeAllViews();
        JSONObject ov = s.optJSONObject("overview");
        double rate = ov == null ? 0 : ov.optDouble("completion_rate", 0);
        int done = ov == null ? 0 : ov.optInt("done");
        int missed = ov == null ? 0 : ov.optInt("missed");
        int streak = ov == null ? 0 : ov.optInt("clean_streak_days");

        LinearLayout card = newCard();
        card.addView(newText(String.format(Locale.US, "%.0f%%", rate * 100), 38, C_GREEN, true));
        TextView cap = newText("完成率 · " + s.optString("from") + " ~ " + s.optString("to"), 13, C_MUTED, false);
        cap.setPadding(0, dp(2), 0, dp(14));
        card.addView(cap);

        LinearLayout metrics = new LinearLayout(this);
        metrics.setOrientation(LinearLayout.HORIZONTAL);
        metrics.addView(metric("完成", String.valueOf(done)), weight1());
        metrics.addView(metric("漏服", String.valueOf(missed)), weight1());
        metrics.addView(metric("连续无漏", streak + " 天"), weight1());
        card.addView(metrics);
        statsBody.addView(card);

        LinearLayout dayCard = newCard();
        dayCard.addView(sectionTitle("每日完成"));
        JSONArray trend = s.optJSONArray("trend");
        if (trend == null || trend.length() == 0) {
            dayCard.addView(hintView("这段时间没有安排"));
        } else {
            for (int i = 0; i < trend.length(); i++) {
                JSONObject p = trend.optJSONObject(i);
                if (p != null) dayCard.addView(dayRow(p));
            }
        }
        statsBody.addView(dayCard);

        JSONArray meds = s.optJSONArray("by_medicine");
        if (meds != null && meds.length() > 0) {
            LinearLayout medCard = newCard();
            medCard.addView(sectionTitle("按药品"));
            for (int i = 0; i < meds.length(); i++) {
                JSONObject m = meds.optJSONObject(i);
                if (m != null) medCard.addView(medRow(m));
            }
            statsBody.addView(medCard);
        }
    }

    private View dayRow(JSONObject p) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(android.view.Gravity.CENTER_VERTICAL);
        row.setPadding(0, dp(5), 0, dp(5));

        String d = p.optString("date", "");
        TextView tv = newText(d.length() >= 10 ? d.substring(5) : d, 12, C_MUTED, false);
        tv.setWidth(dp(46));
        row.addView(tv);

        int total = p.optInt("total", 0);
        int done = p.optInt("done", 0);
        double rate = total == 0 ? 0 : (double) done / total;
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(0, dp(8), 1);
        blp.leftMargin = dp(6);
        blp.rightMargin = dp(8);
        row.addView(bar(rate, 8), blp);

        TextView num = newText(total == 0 ? "—" : done + "/" + total, 12,
                total == 0 ? C_MUTED : C_INK, false);
        num.setWidth(dp(44));
        num.setGravity(android.view.Gravity.RIGHT);
        row.addView(num);
        return row;
    }

    private View medRow(JSONObject m) {
        LinearLayout wrap = new LinearLayout(this);
        wrap.setOrientation(LinearLayout.VERTICAL);
        wrap.setPadding(0, dp(7), 0, dp(7));

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(android.view.Gravity.CENTER_VERTICAL);
        top.addView(newText(m.optString("label", ""), 14, C_INK, false), weight1());
        top.addView(newText(m.optInt("done") + "/" + m.optInt("total"), 12, C_MUTED, false));
        wrap.addView(top);

        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, dp(6));
        blp.topMargin = dp(6);
        wrap.addView(bar(m.optDouble("rate", 0), 6), blp);
        return wrap;
    }

    private LinearLayout bar(double rate, int heightDp) {
        LinearLayout bar = new LinearLayout(this);
        bar.setOrientation(LinearLayout.HORIZONTAL);
        float r = (float) Math.max(0, Math.min(1, rate));
        if (r > 0) {
            View on = new View(this);
            on.setBackgroundColor(C_GREEN);
            bar.addView(on, new LinearLayout.LayoutParams(0, dp(heightDp), r));
        }
        View off = new View(this);
        off.setBackgroundColor(getColor(R.color.bar_off));
        bar.addView(off, new LinearLayout.LayoutParams(0, dp(heightDp), Math.max(0.0001f, 1 - r)));
        return bar;
    }

    private View metric(String label, String value) {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        l.addView(newText(value, 20, C_INK, true));
        l.addView(newText(label, 12, C_MUTED, false));
        return l;
    }

    private LinearLayout newCard() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        l.setBackgroundResource(R.drawable.bg_card);
        l.setPadding(dp(16), dp(16), dp(16), dp(16));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.bottomMargin = dp(10);
        l.setLayoutParams(lp);
        return l;
    }

    private TextView sectionTitle(String s) {
        TextView t = newText(s, 13, C_MUTED, false);
        t.setPadding(0, 0, 0, dp(6));
        return t;
    }

    private TextView hintView(String s) {
        TextView t = newText(s, 14, C_MUTED, false);
        t.setGravity(android.view.Gravity.CENTER);
        t.setPadding(dp(24), dp(24), dp(24), dp(24));
        return t;
    }

    private TextView newText(String s, int sp, int color, boolean bold) {
        TextView t = new TextView(this);
        t.setText(s == null ? "" : s);
        t.setTextSize(sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(null, android.graphics.Typeface.BOLD);
        return t;
    }

    private LinearLayout.LayoutParams weight1() {
        return new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1);
    }

    // ---------------------------------------------------------------- 渲染
    private void render(JSONObject t) {
        String date = t.optString("date", "");
        String now = t.optString("server_time", "");
        int pending = t.optInt("pending_count", 0);
        currentDate = date;

        if (pending > 0) {
            summary.setText("今天还差 " + pending + " 次 · " + date + " " + hhmm(now));
        } else {
            summary.setText("今天的药都记上了 · " + date);
        }

        listPending.removeAllViews();
        listDone.removeAllViews();
        listMissed.removeAllViews();

        JSONArray ps = t.optJSONArray("pending");
        if (ps == null || ps.length() == 0) {
            addHint(listPending, "今天的药都记上了 👍");
        } else {
            for (int i = 0; i < ps.length(); i++) {
                final JSONObject it = ps.optJSONObject(i);
                if (it == null) continue;
                addDose(listPending, it, getString(R.string.btn_take), false, () -> checkin(it));
            }
        }

        JSONArray ds = t.optJSONArray("done");
        if (ds != null && ds.length() > 0) {
            doneHeader.setVisibility(View.VISIBLE);
            for (int i = 0; i < ds.length(); i++) {
                final JSONObject it = ds.optJSONObject(i);
                if (it == null) continue;
                addDose(listDone, it, getString(R.string.btn_undo), true, () -> undo(it));
            }
        } else {
            doneHeader.setVisibility(View.GONE);
        }

        JSONArray ms = t.optJSONArray("missed");
        if (ms != null && ms.length() > 0) {
            missedHeader.setVisibility(View.VISIBLE);
            for (int i = 0; i < ms.length(); i++) {
                final JSONObject it = ms.optJSONObject(i);
                if (it == null) continue;
                addDose(listMissed, it, getString(R.string.btn_makeup), false, () -> checkin(it));
            }
        } else {
            missedHeader.setVisibility(View.GONE);
        }
    }

    private void addDose(LinearLayout parent, JSONObject it, String actionText,
                         boolean doneStyle, final Runnable action) {
        View v = getLayoutInflater().inflate(R.layout.item_dose, parent, false);
        TextView name = v.findViewById(R.id.medName);
        TextView meta = v.findViewById(R.id.medMeta);
        Button btn = v.findViewById(R.id.actionBtn);

        String med = it.optString("medicine", "未知药品");
        String time = it.optString("time", "");
        String dose = it.optString("dose", "");
        boolean overdue = it.optBoolean("overdue", false);
        boolean done = "done".equals(it.optString("status", ""));
        String date = it.optString("date", "");

        name.setText(done ? "✓ " + med : med);

        StringBuilder sb = new StringBuilder();
        if (!date.isEmpty() && !date.equals(currentDate)) {
            sb.append(date).append(" ");
        }
        sb.append(time);
        if (!dose.isEmpty()) sb.append(" · ").append(dose);
        if (done) {
            String ct = it.optString("completed_time", "");
            if (!ct.isEmpty()) sb.append(" · 已记录 ").append(ct);
        } else if (overdue) {
            sb.append(" · 已过点");
            meta.setTextColor(C_AMBER);
        }
        meta.setText(sb.toString());
        if (!done && !overdue) meta.setTextColor(C_MUTED);

        if (doneStyle) {
            name.setTextColor(C_GHOST_TEXT);
            btn.setBackgroundResource(R.drawable.bg_button_ghost);
            btn.setTextColor(C_GHOST_TEXT);
        } else {
            name.setTextColor(C_INK);
        }
        btn.setText(actionText);
        btn.setOnClickListener(x -> action.run());

        parent.addView(v);
    }

    private String currentDate = "";

    private void addHint(LinearLayout parent, String text) {
        TextView tv = new TextView(this);
        tv.setText(text);
        tv.setTextColor(C_MUTED);
        tv.setTextSize(14f);
        tv.setGravity(android.view.Gravity.CENTER);
        int p = dp(28);
        tv.setPadding(p, p, p, p);
        parent.addView(tv);
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private static String hhmm(String ts) {
        if (ts == null) return "";
        int i = ts.indexOf(' ');
        if (i > 0 && ts.length() >= i + 6) return ts.substring(i + 1, i + 6);
        return ts;
    }

    private void toast(String m) {
        Toast.makeText(this, m, Toast.LENGTH_SHORT).show();
    }
}
