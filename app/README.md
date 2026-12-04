# MedCare 安卓客户端

配合本仓库服务端的原生 App。约 100 KB，**零第三方依赖**——不用 AndroidX、不用 Gradle，纯 JDK + 原生控件，命令行构建。

## 功能

- 今日列表一键打卡（扣库存、进依从性统计）
- 撤销打卡、补记最近三天的空档
- **桌面小组件**：显示待打卡数量与最近一条，点一下就完成，不用打开 App
- 统计页：7 / 14 / 30 天完成率与每日条形图
- 深色模式跟随系统

## 首次使用

1. 在服务端 **应用 → 设置 → App 接入 → 生成密钥**，复制 API Key
2. 打开 App，填两项：
   - **服务器地址**：`https://你的域名:8443` 或 `http://NAS-IP:18080`
   - **API Key**：上一步复制的 `mck_...`
3. 连接后长期免登录

> 外网访问请务必用 `https://`，否则 API Key 与令牌是明文过网。

## 认证流程

```
App ──POST /api/v1/auth {api_key, device}──▶ 服务端
    ◀── token（30 天）──────────────────────
App ──Authorization: Bearer <token>────────▶ /api/v1/today | checkin | undo
```

- API Key 只在首次连接时发送，之后全部用短期 token
- token 存 SharedPreferences，重启免登录
- 服务端在「App 接入」里撤销密钥后，新登录立即失效（已发出的 token 有效到过期）

## 构建

要求：

| 依赖 | 版本 |
|---|---|
| JDK | 17+ |
| Android SDK | `platforms/android-35` + 任一 `build-tools`（需含 aapt2 / d8 / apksigner / zipalign） |

```bash
ANDROID_SDK_ROOT=/path/to/android-sdk ./build.sh
```

脚本会自动探测 `build-tools` 与 `platforms` 目录（兼容 `build-tools/35.0.0` 与 `bt/android-14` 两种布局）。

构建链路：

```
aapt2 compile → aapt2 link → javac → d8 → zip → zipalign → apksigner
```

首次构建会自动生成签名密钥 `medcare-release.jks` 与密码文件 `keystore.pass`（都在 `.gitignore` 里）。

**升级 App 必须用同一个签名密钥**，丢了只能卸载重装。请把这两个文件备份到安全的地方。

## CI 自动构建

打 tag（`v*`）时 GitHub Actions 会自动构建 APK，产物同时进入 Release 与 Artifact。

签名密钥通过仓库 Secrets 提供：

| Secret | 内容 |
|---|---|
| `KEYSTORE_BASE64` | `base64 -w0 medcare-release.jks` 的输出 |
| `KEYSTORE_PASSWORD` | `keystore.pass` 的内容 |

设置路径：**Settings → Secrets and variables → Actions → New repository secret**。

没配这两个 Secret 时，CI 会用临时密钥签名——**只能验证代码能编过，装不到已发布的 App 上**，产物只进 Artifact 不进 Release。

也可以在 Actions 页面手动触发（`workflow_dispatch`）。

## 为什么不用 Gradle

- 构建 3 秒完成，零网络依赖（不需要下载 Gradle、AndroidX、Kotlin 插件）
- 产物 100 KB（常规 Gradle + AndroidX 方案 2–3 MB）
- 代码量可控：4 个 Java 文件 + 少量布局

代价是不能用 AndroidX，所以列表是 `ScrollView + LinearLayout` 动态拼装，没有 RecyclerView 的复用——三条药的场景完全够用。

## 目录

```
AndroidManifest.xml   清单（权限、小组件声明）
build.sh              构建脚本
src/cn/techfunway/medcare/
  MainActivity.java   登录 + 今日列表 + 统计页
  WidgetProvider.java 桌面小组件（RemoteViews + 后台线程）
  Api.java            极简 HTTP 客户端（HttpURLConnection + org.json）
res/
  layout/             页面与小组件布局
  values/             颜色、字符串、主题
  values-night/       深色模式配色
  xml/widget_info.xml 小组件声明
```
