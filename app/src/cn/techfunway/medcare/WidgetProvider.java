package cn.techfunway.medcare;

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

/**
 * 桌面小组件：显示"今天还差几次 + 最近一条待打卡"，点「吃了」直接完成。
 *
 * 数据来自 /api/v1/quick（一次请求够渲染），打卡走 /api/v1/checkin。
 * 所有网络都在 goAsync() 拿到的后台线程里跑。
 */
public class WidgetProvider extends AppWidgetProvider {

    static final String ACTION_TAKE = "cn.techfunway.medcare.WIDGET_TAKE";
    static final String ACTION_REFRESH = "cn.techfunway.medcare.WIDGET_REFRESH";
    static final String EXTRA_EVENT_ID = "event_id";
    static final String EXTRA_VERSION = "version";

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
    public void onReceive(Context ctx, Intent intent) {
        String a = intent.getAction();
        boolean handled = ACTION_TAKE.equals(a)
                || ACTION_REFRESH.equals(a)
                || AppWidgetManager.ACTION_APPWIDGET_UPDATE.equals(a);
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

    /** 拉一次 quick 并刷新所有实例。 */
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
        for (int id : ids) {
            mgr.updateAppWidget(id, build(ctx, loggedIn ? quick : null, loggedIn, id));
        }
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
