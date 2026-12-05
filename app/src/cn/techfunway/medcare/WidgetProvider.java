package cn.techfunway.medcare;

import android.app.AlarmManager;
import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.view.View;
import android.widget.RemoteViews;

import org.json.JSONObject;

import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.TimeZone;

/**
 * 桌面小组件：显示「今天还差几次 + 最近一条待打卡」，点「吃了」直接完成。
 *
 * 刷新策略（这是重点）：
 *   Android 的 updatePeriodMillis 只是「系统愿意唤醒的最小间隔」，
 *   在 Doze / App Standby / 厂商后台限制下会被推迟到几小时 —— 只靠它
 *   小组件会长时间停在旧数据。所以这里自己用 AlarmManager 调度：
 *     1. 每次刷新后重设下一次闹钟（兜底 30 分钟）
 *     2. 如果服务端给了「下一条待打卡时间」且在未来 3 小时内，
 *        就在该时刻前 1 分钟唤醒 —— 到点那一刻数据是新的
 *     3. setAndAllowWhileIdle 在 Doze 下也能触发，且不需要精确闹钟权限
 *   另外打卡、撤销、打开 App 都会主动推一次。
 */
public class WidgetProvider extends AppWidgetProvider {

    static final String ACTION_TAKE = "cn.techfunway.medcare.WIDGET_TAKE";
    static final String ACTION_REFRESH = "cn.techfunway.medcare.WIDGET_REFRESH";
    static final String ACTION_ALARM = "cn.techfunway.medcare.WIDGET_ALARM";
    static final String EXTRA_EVENT_ID = "event_id";
    static final String EXTRA_VERSION = "version";

    /** 兜底刷新间隔：系统限制下实际可能更晚，但这是我们能要求的最快节奏 */
    private static final long REFRESH_INTERVAL_MS = 30 * 60 * 1000L;
    /** 下一条待打卡时间在这个窗口内，就按「到点前 1 分钟」唤醒 */
    private static final long AHEAD_WINDOW_MS = 3 * 60 * 60 * 1000L;
    private static final int REQ_ALARM = 4000;

    private static final String PREFS = "medcare";
    private static final String K_SERVER = "server";
    private static final String K_TOKEN = "token";

    @Override
    public void onUpdate(Context ctx, AppWidgetManager mgr, int[] ids) {
        for (int id : ids) {
            mgr.updateAppWidget(id, build(ctx, null));
        }
    }

    @Override
    public void onEnabled(Context ctx) {
        scheduleNext(ctx, 0);
    }

    @Override
    public void onDisabled(Context ctx) {
        cancelAlarm(ctx);
    }

