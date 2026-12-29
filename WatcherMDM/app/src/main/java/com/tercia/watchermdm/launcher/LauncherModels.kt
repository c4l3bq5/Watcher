package com.tercia.watchermdm.launcher

import androidx.compose.ui.graphics.ImageBitmap
import com.tercia.watchermdm.links.CorporateLink

enum class NetworkKind {
    WIFI,
    CELLULAR,
    NO_INTERNET,
    OFFLINE
}

enum class LauncherFilterTab(val label: String) {
    ALL("Todo"),
    APPS("Apps"),
    LINKS("Enlaces")
}

data class LauncherAppItem(
    val packageName: String,
    val label: String,
    val icon: ImageBitmap?
)

data class LauncherNetworkState(
    val kind: NetworkKind = NetworkKind.OFFLINE,
    val label: String = "Sin red"
)

data class LauncherBatteryState(
    val percent: Int = 0,
    val isCharging: Boolean = false
)

data class LauncherSystemState(
    val timeText: String = "--:--",
    val greetingText: String = "Hola",
    val dateText: String = "",
    val battery: LauncherBatteryState = LauncherBatteryState(),
    val network: LauncherNetworkState = LauncherNetworkState(),
    val isDeviceOwner: Boolean = false,
    val lastCheckinEpochMs: Long = 0L,
    val customLauncherPolicyEnabled: Boolean = false,
    val allowedPackagesCount: Int = 0,
    val deviceModel: String = ""
)

data class LauncherUiState(
    val system: LauncherSystemState = LauncherSystemState(),
    val apps: List<LauncherAppItem> = emptyList(),
    val linksFolderName: String = "Corporativos",
    val links: List<CorporateLink> = emptyList(),
    val isLoading: Boolean = true
)
