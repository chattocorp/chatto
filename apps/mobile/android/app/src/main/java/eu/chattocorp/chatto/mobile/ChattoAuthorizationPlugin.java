package eu.chattocorp.chatto.mobile;

import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import androidx.browser.customtabs.CustomTabsClient;
import androidx.browser.customtabs.CustomTabsIntent;
import androidx.browser.customtabs.CustomTabsService;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.util.ArrayList;
import java.util.List;

/**
 * Opens one time-bounded sign-in attempt in a Custom Tab and returns the
 * OAuth callback URL to the shared frontend.
 *
 * The frontend owns PKCE, state validation, and the token exchange. This plugin
 * only presents the server's authorization page and accepts the exact mobile
 * callback. Android has no system equivalent of ASWebAuthenticationSession
 * that works with every browser, so the callback arrives as an intent through
 * the activity's intent filter, and a return to the app without a callback
 * counts as cancellation.
 */
@CapacitorPlugin(name = "ChattoAuthorization")
public class ChattoAuthorizationPlugin extends Plugin {

    static final String CALLBACK_SCHEME = "eu.chattocorp.chatto.mobile";
    static final String CALLBACK_PATH = "/oauth/callback";
    static final String CLIENT_ID = "eu.chattocorp.chatto.mobile";
    static final String CALLBACK = CALLBACK_SCHEME + ":" + CALLBACK_PATH;
    private static final long TIMEOUT_MILLIS = 5 * 60 * 1000;
    /** The frontend treats this code as a deliberate close, not as a failure. */
    private static final String CANCELLED = "CANCELLED";
    private static final String TIMED_OUT = "The sign-in attempt timed out.";

    private final Handler handler = new Handler(Looper.getMainLooper());
    private PluginCall pending;
    /** True after the activity paused for the Custom Tab of the pending attempt. */
    private boolean leftApp;
    private Runnable timeout;
    /**
     * The end of the pending attempt on the elapsed-realtime clock. The timer
     * uses uptime, which stops during deep sleep, so callbacks and resumes
     * also check this deadline.
     */
    private long deadline;

    @PluginMethod
    public void authorize(PluginCall call) {
        handler.post(() -> start(call));
    }

    private void start(PluginCall call) {
        if (pending != null) {
            call.reject("A sign-in attempt is already active.");
            return;
        }
        Uri url = parseAuthorizationURL(call.getString("url"));
        if (url == null) {
            call.reject("Sign-in requires an HTTPS server and the mobile callback.");
            return;
        }
        pending = call;
        leftApp = false;
        deadline = SystemClock.elapsedRealtime() + TIMEOUT_MILLIS;
        try {
            // Open the page in a browser, not in an app that claims the server
            // domain through App Links: that app cannot return the callback.
            String browser = CustomTabsClient.getPackageName(getContext(), customTabsBrowsers());
            if (browser == null) {
                finish(null, "Sign-in needs a browser that supports Custom Tabs.", null);
                return;
            }
            CustomTabsIntent tab = new CustomTabsIntent.Builder().setShowTitle(true).build();
            tab.intent.setPackage(browser);
            tab.launchUrl(getActivity(), url);
        } catch (RuntimeException e) {
            // No browser can open the page. Do not expose the native error.
            finish(null, "The sign-in session could not be started.", null);
            return;
        }
        PluginCall attempt = call;
        timeout = () -> {
            if (pending == attempt) finish(null, TIMED_OUT, null);
        };
        handler.postDelayed(timeout, TIMEOUT_MILLIS);
    }

    /**
     * The installed browsers that support Custom Tabs. AndroidX prefers the
     * default browser when it is in this list. Any app can declare a Custom
     * Tabs service, so keep only apps that also open generic web links.
     */
    private List<String> customTabsBrowsers() {
        PackageManager manager = getContext().getPackageManager();
        Intent web = new Intent(Intent.ACTION_VIEW, Uri.parse("https://"))
            .addCategory(Intent.CATEGORY_BROWSABLE);
        List<String> packages = new ArrayList<>();
        for (ResolveInfo info : manager.queryIntentActivities(web, PackageManager.MATCH_ALL)) {
            Intent service = new Intent(CustomTabsService.ACTION_CUSTOM_TABS_CONNECTION)
                .setPackage(info.activityInfo.packageName);
            if (manager.resolveService(service, 0) != null) packages.add(info.activityInfo.packageName);
        }
        return packages;
    }

    /** Accept only an HTTPS authorization URL for the official mobile client. */
    private static Uri parseAuthorizationURL(String raw) {
        if (raw == null) return null;
        Uri url = Uri.parse(raw);
        if (!"https".equals(url.getScheme()) || url.getHost() == null || url.getHost().isEmpty() || url.getUserInfo() != null) {
            return null;
        }
        List<String> redirects = url.getQueryParameters("redirect_uri");
        List<String> clients = url.getQueryParameters("client_id");
        if (!List.of(CALLBACK).equals(redirects) || !List.of(CLIENT_ID).equals(clients)) return null;
        return url;
    }

    /** Accept only the exact callback shape; the frontend validates its query. */
    static boolean isCallback(Uri uri) {
        return (
            uri != null &&
            CALLBACK_SCHEME.equals(uri.getScheme()) &&
            uri.getHost() == null &&
            CALLBACK_PATH.equals(uri.getPath()) &&
            uri.getFragment() == null
        );
    }

    @Override
    protected void handleOnNewIntent(Intent intent) {
        Uri data = intent.getData();
        if (pending == null || !Intent.ACTION_VIEW.equals(intent.getAction()) || !isCallback(data)) return;
        if (expired()) finish(null, TIMED_OUT, null);
        else finish(data.toString(), null, null);
    }

    @Override
    protected void handleOnPause() {
        if (pending != null) leftApp = true;
    }

    @Override
    protected void handleOnResume() {
        // A callback intent arrives before onResume. A resume without one means
        // that the person closed the Custom Tab or switched back to the app.
        if (pending == null || !leftApp) return;
        if (expired()) finish(null, TIMED_OUT, null);
        else finish(null, "Sign-in was cancelled.", CANCELLED);
    }

    private boolean expired() {
        return SystemClock.elapsedRealtime() >= deadline;
    }

    @Override
    protected void handleOnDestroy() {
        if (timeout != null) handler.removeCallbacks(timeout);
    }

    private void finish(String callback, String error, String code) {
        PluginCall call = pending;
        pending = null;
        leftApp = false;
        if (timeout != null) handler.removeCallbacks(timeout);
        timeout = null;
        if (call == null) return;
        if (callback == null) {
            // Do not expose provider URLs or native errors to logs.
            call.reject(error, code);
            return;
        }
        JSObject result = new JSObject();
        result.put("url", callback);
        call.resolve(result);
    }
}