    @Override
    public void onReceive(Context ctx, Intent intent) {
        String a = intent.getAction();
        boolean handled = ACTION_TAKE.equals(a)
                || ACTION_REFRESH.equals(a)
                || ACTION_ALARM.equals(a)
                || Intent.ACTION_BOOT_COMPLETED.equals(a)
                || AppWidgetManager.ACTION_APPWIDGET_UPDATE.equals(a)
                || AppWidgetManager.ACTION_APPWIDGET_ENABLED.equals(a);
        if (!handled) {
            super.onReceive(ctx, intent);
            return;
        }
        final PendingResult pr = goAsync();
        final Context app = ctx.getApplicationContext();
        final Intent in = new Intent(intent);
        new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    if (ACTION_TAKE.equals(in.getAction())) {
                        take(app, in);
                    }
                    refreshAll(app);
                } catch (Exception ignored) {
                } finally {
                    pr.finish();
                }
            }
        }).start();
    }

    // ---------------------------------------------------------------- 动作
    private static void take(Context ctx, Intent in) {
        int eid = in.getIntExtra(EXTRA_EVENT_ID, 0);
        int ver = in.getIntExtra(EXTRA_VERSION, 1);
        if (eid <= 0) return;
        Api api = apiFromPrefs(ctx);
        if (api == null) return;
        try {
            JSONObject body = new JSONObject();
            body.put("event_id", eid);
            body.put("version", ver);
            api.post("/api/v1/checkin", body);
        } catch (Exception ignored) {
        }
    }

    /** 拉一次 quick 并刷新所有实例，同时安排下一次唤醒。 */
    static void refreshAll(Context ctx) {
        AppWidgetManager mgr = AppWidgetManager.getInstance(ctx);
        int[] ids = mgr.getAppWidgetIds(new ComponentName(ctx, WidgetProvider.class));
        if (ids == null || ids.length == 0) return;

        JSONObject quick = null;
        boolean loggedIn = false;
        Api api = apiFromPrefs(ctx);
        if (api != null) {
            loggedIn = true;
            try {
                quick = api.get("/api/v1/quick");
            } catch (Exception ignored) {
            }
        }

        long nextAt = 0;
        if (quick != null) {
            nextAt = parseIsoUtc(quick.optString("next_at", ""));
        }
        for (int id : ids) {
            mgr.updateAppWidget(id, build(ctx, loggedIn ? quick : null, loggedIn, id));
        }
        scheduleNext(ctx, nextAt);
    }

    // ---------------------------------------------------------------- 定时
    /**
     * 安排下一次唤醒。
     *
     * nextAt 是服务端给的下一条待打卡时间（毫秒时间戳，0 表示没有）：
     * 它在未来 3 小时内就按「到点前 1 分钟」唤醒，否则退回 30 分钟兜底。
     */
    private static void scheduleNext(Context ctx, long nextAt) {
        AlarmManager am = (AlarmManager) ctx.getSystemService(Context.ALARM_SERVICE);
        if (am == null) return;

        long now = System.currentTimeMillis();
        long trigger = now + REFRESH_INTERVAL_MS;
        if (nextAt > now && nextAt - now < AHEAD_WINDOW_MS) {
            // 至少留 60 秒，避免和服务端时间差打转
            trigger = Math.max(now + 60_000L, nextAt - 60_000L);
        }

        Intent i = new Intent(ctx, WidgetProvider.class).setAction(ACTION_ALARM);
        PendingIntent pi = PendingIntent.getBroadcast(ctx, REQ_ALARM, i, piFlags());
        try {
            // setAndAllowWhileIdle 在 Doze 下仍会触发，且不需要 SCHEDULE_EXACT_ALARM
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, trigger, pi);
        } catch (Exception e) {
            am.set(AlarmManager.RTC_WAKEUP, trigger, pi);
        }
    }

    private static void cancelAlarm(Context ctx) {
        AlarmManager am = (AlarmManager) ctx.getSystemService(Context.ALARM_SERVICE);
        if (am == null) return;
        Intent i = new Intent(ctx, WidgetProvider.class).setAction(ACTION_ALARM);
        PendingIntent pi = PendingIntent.getBroadcast(ctx, REQ_ALARM, i, piFlags());
        am.cancel(pi);
        pi.cancel();
    }

    private static Api apiFromPrefs(Context ctx) {
        SharedPreferences sp = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        String token = sp.getString(K_TOKEN, "");
        if (token == null || token.isEmpty()) return null;
        Api api = new Api(sp.getString(K_SERVER, ""));
        api.setToken(token);
        return api;
    }

    // ---------------------------------------------------------------- 渲染
    private static RemoteViews build(Context ctx, JSONObject quick) {
        return build(ctx, quick, apiFromPrefs(ctx) != null, 0);
    }

    private static RemoteViews build(Context ctx, JSONObject quick, boolean loggedIn, int widgetId) {
        RemoteViews v = new RemoteViews(ctx.getPackageName(), R.layout.widget_main);

        // 整块点击 → 打开 App
        Intent open = new Intent(ctx, MainActivity.class);
        open.setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        v.setOnClickPendingIntent(R.id.wTitle,
                PendingIntent.getActivity(ctx, 1000 + widgetId, open, piFlags()));
        v.setOnClickPendingIntent(R.id.wMed,
                PendingIntent.getActivity(ctx, 1001 + widgetId, open, piFlags()));
        v.setOnClickPendingIntent(R.id.wMeta,
                PendingIntent.getActivity(ctx, 1002 + widgetId, open, piFlags()));

        // 刷新
        Intent refresh = new Intent(ctx, WidgetProvider.class).setAction(ACTION_REFRESH);
        v.setOnClickPendingIntent(R.id.wRefresh,
                PendingIntent.getBroadcast(ctx, 2000 + widgetId, refresh, piFlags()));

        // 更新时间：让用户一眼看出数据新不新
        v.setTextViewText(R.id.wUpdated, "更新于 " + hhmm(System.currentTimeMillis()));

        if (!loggedIn) {
            v.setTextViewText(R.id.wCount, "--");
            v.setTextViewText(R.id.wUnit, "");
            v.setTextViewText(R.id.wMed, "未登录");
            v.setTextViewText(R.id.wMeta, "点这里打开 App 填写 API Key");
            v.setViewVisibility(R.id.wTake, View.GONE);
            return v;
        }
        if (quick == null) {
            v.setTextViewText(R.id.wCount, "--");
            v.setTextViewText(R.id.wUnit, "次");
            v.setTextViewText(R.id.wMed, "读取失败");
            v.setTextViewText(R.id.wMeta, "点「刷新」重试");
            v.setViewVisibility(R.id.wTake, View.GONE);
            return v;
        }

        int pending = quick.optInt("pending_count", 0);
        JSONObject first = quick.optJSONObject("first");

        if (pending <= 0 || first == null) {
            v.setTextViewText(R.id.wCount, "0");
            v.setTextViewText(R.id.wUnit, "次");
            v.setTextViewText(R.id.wMed, "今天的药都记上了");
            v.setTextViewText(R.id.wMeta, quick.optString("date", ""));
            v.setViewVisibility(R.id.wTake, View.GONE);
            return v;
        }

        v.setTextViewText(R.id.wCount, String.valueOf(pending));
        v.setTextViewText(R.id.wUnit, "次");
        v.setTextViewText(R.id.wMed, first.optString("medicine", ""));
        String meta = first.optString("time", "");
        String dose = first.optString("dose", "");
        if (!dose.isEmpty()) meta = meta + " · " + dose;
        if (pending > 1) meta = meta + " · 还有 " + (pending - 1) + " 条";
        v.setTextViewText(R.id.wMeta, meta);
        v.setViewVisibility(R.id.wTake, View.VISIBLE);

        Intent take = new Intent(ctx, WidgetProvider.class).setAction(ACTION_TAKE);
        take.putExtra(EXTRA_EVENT_ID, first.optInt("event_id", 0));
        take.putExtra(EXTRA_VERSION, first.optInt("version", 1));
        v.setOnClickPendingIntent(R.id.wTake,
                PendingIntent.getBroadcast(ctx, 3000 + widgetId, take, piFlags()));
        return v;
    }

    private static int piFlags() {
        return PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE;
    }

    /** 解析服务端的 UTC 时间（形如 2026-12-05T12:00:00Z），失败返回 0 */
    private static long parseIsoUtc(String s) {
        if (s == null || s.isEmpty()) return 0;
        try {
            SimpleDateFormat f = new SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US);
            f.setTimeZone(TimeZone.getTimeZone("UTC"));
            Date d = f.parse(s);
            return d == null ? 0 : d.getTime();
        } catch (Exception e) {
            return 0;
        }
    }

    private static String hhmm(long millis) {
        return new SimpleDateFormat("HH:mm", Locale.US).format(new Date(millis));
    }

    /** 供 MainActivity 在打卡/撤销后调用。 */
    static void notifyChanged(Context ctx) {
        final Context app = ctx.getApplicationContext();
        new Thread(new Runnable() {
            @Override
            public void run() {
                refreshAll(app);
            }
        }).start();
    }
}
