package eu.chattocorp.chatto.mobile;

import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.webkit.WebView;
import android.widget.TextView;
import androidx.activity.EdgeToEdge;
import androidx.activity.OnBackPressedCallback;
import androidx.core.splashscreen.SplashScreen;
import androidx.webkit.WebViewFeature;
import com.getcapacitor.BridgeActivity;

/** Hosts the bundled frontend and registers Chatto's native capabilities. */
public class MainActivity extends BridgeActivity {

    /** Release the launch screen even when the page cannot report its first paint. */
    private static final long LAUNCH_FALLBACK_MILLIS = 3000;

    private volatile boolean launching = true;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        // Keep the launch screen until the bundled HTML has had a paint
        // opportunity. This covers WebView startup without a minimum display time.
        SplashScreen.installSplashScreen(this).setKeepOnScreenCondition(() -> launching);
        new Handler(Looper.getMainLooper()).postDelayed(this::revealWebContent, LAUNCH_FALLBACK_MILLIS);
        registerPlugin(ChattoAuthorizationPlugin.class);
        registerPlugin(ChattoShellPlugin.class);
        super.onCreate(savedInstanceState);
        // Android 15 and later draw behind the system bars by default. Do the
        // same on earlier versions, so the inset handling and the bar colours
        // that ChattoShellPlugin sets work the same on all versions.
        EdgeToEdge.enable(this);
        getOnBackPressedDispatcher().addCallback(this, new WebHistoryBack());
    }

    /**
     * Load the frontend only when the WebView can limit native plugin calls to
     * the bundle origin. Without a web message listener, Capacitor exposes its
     * bridge to all frames, including third-party embeds.
     */
    @Override
    protected void load() {
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            super.load();
            // Capacitor's cookie plugin always exposes a cookie setter to all
            // frames. Chatto does not use it, so remove it before the first
            // page commits.
            getBridge().getWebView().removeJavascriptInterface("CapacitorCookiesAndroidInterface");
            return;
        }
        TextView message = new TextView(this);
        message.setText(R.string.webview_update_required);
        message.setGravity(Gravity.CENTER);
        int padding = Math.round(24 * getResources().getDisplayMetrics().density);
        message.setPadding(padding, padding, padding, padding);
        setContentView(message);
        revealWebContent();
    }

    /**
     * System Back follows the page history, as in a browser: it closes modals
     * and returns to the previous screen. At the first page, it leaves the app.
     */
    private final class WebHistoryBack extends OnBackPressedCallback {

        WebHistoryBack() {
            super(true);
        }

        @Override
        public void handleOnBackPressed() {
            WebView webView = getBridge() == null ? null : getBridge().getWebView();
            if (webView != null && webView.canGoBack()) {
                webView.goBack();
                return;
            }
            setEnabled(false);
            getOnBackPressedDispatcher().onBackPressed();
            setEnabled(true);
        }
    }

    /** The static HTML includes the loading UI; server data is not needed here. */
    void revealWebContent() {
        launching = false;
    }
}
