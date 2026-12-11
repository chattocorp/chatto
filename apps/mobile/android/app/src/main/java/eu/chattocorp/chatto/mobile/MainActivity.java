package eu.chattocorp.chatto.mobile;

import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.webkit.WebView;
import androidx.activity.OnBackPressedCallback;
import androidx.core.splashscreen.SplashScreen;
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
        getOnBackPressedDispatcher().addCallback(this, new WebHistoryBack());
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
