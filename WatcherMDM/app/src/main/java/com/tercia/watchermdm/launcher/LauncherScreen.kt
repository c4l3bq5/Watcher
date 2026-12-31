package com.tercia.watchermdm.launcher

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.tercia.watchermdm.R
import com.tercia.watchermdm.links.CorporateLink
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
fun LauncherScreen(
    uiState: LauncherUiState,
    onOpenApp: (String) -> Unit,
    onOpenLink: (CorporateLink) -> Unit,
    onOpenSupportActivity: () -> Unit,
    onRefresh: () -> Unit,
    isDarkMode: Boolean = true,
    onToggleDarkMode: (Boolean) -> Unit = {}
) {
    var activeTab by remember { mutableStateOf(LauncherFilterTab.ALL) }
    var showSupportDialog by remember { mutableStateOf(false) }

    val palette = if (isDarkMode) darkPalette() else lightPalette()

    CompositionLocalProvider(LocalLauncherPalette provides palette) {
        val horizontalCutout = WindowInsets.displayCutout
            .only(WindowInsetsSides.Horizontal)
            .asPaddingValues()

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.Base)
                .padding(horizontalCutout)
                .padding(top = 6.dp)
                .navigationBarsPadding()
        ) {
            // Brand logo watermark centered behind the launcher content
            Image(
                painter = painterResource(
                    id = if (isDarkMode) R.drawable.ic_brand_logo_for_dark
                    else R.drawable.ic_brand_logo_for_light
                ),
                contentDescription = null,
                contentScale = ContentScale.Fit,
                alpha = if (isDarkMode) 0.18f else 0.22f,
                modifier = Modifier
                    .align(Alignment.Center)
                    .fillMaxWidth(0.6f)
            )
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(horizontal = 12.dp, vertical = 4.dp)
            ) {
                AgsTopBar(
                    system = uiState.system,
                    brandBadgeText = uiState.texts.brandBadge,
                    isDarkMode = isDarkMode,
                    onToggleDarkMode = onToggleDarkMode,
                    onInfoClick = { showSupportDialog = true },
                    onHeaderLongPress = onOpenSupportActivity
                )

                Spacer(modifier = Modifier.height(10.dp))

                AgsClockBanner(
                    greeting = uiState.system.greetingText,
                    timeText = uiState.system.timeText,
                    dateText = uiState.system.dateText,
                    onLongPress = onOpenSupportActivity
                )

                Spacer(modifier = Modifier.height(10.dp))

                AgsWorkspaceTabs(
                    activeTab = activeTab,
                    texts = uiState.texts,
                    appsCount = uiState.apps.size,
                    linksCount = uiState.links.size,
                    onSelect = { activeTab = it }
                )

                Spacer(modifier = Modifier.height(10.dp))

                LauncherContentGrid(
                    uiState = uiState,
                    activeTab = activeTab,
                    onOpenApp = onOpenApp,
                    onOpenLink = onOpenLink,
                    modifier = Modifier.weight(1f)
                )
            }

            if (showSupportDialog) {
                AgsSupportDialog(
                    system = uiState.system,
                    supportTitle = uiState.texts.supportTitle,
                    appsCount = uiState.apps.size,
                    linksCount = uiState.links.size,
                    isDarkMode = isDarkMode,
                    onToggleDarkMode = onToggleDarkMode,
                    onDismiss = { showSupportDialog = false },
                    onRefresh = {
                        onRefresh()
                        showSupportDialog = false
                    },
                    onOpenMainActivity = {
                        showSupportDialog = false
                        onOpenSupportActivity()
                    }
                )
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun AgsTopBar(
    system: LauncherSystemState,
    brandBadgeText: String,
    isDarkMode: Boolean,
    onToggleDarkMode: (Boolean) -> Unit,
    onInfoClick: () -> Unit,
    onHeaderLongPress: () -> Unit
) {
    val palette = LocalLauncherPalette.current

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(
                onClick = {},
                onLongClick = onHeaderLongPress
            ),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        // Left modular pill: Device Owner lock + brand badge | Light/Dark theme toggle
        AgsPill(
            modifier = Modifier.weight(1f, fill = false),
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 5.dp)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_lock),
                    contentDescription = "Estado Device Owner",
                    tint = if (system.isDeviceOwner) palette.OkGreen else palette.WarnYellow,
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = if (system.isDeviceOwner) brandBadgeText else "DEMO",
                    color = if (system.isDeviceOwner) palette.OkGreen else palette.WarnYellow,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 0.6.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false)
                )
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .height(14.dp)
                        .background(palette.BorderStrong)
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(8.dp))
                        .background(palette.ButtonSubtle)
                        .clickable { onToggleDarkMode(!isDarkMode) }
                        .padding(horizontal = 6.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    Icon(
                        painter = painterResource(
                            id = if (isDarkMode) R.drawable.ic_ags_moon else R.drawable.ic_ags_sun
                        ),
                        contentDescription = if (isDarkMode) "Cambiar a modo claro" else "Cambiar a modo oscuro",
                        tint = if (isDarkMode) palette.TextSecondary else palette.WarnYellow,
                        modifier = Modifier.size(13.dp)
                    )
                    Text(
                        text = if (isDarkMode) "Oscuro" else "Claro",
                        color = palette.TextPrimary,
                        fontSize = 10.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1
                    )
                }
            }
        }

        // Right modular pills: Network + Battery + Info/Support
        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            AgsPill(contentPadding = PaddingValues(horizontal = 9.dp, vertical = 6.dp)) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(7.dp)
                ) {
                    NetworkGlyph(network = system.network)
                    BatteryBadge(battery = system.battery)
                }
            }

            AgsPill(
                modifier = Modifier.clickable(onClick = onInfoClick),
                contentPadding = PaddingValues(all = 6.dp)
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_info),
                    contentDescription = "Soporte e información",
                    tint = palette.TextPrimary,
                    modifier = Modifier.size(16.dp)
                )
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun AgsClockBanner(
    greeting: String,
    timeText: String,
    dateText: String,
    onLongPress: () -> Unit
) {
    val palette = LocalLauncherPalette.current
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(palette.CardRadius))
            .combinedClickable(
                onClick = {},
                onLongClick = onLongPress
            ),
        color = palette.CardBg,
        shape = RoundedCornerShape(palette.CardRadius),
        border = BorderStroke(palette.BorderWidth, palette.BorderHairline)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Text(
                text = greeting.uppercase(Locale.getDefault()),
                color = palette.TextSecondary,
                fontSize = 11.sp,
                fontWeight = FontWeight.SemiBold,
                letterSpacing = 2.sp
            )

            Spacer(modifier = Modifier.height(6.dp))

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .height(1.dp)
                        .background(palette.DividerLine)
                )
                Text(
                    text = timeText,
                    color = palette.TextPrimary,
                    fontSize = 36.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 2.sp
                )
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .height(1.dp)
                        .background(palette.DividerLine)
                )
            }

            Spacer(modifier = Modifier.height(4.dp))

            Text(
                text = dateText,
                color = palette.TextMuted,
                fontSize = 11.sp,
                fontWeight = FontWeight.Medium,
                letterSpacing = 1.sp
            )
        }
    }
}

