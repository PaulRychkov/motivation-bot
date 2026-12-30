package dev.rychkov.motivator

import android.Manifest
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.webkit.JavascriptInterface
import android.webkit.PermissionRequest
import android.webkit.RenderProcessGoneDetail
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.TextView
import android.widget.Toast
import android.window.OnBackInvokedDispatcher
import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.PermissionController
import dev.rychkov.collect.UsageReader

class MainActivity : Activity() {

    private lateinit var web: WebView
    private lateinit var notice: TextView
    private val main = Handler(Looper.getMainLooper())
    private val reload = Runnable { open() }
    private var broken = false
    private var cameraAsked: PermissionRequest? = null
    private var filesAsked: ValueCallback<Array<Uri>>? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            settings.textZoom = 100
            webViewClient = Page()
            webChromeClient = Chrome()
            addJavascriptInterface(JsHost(), "ChatHost")
        }
        notice = TextView(this).apply {
            setText(R.string.connecting)
            gravity = Gravity.CENTER
            textSize = 16f
        }
        val root = FrameLayout(this).apply { fitsSystemWindows = true }
        for (view in listOf(web, notice)) {
            root.addView(view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        }
        setContentView(root)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            onBackInvokedDispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT) { back() }
        }
        showPage(false)
        open()
    }

    override fun onStart() {
        super.onStart()
        ChatAlerts.opened(this)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.getBooleanExtra(ChatAlerts.LATEST, false)) {
            web.evaluateJavascript("window.dispatchEvent(new Event('app-latest'))", null)
        }
    }

    override fun onResume() {
        super.onResume()
        web.onResume()
        ChatReceiver.arm(applicationContext)
        FocusCollector.ensure(applicationContext)
        PhoneCollector.collect(this, false) { tellPage() }
        PhoneJob.schedule(applicationContext)
        if (broken) open()
    }

    override fun onPause() {
        main.removeCallbacks(reload)
        rememberSeen()
        web.onPause()
        super.onPause()
    }

    override fun onStop() {
        ChatAlerts.closed()
        ChatReceiver.arm(applicationContext)
        super.onStop()
    }

    override fun onDestroy() {
        main.removeCallbacks(reload)
        web.destroy()
        super.onDestroy()
    }

    @Deprecated("Android до 13 сообщает о кнопке «Назад» только так")
    override fun onBackPressed() = back()

    private fun back() {
        web.evaluateJavascript("window.dispatchEvent(new Event('app-back', { cancelable: true }))") { unhandled ->
            if (unhandled != "false") moveTaskToBack(true)
        }
    }

    private fun open() {
        main.removeCallbacks(reload)
        broken = false
        web.loadUrl(BuildConfig.CHAT_URL)
    }

    private fun rememberSeen() {
        if (broken || web.visibility != View.VISIBLE) return
        val app = applicationContext
        web.evaluateJavascript(NEWEST_ON_PAGE) { newest ->
            newest.toDoubleOrNull()?.let { ChatAlerts.seen(app, it.toLong()) }
        }
    }

    private fun showPage(shown: Boolean) {
        web.visibility = if (shown) View.VISIBLE else View.INVISIBLE
        notice.visibility = if (shown) View.GONE else View.VISIBLE
    }

    private fun fail() {
        broken = true
        notice.setText(R.string.no_connection)
        showPage(false)
        main.removeCallbacks(reload)
        main.postDelayed(reload, RETRY_MS)
    }

    private fun own(url: Uri): Boolean {
        val home = Uri.parse(BuildConfig.CHAT_URL)
        return url.scheme == home.scheme && url.authority == home.authority
    }

    private fun openOutside(url: Uri) {
        if (url.scheme != "http" && url.scheme != "https") return
        try {
            startActivity(Intent(Intent.ACTION_VIEW, url))
        } catch (_: ActivityNotFoundException) {
        }
    }

    private fun tellPage() {
        main.post {
            if (!isDestroyed) web.evaluateJavascript("window.dispatchEvent(new Event('phone-state'))", null)
        }
    }

    private fun askPhoneAccess() {
        val granted = PhoneCollector.granted(this)
        val needsHealth = PhoneCollector.healthAvailable(this) && !granted.containsAll(PhoneCollector.needed(this))
        val needsUsage = !UsageReader.hasAccess(this)
        val needsBand = BandFetch.wanted(this) && !BandFetch.allowed(this)
        when {
            !ChatAlerts.allowed(this) -> askNotices()
            !ChatAlerts.unrestricted(this) -> askBackground()
            needsHealth && (!needsUsage || granted.none { it in PhoneCollector.healthNeeded }) ->
                askHealth(PhoneCollector.wanted(this) - granted)
            needsUsage -> openUsageAccess()
            needsBand -> openOverlayAccess()
        }
    }

    private fun askNotices() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), ASK_NOTICES)
        } else {
            openNoticeSettings()
        }
    }

    private fun noticesAnswered() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !ChatAlerts.allowed(this) &&
            !shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS)
        ) {
            openNoticeSettings()
        }
        tellPage()
    }

    private fun openNoticeSettings() =
        openFirst(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))

    private fun askBackground() = openFirst(
        Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")),
        Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS),
    )

    private fun openOverlayAccess() {
        Toast.makeText(this, R.string.band_overlay, Toast.LENGTH_LONG).show()
        val list = Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION)
        openFirst(Intent(list).setData(Uri.parse("package:$packageName")), list)
    }

    private fun askHealth(missing: Set<String>) {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                requestPermissions(missing.toTypedArray(), ASK_HEALTH)
            } else {
                startActivityForResult(PermissionController.createRequestPermissionResultContract().createIntent(this, missing), ASK_HEALTH)
            }
        } catch (_: ActivityNotFoundException) {
            openHealthSettings()
        }
    }

    private fun healthAnswered() {
        if (!PhoneCollector.granted(this).containsAll(PhoneCollector.needed(this))) openHealthSettings()
        PhoneCollector.collect(this, true) { tellPage() }
    }

    private fun openHealthSettings() {
        val home = Intent(HealthConnectClient.ACTION_HEALTH_CONNECT_SETTINGS)
        val own = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            Intent("android.health.connect.action.MANAGE_HEALTH_PERMISSIONS").putExtra(Intent.EXTRA_PACKAGE_NAME, packageName)
        } else {
            home
        }
        openFirst(own, home)
    }

    private fun openUsageAccess() {
        val list = Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS)
        openFirst(Intent(list).setData(Uri.parse("package:$packageName")), list)
    }

    private fun openFirst(vararg intents: Intent) {
        for (intent in intents) {
            if (runCatching { startActivity(intent) }.isSuccess) return
        }
    }

    private inner class Page : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            if (own(request.url)) return false
            openOutside(request.url)
            return true
        }

        override fun onPageFinished(view: WebView, url: String) {
            if (!broken) showPage(true)
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (request.isForMainFrame) fail()
        }

        override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, response: WebResourceResponse) {
            if (request.isForMainFrame) fail()
        }

        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            recreate()
            return true
        }
    }

    private inner class Chrome : WebChromeClient() {
        override fun onPermissionRequest(request: PermissionRequest) {
            if (!own(request.origin) || PermissionRequest.RESOURCE_VIDEO_CAPTURE !in request.resources) {
                request.deny()
                return
            }
            if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
                allow(request)
                return
            }
            cameraAsked = request
            requestPermissions(arrayOf(Manifest.permission.CAMERA), ASK_CAMERA)
        }

        override fun onShowFileChooser(view: WebView, callback: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
            filesAsked?.onReceiveValue(null)
            filesAsked = callback
            val pick = Intent(Intent.ACTION_GET_CONTENT)
                .addCategory(Intent.CATEGORY_OPENABLE)
                .setType("image/*")
                .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params.mode == FileChooserParams.MODE_OPEN_MULTIPLE)
            return try {
                startActivityForResult(pick, ASK_FILES)
                true
            } catch (_: ActivityNotFoundException) {
                filesAsked = null
                false
            }
        }
    }

    private fun allow(request: PermissionRequest) = request.grant(arrayOf(PermissionRequest.RESOURCE_VIDEO_CAPTURE))

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        if (requestCode == ASK_HEALTH) healthAnswered()
        if (requestCode == ASK_NOTICES) noticesAnswered()
        if (requestCode != ASK_CAMERA) return
        val request = cameraAsked ?: return
        cameraAsked = null
        if (grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) allow(request) else request.deny()
    }

    @Deprecated("Activity без androidx другого способа не даёт")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == ASK_HEALTH) healthAnswered()
        if (requestCode != ASK_FILES) return
        filesAsked?.onReceiveValue(picked(resultCode, data) ?: WebChromeClient.FileChooserParams.parseResult(resultCode, data))
        filesAsked = null
    }

    private fun picked(resultCode: Int, data: Intent?): Array<Uri>? {
        val clip = data?.clipData ?: return null
        if (resultCode != RESULT_OK) return null
        return Array(clip.itemCount) { clip.getItemAt(it).uri }
    }

    inner class JsHost {
        @JavascriptInterface
        fun token(): String = BuildConfig.CHAT_TOKEN

        @JavascriptInterface
        fun openLink(url: String) = runOnUiThread { openOutside(Uri.parse(url)) }

        @JavascriptInterface
        fun phoneState(): String = PhoneCollector.state(applicationContext)

        @JavascriptInterface
        fun phoneAllow() = runOnUiThread { askPhoneAccess() }
    }

    private companion object {
        const val RETRY_MS = 3_000L
        const val ASK_CAMERA = 1
        const val ASK_FILES = 2
        const val ASK_HEALTH = 3
        const val ASK_NOTICES = 4
        const val NEWEST_ON_PAGE =
            "(()=>{try{return Math.max(0,...JSON.parse(localStorage.getItem('chat_dialog')||'[]').map(m=>Date.parse(m.created_at)))}catch(e){return 0}})()"
    }
}
