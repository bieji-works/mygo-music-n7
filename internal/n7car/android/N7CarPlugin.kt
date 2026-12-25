package dev.mygo

import android.app.Dialog
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.PackageInstaller
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Binder
import android.os.Handler
import android.os.IBinder
import android.os.IInterface
import android.os.Looper
import android.os.Build
import android.os.Parcel
import android.provider.Settings
import android.util.Base64
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.Button
import android.widget.TextView
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.util.TypedValue
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream

class N7CarPlugin : MyGoPlugin {
    companion object {
        var live: N7CarPlugin? = null
        val pendingVoice = ArrayList<Pair<String, String>>()
        val voiceBroadcastMethods = mapOf(
            "com.byd.action.AUTOVOICE_PLAY_RANDOM" to "playRandom",
            "com.byd.action.AUTOVOICE_RECOMMEND" to "playRecommend",
            "com.byd.action.AUTOVOICE_PLAY_LATELY" to "playLately",
            "com.byd.action.AUTOVOICE_PLAY_FAVORITE" to "playFavorite",
            "com.byd.action.AUTOVOICE_PLAY_SONG_SHEET" to "playPlaylist",
            "com.byd.action.AUTOVOICE_SEARCH_PLUS" to "searchMusic",
            "com.byd.action.AUTOVOICE_PLAY_MODE" to "setPlayPattern"
        )
        private const val AIDL_DESC = "com.bydsdk.autovoice.IBydMediaAIDL"
        private const val LISTENER_DESC = "com.bydsdk.autovoice.IBydMediaListener"
        private const val CALLBACK_DESC = "com.bydsdk.autovoice.IBydMediaCallback"
    }
    private var media: MediaSession? = null
    private var autoVoiceCallback: IBinder? = null
    private var autoVoiceBound = false
    private val mainHandler = Handler(Looper.getMainLooper())
    private val autoVoiceListener = object : Binder() {
        init {
            val binderRef = this
            attachInterface(object : IInterface {
                override fun asBinder(): IBinder = binderRef
            }, LISTENER_DESC)
        }
        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean {
            return when (code) {
                INTERFACE_TRANSACTION -> {
                    reply?.writeString(LISTENER_DESC)
                    true
                }
                1 -> {
                    data.enforceInterface(LISTENER_DESC)
                    autoVoiceCallback = data.readStrongBinder()
                    reply?.writeNoException()
                    true
                }
                2 -> {
                    data.enforceInterface(LISTENER_DESC)
                    val method = data.readString().orEmpty()
                    val json = data.readString().orEmpty()
                    dispatchAutoVoice(method, json, acknowledge = false)
                    reply?.writeNoException()
                    true
                }
                3 -> {
                    data.enforceInterface(LISTENER_DESC)
                    val method = data.readString().orEmpty()
                    val json = data.readString().orEmpty()
                    dispatchAutoVoice(method, json, acknowledge = true)
                    reply?.writeNoException()
                    true
                }
                4 -> {
                    data.enforceInterface(LISTENER_DESC)
                    data.readString()
                    data.readString()
                    reply?.writeNoException()
                    true
                }
                else -> super.onTransact(code, data, reply, flags)
            }
        }
    }
    private val autoVoiceConn = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, service: IBinder?) {
            val binder = service ?: return
            runCatching {
                val data = Parcel.obtain()
                val reply = Parcel.obtain()
                try {
                    data.writeInterfaceToken(AIDL_DESC)
                    data.writeString(PluginHost.context.packageName)
                    data.writeIntArray(intArrayOf(1001))
                    data.writeStrongBinder(autoVoiceListener)
                    binder.transact(1, data, reply, 0)
                    reply.readException()
                } finally {
                    reply.recycle()
                    data.recycle()
                }
            }
        }
        override fun onServiceDisconnected(name: ComponentName?) {
            autoVoiceBound = false
            mainHandler.postDelayed({ bindAutoVoice() }, 2000)
        }
    }
    private fun bindAutoVoice() {
        if (autoVoiceBound) return
        runCatching {
            val intent = Intent("com.byd.action.AUTOVOICE_MEDIA_REGISTER").setPackage("com.byd.autovoice")
            autoVoiceBound = PluginHost.context.bindService(intent, autoVoiceConn, Context.BIND_AUTO_CREATE)
        }
    }
    private fun replyAutoVoice(resultJson: String) {
        val cb = autoVoiceCallback ?: return
        runCatching {
            val data = Parcel.obtain()
            val reply = Parcel.obtain()
            try {
                data.writeInterfaceToken(CALLBACK_DESC)
                data.writeString(PluginHost.context.packageName)
                data.writeString(resultJson)
                cb.transact(1, data, reply, 0)
                reply.readException()
            } finally {
                reply.recycle()
                data.recycle()
            }
        }
    }
    private fun dispatchAutoVoice(method: String, json: String, acknowledge: Boolean) {
        mainHandler.post {
            when (method.lowercase()) {
                "pause", "stop" -> {
                    pausedByTransientFocus = false
                    command("pause")
                }
                "next", "playnext" -> command("next")
                "previous", "prev", "pre", "playprev", "playprevious" -> command("previous")
                else -> PluginHost.emit("n7car", "voice", mapOf("method" to method, "json" to json))
            }
            if (acknowledge) replyAutoVoice("""{"code":0,"message":"ok"}""")
        }
    }
    private val bornAt = android.os.SystemClock.uptimeMillis()
    fun voiceFromBroadcast(method: String, json: String) {
        // The Go side needs a moment after a cold start before it can handle voice commands.
        val wait = (bornAt + 3500 - android.os.SystemClock.uptimeMillis()).coerceAtLeast(0)
        mainHandler.postDelayed({ dispatchAutoVoice(method, json, acknowledge = false) }, wait)
    }
    init {
        live = this
        mainHandler.post { bindAutoVoice() }
        synchronized(pendingVoice) {
            val items = pendingVoice.toList()
            pendingVoice.clear()
            for ((m, j) in items) voiceFromBroadcast(m, j)
        }
    }
    private val audioManager by lazy { PluginHost.context.getSystemService(Context.AUDIO_SERVICE) as AudioManager }
    private var hasFocus = false
    private var focusRequested = false
    private var pausedByTransientFocus = false
    private var ducked = false
    private var lastPlaying = false
    private var lastKeyCode = 0
    private var lastKeyAt = 0L
    private var lastMetaKey = ""
    private var lastArt = ""
    private var lastArtBitmap: Bitmap? = null
    private val focusRequest by lazy {
        AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
            .setWillPauseWhenDucked(false)
            .setOnAudioFocusChangeListener({ change ->
                when (change) {
                    AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK -> {
                        ducked = true
                        command("duck")
                    }
                    AudioManager.AUDIOFOCUS_LOSS_TRANSIENT -> {
                        pausedByTransientFocus = lastPlaying
                        if (ducked) {
                            ducked = false
                            command("unduck")
                        }
                        command("pause")
                    }
                    AudioManager.AUDIOFOCUS_GAIN -> {
                        hasFocus = true
                        if (ducked) {
                            ducked = false
                            command("unduck")
                        }
                        if (pausedByTransientFocus) {
                            pausedByTransientFocus = false
                            command("play")
                        }
                    }
                    AudioManager.AUDIOFOCUS_LOSS -> {
                        pausedByTransientFocus = false
                        if (ducked) {
                            ducked = false
                            command("unduck")
                        }
                        releaseFocus()
                        command("pause")
                    }
                }
            }, Handler(Looper.getMainLooper()))
            .build()
    }
    private fun releaseFocus() {
        if (focusRequested) audioManager.abandonAudioFocusRequest(focusRequest)
        focusRequested = false
        hasFocus = false
    }
    private fun command(name: String, position: Long = 0) {
        PluginHost.emit("n7car", "command", mapOf("name" to name, "position" to position))
    }
    private fun session(): MediaSession {
        media?.let { return it }
        val s = MediaSession(PluginHost.context, "MyGo Music")
        live = this
        val receiver = ComponentName(PluginHost.context, N7MediaButtonReceiver::class.java)
        if (Build.VERSION.SDK_INT >= 31) {
            s.setMediaButtonBroadcastReceiver(receiver)
        } else {
            val intent = Intent(Intent.ACTION_MEDIA_BUTTON).setComponent(receiver)
            s.setMediaButtonReceiver(PendingIntent.getBroadcast(PluginHost.context, 0, intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
        }
        s.setCallback(object : MediaSession.Callback() {
            override fun onPlay() { pausedByTransientFocus = false; command("play") }
            override fun onPause() { pausedByTransientFocus = false; command("pause") }
            override fun onSkipToNext() = command("next")
            override fun onSkipToPrevious() = command("previous")
            override fun onFastForward() = command("seek_rel", 10000L)
            override fun onRewind() = command("seek_rel", -10000L)
            override fun onSeekTo(pos: Long) = command("seek", pos)
            override fun onStop() { pausedByTransientFocus = false; command("pause") }
        })
        s.setFlags(MediaSession.FLAG_HANDLES_MEDIA_BUTTONS or MediaSession.FLAG_HANDLES_TRANSPORT_CONTROLS)
        media = s
        return s
    }
    fun mediaButton(event: KeyEvent) {
        if (event.action != KeyEvent.ACTION_DOWN || event.repeatCount != 0) return
        val code = event.keyCode
        val now = android.os.SystemClock.uptimeMillis()
        when (code) {
            KeyEvent.KEYCODE_MEDIA_NEXT,
            KeyEvent.KEYCODE_MEDIA_PREVIOUS,
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE,
            KeyEvent.KEYCODE_HEADSETHOOK -> {
                if (code == lastKeyCode && now - lastKeyAt < 180L) return
                lastKeyCode = code
                lastKeyAt = now
            }
        }
        when (code) {
            KeyEvent.KEYCODE_MEDIA_NEXT -> command("next")
            KeyEvent.KEYCODE_MEDIA_PREVIOUS -> command("previous")
            KeyEvent.KEYCODE_MEDIA_PLAY -> { pausedByTransientFocus = false; command("play") }
            KeyEvent.KEYCODE_MEDIA_PAUSE, KeyEvent.KEYCODE_MEDIA_STOP -> { pausedByTransientFocus = false; command("pause") }
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_HEADSETHOOK -> { pausedByTransientFocus = false; command("toggle") }
            KeyEvent.KEYCODE_MEDIA_FAST_FORWARD -> command("seek_rel", 10000L)
            KeyEvent.KEYCODE_MEDIA_REWIND -> command("seek_rel", -10000L)
        }
    }
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "media" -> {
                val s = session()
                if (!args.optBoolean("showing")) {
                    pausedByTransientFocus = false
                    ducked = false
                    lastPlaying = false
                    lastMetaKey = ""
                    lastArt = ""
                    lastArtBitmap = null
                    releaseFocus()
                    s.isActive = false
                    reply.success(null)
                    return
                }
                val title = args.optString("title")
                val artist = args.optString("artist")
                val album = args.optString("album")
                val duration = args.optLong("duration")
                val art = args.optString("artwork")
                val metaKey = "$title\u0000$artist\u0000$album\u0000$duration\u0000${art.length}\u0000${art.hashCode()}"
                if (art != lastArt) {
                    lastArt = art
                    lastArtBitmap = if (art.isNotEmpty()) {
                        runCatching { val b = Base64.decode(art, Base64.DEFAULT); BitmapFactory.decodeByteArray(b, 0, b.size) }.getOrNull()
                    } else {
                        null
                    }
                }
                if (metaKey != lastMetaKey) {
                    lastMetaKey = metaKey
                    val m = MediaMetadata.Builder()
                        .putString(MediaMetadata.METADATA_KEY_TITLE, title)
                        .putString(MediaMetadata.METADATA_KEY_ARTIST, artist)
                        .putString(MediaMetadata.METADATA_KEY_ALBUM, album)
                        .putLong(MediaMetadata.METADATA_KEY_DURATION, duration)
                    lastArtBitmap?.let { m.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, it) }
                    s.setMetadata(m.build())
                }
                val playing = args.optBoolean("playing")
                lastPlaying = playing
                // Keep already-granted focus when the user pauses: some car
                // systems route steering-wheel keys only to its focus owner.
                // A focus loss or an empty session still releases it above.
                if (playing && !hasFocus) {
                    hasFocus = audioManager.requestAudioFocus(focusRequest) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED
                    focusRequested = hasFocus
                    if (!hasFocus) command("pause")
                }
                val actions = PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_STOP or PlaybackState.ACTION_SKIP_TO_NEXT or PlaybackState.ACTION_SKIP_TO_PREVIOUS or PlaybackState.ACTION_SEEK_TO or PlaybackState.ACTION_FAST_FORWARD or PlaybackState.ACTION_REWIND
                s.setPlaybackState(PlaybackState.Builder().setActions(actions).setState(if (playing) PlaybackState.STATE_PLAYING else PlaybackState.STATE_PAUSED, args.optLong("position"), if (playing) 1f else 0f).build())
                s.isActive = true
                reply.success(null)
            }
            "signin" -> signIn(args, reply)
            "splash" -> showWebSplash(args, reply)
            "proxy" -> systemProxy(reply)
            "installApk" -> installApk(args, reply)
            else -> reply.failure(PluginFailure("UnknownMethod", method))
        }
    }

    private fun systemProxy(reply: PluginReply) {
        var host = ""
        var port = 0
        var exclude: List<String> = emptyList()
        runCatching {
            val cm = PluginHost.context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            val p = cm?.defaultProxy
            if (p != null && !p.host.isNullOrBlank() && p.port > 0) {
                host = p.host.trim()
                port = p.port
                exclude = p.exclusionList?.toList() ?: emptyList()
            }
        }
        if (host.isEmpty() || port <= 0) {
            val propHost = (System.getProperty("https.proxyHost") ?: System.getProperty("http.proxyHost"))?.trim().orEmpty()
            val propPort = (System.getProperty("https.proxyPort") ?: System.getProperty("http.proxyPort"))?.trim()?.toIntOrNull() ?: 0
            if (propHost.isNotEmpty() && propPort > 0) {
                host = propHost
                port = propPort
                val nonProxy = System.getProperty("http.nonProxyHosts")?.trim().orEmpty()
                if (nonProxy.isNotEmpty()) {
                    exclude = nonProxy.split('|', ',').map { it.trim() }.filter { it.isNotEmpty() }
                }
            }
        }
        reply.success(mapOf("host" to host, "port" to port, "exclude" to exclude))
    }

    private fun signIn(args: JSONObject, reply: PluginReply) {
        val activity = PluginHost.activity ?: run { reply.failure(PluginFailure("Unavailable", "没有可显示登录页的窗口")); return }
        val url = args.optString("url")
        val cookiesOf = args.optString("cookiesOf")
        if (!url.startsWith("https://") || !cookiesOf.startsWith("https://")) { reply.failure(PluginFailure("InvalidURL", "登录地址无效")); return }
        val required = args.optJSONArray("until") ?: org.json.JSONArray()
        if (required.length() == 0) { reply.failure(PluginFailure("InvalidCookies", "登录条件无效")); return }
        val dialog = Dialog(activity, android.R.style.Theme_Material_Light_NoActionBar_Fullscreen)
        val layout = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
        val close = Button(activity).apply { text = "关闭登录" }
        val web = WebView(activity)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        val ua = args.optString("userAgent")
        if (ua.isNotEmpty()) web.settings.userAgentString = ua
        web.webViewClient = WebViewClient()
        web.webChromeClient = WebChromeClient()
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        layout.addView(close)
        layout.addView(web, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        dialog.setContentView(layout)
        val handler = Handler(Looper.getMainLooper())
        var done = false
        fun finish(cookie: String?) {
            if (done) return
            done = true
            handler.removeCallbacksAndMessages(null)
            web.stopLoading()
            dialog.dismiss()
            web.destroy()
            if (cookie == null) reply.failure(PluginFailure("Cancelled", "登录已关闭")) else reply.success(mapOf("cookie" to cookie))
        }
        close.setOnClickListener { finish(null) }
        dialog.setOnCancelListener { finish(null) }
        dialog.show()
        val deadline = System.currentTimeMillis() + 5 * 60 * 1000L
        val poll = object : Runnable {
            override fun run() {
                if (done) return
                val cookie = CookieManager.getInstance().getCookie(cookiesOf) ?: ""
                val keys = cookie.split(';').map { it.trim().substringBefore('=') }.toSet()
                if ((0 until required.length()).all { keys.contains(required.optString(it)) }) { finish(cookie); return }
                if (System.currentTimeMillis() >= deadline) { finish(null); return }
                handler.postDelayed(this, 500)
            }
        }
        web.loadUrl(url)
        handler.postDelayed(poll, 500)
    }

    private fun showWebSplash(args: JSONObject, reply: PluginReply) {
        val activity = PluginHost.activity ?: run {
            reply.success(mapOf("shown" to false, "reason" to "no_activity"))
            return
        }
        val url = args.optString("url").trim()
        if (!url.startsWith("https://") && !url.startsWith("http://")) {
            reply.success(mapOf("shown" to false, "reason" to "invalid_url"))
            return
        }
        val durationMs = args.optLong("durationMs", 8000L).coerceIn(2500L, 20000L)
        val loadTimeoutMs = args.optLong("loadTimeoutMs", 6000L).coerceIn(2000L, 12000L)
        val dm = activity.resources.displayMetrics
        fun dp(v: Int): Int = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v.toFloat(), dm).toInt()

        val dialog = Dialog(activity, android.R.style.Theme_Black_NoTitleBar_Fullscreen)
        val root = FrameLayout(activity).apply {
            setBackgroundColor(Color.parseColor("#050308"))
        }

        val web = WebView(activity).apply {
            setBackgroundColor(Color.parseColor("#050308"))
            setLayerType(View.LAYER_TYPE_HARDWARE, null)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.databaseEnabled = true
            settings.cacheMode = WebSettings.LOAD_DEFAULT
            settings.mediaPlaybackRequiresUserGesture = false
            settings.loadWithOverviewMode = true
            settings.useWideViewPort = true
        }

        val loadingLabel = TextView(activity).apply {
            text = "正在点亮星河圣诞树…"
            setTextColor(Color.parseColor("#e8c57a"))
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            gravity = Gravity.CENTER
            alpha = 0.85f
        }

        val skipBg = GradientDrawable().apply {
            setColor(Color.argb(128, 12, 16, 22))
            cornerRadius = dp(999).toFloat()
            setStroke(dp(1), Color.argb(110, 232, 197, 122))
        }
        val skipBtn = Button(activity).apply {
            text = "跳过"
            setTextColor(Color.parseColor("#f7f4ec"))
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 14f)
            isAllCaps = false
            background = skipBg
            setPadding(dp(18), dp(8), dp(18), dp(8))
            minWidth = 0
            minHeight = 0
        }

        root.addView(web, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        root.addView(loadingLabel, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER))
        root.addView(skipBtn, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP or Gravity.END).apply {
            topMargin = dp(24)
            rightMargin = dp(28)
        })
        dialog.setContentView(root)
        dialog.setCancelable(true)

        val handler = Handler(Looper.getMainLooper())
        var done = false
        var pageReady = false
        var countdownStarted = false

        fun finish(shown: Boolean, skipped: Boolean, reason: String = "") {
            if (done) return
            done = true
            handler.removeCallbacksAndMessages(null)
            runCatching {
                web.stopLoading()
                web.loadUrl("about:blank")
                dialog.dismiss()
                web.destroy()
            }
            val res = mutableMapOf<String, Any>("shown" to shown, "skipped" to skipped)
            if (reason.isNotEmpty()) res["reason"] = reason
            reply.success(res)
        }

        val hideChromeJs = """
            (function() {
              if (!document.getElementById('mygo-splash-style')) {
                var st = document.createElement('style');
                st.id = 'mygo-splash-style';
                st.textContent = '.toolbar, .toolbar-restore, .sound-toggle, .landscape-toggle, .status, #make-own-tree, .hint { display: none !important; opacity: 0 !important; pointer-events: none !important; }';
                (document.head || document.documentElement).appendChild(st);
              }
              if (!window.__mygoSplashAudioTried) {
                window.__mygoSplashAudioTried = true;
                var tryPlay = function() {
                  var b = document.getElementById('btn-sound');
                  if (b && b.classList.contains('pending')) b.click();
                  document.querySelectorAll('audio').forEach(function(a) {
                    a.muted = false;
                    var p = a.play();
                    if (p && p.catch) p.catch(function(){});
                  });
                };
                tryPlay();
                setTimeout(tryPlay, 400);
                setTimeout(tryPlay, 1200);
              }
            })();
        """.trimIndent()

        fun startCountdown() {
            if (countdownStarted || done) return
            countdownStarted = true
            loadingLabel.visibility = View.GONE
            val endAt = android.os.SystemClock.uptimeMillis() + durationMs
            val tick = object : Runnable {
                override fun run() {
                    if (done) return
                    val leftMs = endAt - android.os.SystemClock.uptimeMillis()
                    if (leftMs <= 0L) {
                        finish(shown = true, skipped = false)
                        return
                    }
                    val secs = ((leftMs + 999L) / 1000L).toInt()
                    skipBtn.text = "跳过  ${secs}s"
                    handler.postDelayed(this, 250L)
                }
            }
            handler.post(tick)
        }

        web.webChromeClient = WebChromeClient()
        web.webViewClient = object : WebViewClient() {
            override fun onPageCommitVisible(view: WebView?, commitUrl: String?) {
                view?.evaluateJavascript(hideChromeJs, null)
            }
            override fun onPageFinished(view: WebView?, finishedUrl: String?) {
                if (done || finishedUrl == "about:blank") return
                pageReady = true
                view?.evaluateJavascript(hideChromeJs, null)
                startCountdown()
            }
            override fun onReceivedError(view: WebView?, request: WebResourceRequest?, error: WebResourceError?) {
                if (request?.isForMainFrame == true && !pageReady) {
                    finish(shown = false, skipped = false, reason = "error")
                }
            }
        }

        skipBtn.setOnClickListener { finish(shown = true, skipped = true) }
        dialog.setOnCancelListener { finish(shown = true, skipped = true) }

        dialog.show()
        // Keep fullscreen immersive on car head unit if available.
        runCatching {
            @Suppress("DEPRECATION")
            dialog.window?.decorView?.systemUiVisibility = (
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                    or View.SYSTEM_UI_FLAG_FULLSCREEN
                    or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                    or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                    or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
            )
        }

        handler.postDelayed({
            if (!pageReady && !done) {
                finish(shown = false, skipped = false, reason = "timeout")
            }
        }, loadTimeoutMs)

        web.loadUrl(url)
    }

    private fun installApk(args: JSONObject, reply: PluginReply) {
        val path = args.optString("path").trim()
        val file = File(path)
        if (path.isEmpty() || !file.isFile || file.length() <= 0L) {
            reply.failure(PluginFailure("InvalidAPK", "APK file not found"))
            return
        }
        val ctx = PluginHost.context
        val pm = ctx.packageManager
        if (Build.VERSION.SDK_INT >= 26 && !pm.canRequestPackageInstalls()) {
            val intent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx.packageName))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            ctx.startActivity(intent)
            reply.success(mapOf("needsPermission" to true))
            return
        }
        val pi = pm.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        val sessionId = pi.createSession(params)
        val session = pi.openSession(sessionId)
        try {
            session.openWrite("update.apk", 0, file.length()).use { out ->
                FileInputStream(file).use { input ->
                    input.copyTo(out)
                }
                session.fsync(out)
            }
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            val statusIntent = Intent(ctx, N7InstallReceiver::class.java)
            val piSender = PendingIntent.getBroadcast(ctx, sessionId, statusIntent, flags)
            session.commit(piSender.intentSender)
            reply.success(mapOf("started" to true))
        } catch (t: Throwable) {
            runCatching { session.abandon() }
            reply.failure(PluginFailure("InstallFailed", t.message ?: "Failed to install APK"))
        }
    }
}

class N7InstallReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
                confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                runCatching { context.startActivity(confirm) }
            }
            PackageInstaller.STATUS_SUCCESS -> Unit
            else -> {
                val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty()
                PluginHost.emit("n7car", "install", mapOf("status" to status, "message" to msg))
            }
        }
    }
}

class N7MediaButtonReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MEDIA_BUTTON) return
        @Suppress("DEPRECATION")
        val event = intent.getParcelableExtra<KeyEvent>(Intent.EXTRA_KEY_EVENT) ?: return
        N7CarPlugin.live?.mediaButton(event)
    }
}

class N7VoiceReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val method = N7CarPlugin.voiceBroadcastMethods[intent.action] ?: return
        val obj = JSONObject()
        intent.extras?.let { b -> for (k in b.keySet()) runCatching { obj.put(k, b.get(k)?.toString()) } }
        android.util.Log.d("MyGoAutoVoice", "broadcast ${intent.action} extras=$obj")
        val plugin = N7CarPlugin.live
        if (plugin != null) plugin.voiceFromBroadcast(method, obj.toString())
        else synchronized(N7CarPlugin.pendingVoice) { N7CarPlugin.pendingVoice.add(method to obj.toString()) }
    }
}