@Composable
private fun AgsWorkspaceTabs(
    activeTab: LauncherFilterTab,
    texts: LauncherTexts,
    appsCount: Int,
    linksCount: Int,
    onSelect: (LauncherFilterTab) -> Unit
) {
    val palette = LocalLauncherPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        AgsPill(contentPadding = PaddingValues(horizontal = 6.dp, vertical = 4.dp)) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                LauncherFilterTab.entries.forEach { tab ->
                    val selected = tab == activeTab
                    val count = when (tab) {
                        LauncherFilterTab.ALL -> appsCount + linksCount
                        LauncherFilterTab.APPS -> appsCount
                        LauncherFilterTab.LINKS -> linksCount
                    }
                    val tabLabel = when (tab) {
                        LauncherFilterTab.ALL -> texts.tabAll
                        LauncherFilterTab.APPS -> texts.tabApps
                        LauncherFilterTab.LINKS -> texts.tabLinks
                    }
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(
                                if (selected) palette.WorkspaceActive else Color.Transparent
                            )
                            .clickable { onSelect(tab) }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(if (selected) 7.dp else 6.dp)
                                .clip(CircleShape)
                                .background(
                                    if (selected) palette.OkGreen else palette.WorkspaceInactive
                                )
                        )
                        Text(
                            text = if (selected) "$tabLabel ($count)" else tabLabel,
                            color = if (selected) palette.TextPrimary else palette.TextMuted,
                            fontSize = 11.sp,
                            fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun LauncherContentGrid(
    uiState: LauncherUiState,
    activeTab: LauncherFilterTab,
    onOpenApp: (String) -> Unit,
    onOpenLink: (CorporateLink) -> Unit,
    modifier: Modifier = Modifier
) {
    val showLinks = (activeTab == LauncherFilterTab.ALL || activeTab == LauncherFilterTab.LINKS) &&
        uiState.links.isNotEmpty()
    val showApps = activeTab == LauncherFilterTab.ALL || activeTab == LauncherFilterTab.APPS

    LazyVerticalGrid(
        columns = GridCells.Fixed(4),
        modifier = modifier.fillMaxWidth(),
        contentPadding = PaddingValues(bottom = 16.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        if (showLinks) {
            item(key = "section_links", span = { GridItemSpan(maxLineSpan) }) {
                SectionLabel(
                    title = uiState.texts.linksSectionTitle.ifBlank { uiState.linksFolderName },
                    count = uiState.links.size
                )
            }
            items(
                items = uiState.links,
                key = { "link_${it.id}" },
                span = { GridItemSpan(2) }
            ) { link ->
                CorporateLinkTile(
                    link = link,
                    onClick = { onOpenLink(link) }
                )
            }
        }

        if (activeTab == LauncherFilterTab.LINKS && uiState.links.isEmpty()) {
            item(key = "empty_links", span = { GridItemSpan(maxLineSpan) }) {
                EmptyStateCard(
                    title = "Sin enlaces corporativos configurados",
                    subtitle = "Los accesos que se asignen desde la consola aparecerán aquí."
                )
            }
        }

        if (showApps) {
            item(key = "section_apps", span = { GridItemSpan(maxLineSpan) }) {
                SectionLabel(
                    title = uiState.texts.appsSectionTitle,
                    count = uiState.apps.size,
                    topSpacing = showLinks
                )
            }
            if (uiState.isLoading && uiState.apps.isEmpty()) {
                item(key = "loading_apps", span = { GridItemSpan(maxLineSpan) }) {
                    EmptyStateCard(
                        title = "Cargando aplicaciones...",
                        subtitle = "Aplicando filtros de política local."
                    )
                }
            } else if (uiState.apps.isEmpty()) {
                item(key = "empty_apps", span = { GridItemSpan(maxLineSpan) }) {
                    EmptyStateCard(
                        title = "Sin apps disponibles",
                        subtitle = "No hay aplicaciones permitidas o lanzables en este perfil."
                    )
                }
            } else {
                items(
                    items = uiState.apps,
                    key = { "app_${it.packageName}" }
                ) { app ->
                    AppGridTile(
                        app = app,
                        onClick = { onOpenApp(app.packageName) }
                    )
                }
            }
        }
    }
}

@Composable
private fun SectionLabel(
    title: String,
    count: Int,
    topSpacing: Boolean = false
) {
    val palette = LocalLauncherPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = if (topSpacing) 8.dp else 2.dp, bottom = 2.dp, start = 2.dp, end = 2.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = title.uppercase(Locale.getDefault()),
            color = palette.TextMuted,
            fontSize = 10.sp,
            fontWeight = FontWeight.Bold,
            letterSpacing = 1.2.sp
        )
        Text(
            text = count.toString(),
            color = palette.TextDim,
            fontSize = 10.sp,
            fontWeight = FontWeight.SemiBold
        )
    }
}

@Composable
private fun CorporateLinkTile(
    link: CorporateLink,
    onClick: () -> Unit
) {
    val palette = LocalLauncherPalette.current
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(palette.TileRadius))
            .clickable(onClick = onClick),
        color = palette.CardBg,
        shape = RoundedCornerShape(palette.TileRadius),
        border = BorderStroke(palette.BorderWidth, palette.BorderHairline)
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Box(
                modifier = Modifier
                    .size(30.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(palette.OkGreenBg)
                    .border(1.dp, palette.BorderHairline, RoundedCornerShape(8.dp)),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_link),
                    contentDescription = null,
                    tint = palette.OkGreen,
                    modifier = Modifier.size(16.dp)
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = link.name,
                    color = palette.TextPrimary,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Text(
                    text = shortHost(link.url),
                    color = palette.TextDim,
                    fontSize = 10.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
    }
}

@Composable
private fun AppGridTile(
    app: LauncherAppItem,
    onClick: () -> Unit
) {
    val palette = LocalLauncherPalette.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(palette.TileRadius))
            .background(palette.PillBg)
            .border(palette.BorderWidth, palette.BorderHairline, RoundedCornerShape(palette.TileRadius))
            .clickable(onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 10.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        if (app.icon != null) {
            Image(
                bitmap = app.icon,
                contentDescription = app.label,
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .size(40.dp)
                    .clip(RoundedCornerShape(10.dp))
            )
        } else {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(palette.ButtonSubtle),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = app.label.take(1).uppercase(Locale.getDefault()),
                    color = palette.TextPrimary,
                    fontSize = 16.sp,
                    fontWeight = FontWeight.Bold
                )
            }
        }

        Text(
            text = app.label,
            color = palette.TextPrimary,
            fontSize = 11.sp,
            fontWeight = FontWeight.Medium,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
private fun EmptyStateCard(
    title: String,
    subtitle: String
) {
    val palette = LocalLauncherPalette.current
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = palette.CardBg,
        shape = RoundedCornerShape(palette.CardRadius),
        border = BorderStroke(palette.BorderWidth, palette.BorderHairline)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 20.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            Text(
                text = title,
                color = palette.TextSecondary,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold
            )
            Text(
                text = subtitle,
                color = palette.TextDim,
                fontSize = 11.sp,
                textAlign = TextAlign.Center
            )
        }
    }
}

