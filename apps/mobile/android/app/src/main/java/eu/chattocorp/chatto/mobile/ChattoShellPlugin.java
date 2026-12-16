package eu.chattocorp.chatto.mobile;

import android.content.res.Configuration;
import android.graphics.Color;
import android.net.Uri;
import android.view.Window;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;
import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import com.getcapacitor.Plugin;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.util.Set;
import org.json.JSONArray;

/**
 * Keeps the native window in step with the bundled frontend: it releases the
 * launch screen after the first paint, it reserves the bottom safe-area inset
 * in the page, and it matches the window background and the system bar icons
 * to the page background, also after a theme change.
 *
 * This plugin has no JavaScript methods. The page reports its background
 * through an origin-restricted web message listener.
 */
@CapacitorPlugin(name = "ChattoShell")
public class ChattoShellPlugin extends Plugin {

    /** Only the bundled frontend can report its background. */
    private static final String BUNDLE_ORIGIN = "https://localhost";

    /** The last page background, or null before the first report. */
    private Integer pageBackground;

    // Resolve CSS colours (including OKLCH) to sRGB for the native window.
    private static final String SCRIPT = """
        (() => {
          if (window.top !== window) return;
          function report() {
            const canvas = document.createElement('canvas');
            canvas.width = canvas.height = 1;
            const context = canvas.getContext('2d');
            context.fillStyle = getComputedStyle(document.body).backgroundColor;
            context.fillRect(0, 0, 1, 1);
            chattoShell.postMessage(JSON.stringify(Array.from(context.getImageData(0, 0, 1, 1).data)));
          }
          function start() {
            // WebView 140 and later give the system bar insets to the page.
            // The shared layout owns the top inset. Reserve the other insets
            // here, so that the navigation bar does not cover the composer or
            // the drawers, also in landscape.
            const safeArea = document.createElement('style');
            safeArea.textContent = `
              :root { --mobile-sidebar-safe-bottom: env(safe-area-inset-bottom, 0px); }
              body {
                padding: 0 env(safe-area-inset-right, 0px) env(safe-area-inset-bottom, 0px)
                  env(safe-area-inset-left, 0px);
              }
            `;
            document.head.appendChild(safeArea);
            requestAnimationFrame(() => requestAnimationFrame(report));
            // A theme change animates the surface colour of the body. Report
            // the final colour when that transition ends.
            document.documentElement.addEventListener('transitionend', (event) => {
              if (event.target === document.documentElement && event.propertyName === '--color-surface') report();
            });
            new MutationObserver(report).observe(document.documentElement, {
              attributes: true, attributeFilter: ['data-theme', 'data-light-tone', 'data-dark-tone', 'style']
            });
          }
          if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
          else start();
        })();
        """;

    @Override
    public void load() {
        // Without these features, keep the theme colours and the timed
        // launch-screen fallback. MainActivity does not load the bridge
        // without web message listeners.
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) return;
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)) return;
        Set<String> origins = Set.of(BUNDLE_ORIGIN);
        WebViewCompat.addWebMessageListener(getBridge().getWebView(), "chattoShell", origins, this::onMessage);
        WebViewCompat.addDocumentStartJavaScript(getBridge().getWebView(), SCRIPT, origins);
    }

    private void onMessage(
        android.webkit.WebView view,
        WebMessageCompat message,
        Uri sourceOrigin,
        boolean isMainFrame,
        JavaScriptReplyProxy reply
    ) {
        if (!isMainFrame || !BUNDLE_ORIGIN.equals(sourceOrigin.toString())) return;
        Integer color = parseColor(message.getData());
        if (color != null) {
            pageBackground = color;
            applyBackground(color);
        }
        if (getActivity() instanceof MainActivity activity) activity.revealWebContent();
    }

    /**
     * Capacitor's SystemBars plugin applies the system theme to the bars after
     * a configuration change. Restore the page background afterwards, because
     * the page does not report again when its own theme stays the same.
     */
    @Override
    protected void handleOnConfigurationChanged(Configuration newConfig) {
        if (pageBackground == null) return;
        int color = pageBackground;
        getBridge().executeOnMainThread(() -> applyBackground(color));
    }

    /** Accept only four channel values from 0 to 255; ignore anything else. */
    private static Integer parseColor(String data) {
        try {
            JSONArray rgba = new JSONArray(data);
            if (rgba.length() != 4) return null;
            int[] channels = new int[4];
            for (int i = 0; i < 4; i++) {
                int value = rgba.getInt(i);
                if (value < 0 || value > 255) return null;
                channels[i] = value;
            }
            return Color.argb(channels[3], channels[0], channels[1], channels[2]);
        } catch (Exception e) {
            return null;
        }
    }

    /** Paint the area around the keyboard and choose readable system bar icons. */
    private void applyBackground(int color) {
        Window window = getActivity().getWindow();
        window.getDecorView().setBackgroundColor(color);
        boolean light = Color.luminance(color) > 0.5f;
        WindowInsetsControllerCompat bars = WindowCompat.getInsetsController(window, window.getDecorView());
        bars.setAppearanceLightStatusBars(light);
        bars.setAppearanceLightNavigationBars(light);
    }
}
