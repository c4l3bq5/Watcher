package com.tercia.watchermdm.launcher

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.graphics.Color
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import com.tercia.watchermdm.MainActivity
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.sync.MdmSyncEngine
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Optional corporate HOME launcher prototype inspired by c4l3bq5/AgsBar.
 * Kept fully decoupled from MainActivity so it can be toggled safely via PolicyEngine.
 */
class LauncherActivity : ComponentActivity() {

    private lateinit var dataSource: LauncherDataSource
    private lateinit var connectivityManager: ConnectivityManager
    private lateinit var localState: LocalStateStore

    private var uiState by mutableStateOf(LauncherUiState())
    private var isDarkMode by mutableStateOf(true)
    private var receiversRegistered = false

    private val systemReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                Intent.ACTION_BATTERY_CHANGED -> {
                    val battery = dataSource.readBatteryState(intent)
                    uiState = uiState.copy(system = uiState.system.copy(battery = battery))
                }
                Intent.ACTION_TIME_TICK,
                Intent.ACTION_TIME_CHANGED,
                Intent.ACTION_TIMEZONE_CHANGED -> {
                    val (timeText, greeting, dateText) = dataSource.readClockSnapshot()
                    uiState = uiState.copy(
                        system = uiState.system.copy(
                            timeText = timeText,
                            greetingText = greeting,
                            dateText = dateText
                        )
                    )
                }
            }
        }
    }

    private val packageReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            reloadAppsAndLinks()
        }
    }

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = updateNetwork()
        override fun onLost(network: Network) = updateNetwork()
        override fun onCapabilitiesChanged(
            network: Network,
            networkCapabilities: android.net.NetworkCapabilities
        ) = updateNetwork()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT)
        )

        localState = LocalStateStore(this)
        isDarkMode = localState.launcherDarkMode

        dataSource = LauncherDataSource(this)
        connectivityManager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager

        applySystemBarAppearance()
        hideStatusBar()

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            window.attributes = window.attributes.apply {
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
            }
        }

        setContent {
            // A HOME launcher should never exit on Back
            BackHandler(enabled = true) { }

            LauncherScreen(
                uiState = uiState,
                onOpenApp = { pkg -> dataSource.launchApp(pkg) },
                onOpenLink = { link -> CorporateLinksManager.openLink(this, link.url) },
                onOpenSupportActivity = ::openMainActivity,
                onRefresh = ::syncNowAndRefresh,
                isDarkMode = isDarkMode,
                onToggleDarkMode = ::applyDarkMode
            )
        }
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) {
            // System may restore the status bar on window changes; hide it again.
            hideStatusBar()
            applySystemBarAppearance()
        }
    }

    private fun applyDarkMode(dark: Boolean) {
        isDarkMode = dark
        localState.launcherDarkMode = dark
        applySystemBarAppearance()
    }

    /** Visual-only status bar hiding (never DevicePolicyManager.setStatusBarDisabled). */
    private fun hideStatusBar() {
        WindowInsetsControllerCompat(window, window.decorView).apply {
            systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            hide(WindowInsetsCompat.Type.statusBars())
        }
    }

    private fun applySystemBarAppearance() {
        WindowInsetsControllerCompat(window, window.decorView).apply {
            isAppearanceLightStatusBars = !isDarkMode
            isAppearanceLightNavigationBars = !isDarkMode
        }
    }

    override fun onStart() {
        super.onStart()
        LocalStateStore(this).launcherWasForeground = true
    }

    override fun onResume() {
        super.onResume()
        refreshAll()
    }

    override fun onStop() {
        LocalStateStore(this).launcherWasForeground = false
        super.onStop()
    }

    override fun onDestroy() {
        dataSource.clearIconCache()
        super.onDestroy()
    }

    private fun openMainActivity() {
        val intent = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
        startActivity(intent)
    }

    private fun updateNetwork() {
        val net = dataSource.readNetworkState()
        runOnUiThread {
            uiState = uiState.copy(system = uiState.system.copy(network = net))
        }
    }

    private fun syncNowAndRefresh() {
        lifecycleScope.launch {
            withContext(Dispatchers.IO) {
                MdmSyncEngine(this@LauncherActivity).runCheckin()
            }
            refreshAll()
        }
    }

    private fun refreshAll() {
        uiState = uiState.copy(
            system = dataSource.readSystemState(),
            texts = dataSource.readLauncherTexts()
        )
        reloadAppsAndLinks()
    }

    private fun reloadAppsAndLinks() {
        lifecycleScope.launch {
            val loaded = withContext(Dispatchers.IO) {
                val allowed = dataSource.readAllowedPackages()
                val apps = dataSource.loadLaunchableApps(allowed)
                val links = dataSource.readCorporateLinks()
                val texts = dataSource.readLauncherTexts()
                listOf(apps, links, dataSource.readSystemState(), texts)
            }
            @Suppress("UNCHECKED_CAST")
            val apps = loaded[0] as List<LauncherAppItem>
            val links = loaded[1] as com.tercia.watchermdm.links.CorporateLinksConfig
            val sys = loaded[2] as LauncherSystemState
            val texts = loaded[3] as LauncherTexts
            uiState = LauncherUiState(
                system = sys,
                texts = texts,
                apps = apps,
                linksFolderName = links.folderName,
                links = links.items,
                isLoading = false
            )
        }
    }

    private fun registerListeners() {
        if (receiversRegistered) return
        val systemFilter = IntentFilter().apply {
            addAction(Intent.ACTION_BATTERY_CHANGED)
            addAction(Intent.ACTION_TIME_TICK)
            addAction(Intent.ACTION_TIME_CHANGED)
            addAction(Intent.ACTION_TIMEZONE_CHANGED)
        }
        ContextCompat.registerReceiver(
            this,
            systemReceiver,
            systemFilter,
            ContextCompat.RECEIVER_EXPORTED
        )

        val pkgFilter = IntentFilter().apply {
            addAction(Intent.ACTION_PACKAGE_ADDED)
            addAction(Intent.ACTION_PACKAGE_REMOVED)
            addAction(Intent.ACTION_PACKAGE_CHANGED)
            addDataScheme("package")
        }
        ContextCompat.registerReceiver(
            this,
            packageReceiver,
            pkgFilter,
            ContextCompat.RECEIVER_EXPORTED
        )

        runCatching {
            connectivityManager.registerDefaultNetworkCallback(networkCallback)
        }
        receiversRegistered = true
    }

    private fun unregisterListeners() {
        if (!receiversRegistered) return
        runCatching { unregisterReceiver(systemReceiver) }
        runCatching { unregisterReceiver(packageReceiver) }
        runCatching { connectivityManager.unregisterNetworkCallback(networkCallback) }
        receiversRegistered = false
    }
}