@Composable
private fun NetworkGlyph(network: LauncherNetworkState) {
    val palette = LocalLauncherPalette.current
    val iconRes = when (network.kind) {
        NetworkKind.WIFI -> R.drawable.ic_ags_wifi_full
        NetworkKind.CELLULAR -> R.drawable.ic_ags_cell
        NetworkKind.NO_INTERNET -> R.drawable.ic_ags_wifi_no_net
        NetworkKind.OFFLINE -> R.drawable.ic_ags_wifi_off
    }
    val tint = when (network.kind) {
        NetworkKind.WIFI, NetworkKind.CELLULAR -> palette.TextPrimary
        NetworkKind.NO_INTERNET -> palette.WarnYellow
        NetworkKind.OFFLINE -> palette.CriticalRed
    }
    Icon(
        painter = painterResource(id = iconRes),
        contentDescription = network.label,
        tint = tint,
        modifier = Modifier.size(16.dp)
    )
}

/**
 * Battery indicator combining AgsBar's exact vector shell with a live fill bar
 * mapped to lib/batteryPaths.ts coordinates (FILL_X=64.1, Y=161.7, W=325.1, H=176.5
 * inside viewport 0..468 x 95..372).
 */
@Composable
private fun BatteryBadge(battery: LauncherBatteryState) {
    val palette = LocalLauncherPalette.current
    val fillFraction = (battery.percent / 100f).coerceIn(0f, 1f)
    val fillColor = when {
        battery.isCharging -> palette.OkGreen
        battery.percent <= 15 -> palette.CriticalRed
        battery.percent <= 30 -> palette.WarnYellow
        else -> palette.TextPrimary
    }

    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Box(
            modifier = Modifier
                .width(24.dp)
                .height(14.dp),
            contentAlignment = Alignment.Center
        ) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val scaleX = size.width / 468f
                val scaleY = size.height / 277f
                val x = (64.1f + 16f) * scaleX
                val y = (161.7f - 95f + 16f) * scaleY
                val maxW = (325.1f - 32f) * scaleX
                val h = (176.5f - 32f) * scaleY
                if (fillFraction > 0f) {
                    drawRoundRect(
                        color = fillColor,
                        topLeft = Offset(x, y),
                        size = Size(maxW * fillFraction, h),
                        cornerRadius = CornerRadius(2f, 2f)
                    )
                }
            }
            Icon(
                painter = painterResource(
                    id = if (battery.isCharging) {
                        R.drawable.ic_ags_battery_charging
                    } else {
                        R.drawable.ic_ags_battery
                    }
                ),
                contentDescription = "Batería ${battery.percent}%",
                tint = palette.TextPrimary,
                modifier = Modifier.fillMaxSize()
            )
            if (battery.isCharging) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_bolt),
                    contentDescription = null,
                    tint = Color(0xFF1E1E2E),
                    modifier = Modifier.size(9.dp)
                )
            }
        }
        Text(
            text = "${battery.percent}%",
            color = fillColor,
            fontSize = 11.sp,
            fontWeight = FontWeight.Bold
        )
    }
}

@Composable
private fun AgsPill(
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(horizontal = 8.dp, vertical = 5.dp),
    content: @Composable () -> Unit
) {
    val palette = LocalLauncherPalette.current
    Surface(
        modifier = modifier,
        color = palette.PillBg,
        shape = RoundedCornerShape(palette.PillRadius),
        border = BorderStroke(palette.BorderWidth, palette.BorderHairline)
    ) {
        Box(modifier = Modifier.padding(contentPadding)) {
            content()
        }
    }
}

@Composable
private fun AgsSupportDialog(
    system: LauncherSystemState,
    supportTitle: String,
    appsCount: Int,
    linksCount: Int,
    isDarkMode: Boolean,
    onToggleDarkMode: (Boolean) -> Unit,
    onDismiss: () -> Unit,
    onRefresh: () -> Unit,
    onOpenMainActivity: () -> Unit
) {
    val palette = LocalLauncherPalette.current
    val fullSyncTime = remember(system.lastCheckinEpochMs) {
        if (system.lastCheckinEpochMs <= 0L) {
            "Sin registros"
        } else {
            SimpleDateFormat("dd/MM/yyyy HH:mm:ss", Locale.getDefault())
                .format(Date(system.lastCheckinEpochMs))
        }
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false)
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.BackdropScrim)
                .clickable(onClick = onDismiss)
                .padding(24.dp),
            contentAlignment = Alignment.Center
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(enabled = false) {},
                color = palette.ModalBg,
                shape = RoundedCornerShape(palette.CardRadius),
                border = BorderStroke(palette.BorderWidth, palette.BorderStrong)
            ) {
                Column(
                    modifier = Modifier.padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_ags_lock),
                                contentDescription = null,
                                tint = palette.OkGreen,
                                modifier = Modifier.size(16.dp)
                            )
                            Text(
                                text = supportTitle,
                                color = palette.TextPrimary,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold
                            )
                        }
                        Icon(
                            painter = painterResource(id = R.drawable.ic_ags_close),
                            contentDescription = "Cerrar",
                            tint = palette.TextMuted,
                            modifier = Modifier
                                .size(20.dp)
                                .clip(RoundedCornerShape(6.dp))
                                .clickable(onClick = onDismiss)
                                .padding(2.dp)
                        )
                    }

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(palette.BorderHairline)
                    )

                    InfoRow("Equipo", system.deviceDisplayName.ifBlank { system.deviceModel })
                    if (system.deviceGroupName.isNotBlank()) {
                        InfoRow("Grupo", system.deviceGroupName)
                    }
                    if (system.assignedUser.isNotBlank()) {
                        InfoRow("Usuario", system.assignedUser)
                    }
                    InfoRow(
                        "Device Owner",
                        if (system.isDeviceOwner) "Activo" else "No activo",
                        valueColor = if (system.isDeviceOwner) palette.OkGreen else palette.WarnYellow
                    )
                    InfoRow(
                        "Política launcher",
                        if (system.customLauncherPolicyEnabled) "Habilitada" else "Deshabilitada (modo prueba)"
                    )
                    InfoRow("Última sync", fullSyncTime)
                    InfoRow("Red", system.network.label)
                    InfoRow(
                        "Elementos",
                        "$appsCount apps · $linksCount enlaces" +
                            if (system.allowedPackagesCount > 0) " (lista: ${system.allowedPackagesCount})" else ""
                    )

                    Spacer(modifier = Modifier.height(4.dp))

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(palette.ButtonSubtle)
                            .border(1.dp, palette.BorderHairline, RoundedCornerShape(8.dp))
                            .clickable { onToggleDarkMode(!isDarkMode) }
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "Tema",
                            color = palette.TextMuted,
                            fontSize = 11.sp
                        )
                        Text(
                            text = if (isDarkMode) "Oscuro" else "Claro",
                            color = palette.TextPrimary,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                    }

                    Spacer(modifier = Modifier.height(4.dp))

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(8.dp))
                                .background(palette.ButtonSubtle)
                                .border(1.dp, palette.BorderHairline, RoundedCornerShape(8.dp))
                                .clickable(onClick = onRefresh)
                                .padding(vertical = 10.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "Sincronizar",
                                color = palette.TextPrimary,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold
                            )
                        }
                        Box(
                            modifier = Modifier
                                .weight(1.4f)
                                .clip(RoundedCornerShape(8.dp))
                                .background(palette.OkGreenBg)
                                .border(1.dp, palette.OkGreen.copy(alpha = 0.4f), RoundedCornerShape(8.dp))
                                .clickable(onClick = onOpenMainActivity)
                                .padding(vertical = 10.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "Abrir WatcherMDM",
                                color = palette.OkGreen,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun InfoRow(
    label: String,
    value: String,
    valueColor: Color? = null
) {
    val palette = LocalLauncherPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = label,
            color = palette.TextMuted,
            fontSize = 11.sp
        )
        Text(
            text = value,
            color = valueColor ?: palette.TextPrimary,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

private fun shortHost(url: String): String {
    return runCatching {
        val cleaned = url.removePrefix("https://").removePrefix("http://")
        cleaned.substringBefore('/').removePrefix("www.")
    }.getOrDefault(url)
}
