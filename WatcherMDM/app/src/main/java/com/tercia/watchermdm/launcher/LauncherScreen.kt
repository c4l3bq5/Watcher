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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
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
import androidx.compose.ui.graphics.Brush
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
    onRefresh: () -> Unit
) {
    var activeTab by remember { mutableStateOf(LauncherFilterTab.ALL) }
    var showSupportDialog by remember { mutableStateOf(false) }

    val backgroundBrush = remember {
        Brush.verticalGradient(
            colors = listOf(AgsPalette.CanvasTop, AgsPalette.CanvasBottom)
        )
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(backgroundBrush)
            .systemBarsPadding()
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 12.dp, vertical = 10.dp)
        ) {
            AgsTopBar(
                system = uiState.system,
                onInfoClick = { showSupportDialog = true },
                onHeaderLongPress = onOpenSupportActivity,
                onSyncClick = onRefresh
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
                appsCount = uiState.apps.size,
                linksCount = uiState.links.size,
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

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun AgsTopBar(
    system: LauncherSystemState,
    onInfoClick: () -> Unit,
    onHeaderLongPress: () -> Unit,
    onSyncClick: () -> Unit
) {
    val syncLabel = remember(system.lastCheckinEpochMs) {
        formatRelativeSync(system.lastCheckinEpochMs)
    }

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
        // Left modular pill: Device Owner lock + compact time + last sync
        AgsPill(
            modifier = Modifier.clickable(onClick = onSyncClick),
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_lock),
                    contentDescription = "Estado Device Owner",
                    tint = if (system.isDeviceOwner) AgsPalette.OkGreen else AgsPalette.WarnYellow,
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = if (system.isDeviceOwner) "MDM" else "DEMO",
                    color = if (system.isDeviceOwner) AgsPalette.OkGreen else AgsPalette.WarnYellow,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 0.6.sp
                )
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .height(12.dp)
                        .background(AgsPalette.BorderStrong)
                )
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_sync),
                    contentDescription = "Última sincronización",
                    tint = AgsPalette.TextSecondary,
                    modifier = Modifier.size(13.dp)
                )
                Text(
                    text = syncLabel,
                    color = AgsPalette.TextSecondary,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1
                )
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
                    tint = AgsPalette.TextPrimary,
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
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(AgsPalette.CardRadius))
            .combinedClickable(
                onClick = {},
                onLongClick = onLongPress
            ),
        color = AgsPalette.CardBg,
        shape = RoundedCornerShape(AgsPalette.CardRadius),
        border = BorderStroke(AgsPalette.BorderWidth, AgsPalette.BorderHairline)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Text(
                text = greeting.uppercase(Locale.getDefault()),
                color = AgsPalette.TextSecondary,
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
                        .background(AgsPalette.DividerLine)
                )
                Text(
                    text = timeText,
                    color = AgsPalette.TextPrimary,
                    fontSize = 36.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 2.sp
                )
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .height(1.dp)
                        .background(AgsPalette.DividerLine)
                )
            }

            Spacer(modifier = Modifier.height(4.dp))

            Text(
                text = dateText,
                color = AgsPalette.TextMuted,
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
    appsCount: Int,
    linksCount: Int,
    onSelect: (LauncherFilterTab) -> Unit
) {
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
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(
                                if (selected) AgsPalette.WorkspaceActive else Color.Transparent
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
                                    if (selected) AgsPalette.OkGreen else AgsPalette.WorkspaceInactive
                                )
                        )
                        Text(
                            text = if (selected) "${tab.label} ($count)" else tab.label,
                            color = if (selected) AgsPalette.TextPrimary else AgsPalette.TextMuted,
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
                    title = uiState.linksFolderName,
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
                    title = "Sin enlaces corporativos",
                    subtitle = "Los accesos definidos en corporateLinks aparecerán aquí."
                )
            }
        }

        if (showApps) {
            item(key = "section_apps", span = { GridItemSpan(maxLineSpan) }) {
                SectionLabel(
                    title = "Aplicaciones",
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
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = if (topSpacing) 8.dp else 2.dp, bottom = 2.dp, start = 2.dp, end = 2.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = title.uppercase(Locale.getDefault()),
            color = AgsPalette.TextMuted,
            fontSize = 10.sp,
            fontWeight = FontWeight.Bold,
            letterSpacing = 1.2.sp
        )
        Text(
            text = count.toString(),
            color = AgsPalette.TextDim,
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
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(AgsPalette.TileRadius))
            .clickable(onClick = onClick),
        color = AgsPalette.CardBg,
        shape = RoundedCornerShape(AgsPalette.TileRadius),
        border = BorderStroke(AgsPalette.BorderWidth, AgsPalette.BorderHairline)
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
                    .background(AgsPalette.OkGreenBg)
                    .border(1.dp, AgsPalette.BorderHairline, RoundedCornerShape(8.dp)),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_ags_link),
                    contentDescription = null,
                    tint = AgsPalette.OkGreen,
                    modifier = Modifier.size(16.dp)
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = link.name,
                    color = AgsPalette.TextPrimary,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Text(
                    text = shortHost(link.url),
                    color = AgsPalette.TextDim,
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
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(AgsPalette.TileRadius))
            .background(AgsPalette.PillBg)
            .border(AgsPalette.BorderWidth, AgsPalette.BorderHairline, RoundedCornerShape(AgsPalette.TileRadius))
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
                    .background(AgsPalette.ButtonSubtle),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = app.label.take(1).uppercase(Locale.getDefault()),
                    color = AgsPalette.TextPrimary,
                    fontSize = 16.sp,
                    fontWeight = FontWeight.Bold
                )
            }
        }

        Text(
            text = app.label,
            color = AgsPalette.TextPrimary,
            fontSize = 11.sp,
            fontWeight = FontWeight.Medium,
            textAlign = TextAlign.Center,
            maxLines = 2,
            lineHeight = 13.sp,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
private fun EmptyStateCard(
    title: String,
    subtitle: String
) {
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = AgsPalette.CardBg,
        shape = RoundedCornerShape(AgsPalette.CardRadius),
        border = BorderStroke(AgsPalette.BorderWidth, AgsPalette.BorderHairline)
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
                color = AgsPalette.TextSecondary,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold
            )
            Text(
                text = subtitle,
                color = AgsPalette.TextDim,
                fontSize = 11.sp,
                textAlign = TextAlign.Center
            )
        }
    }
}

@Composable
private fun NetworkGlyph(network: LauncherNetworkState) {
    val iconRes = when (network.kind) {
        NetworkKind.WIFI -> R.drawable.ic_ags_wifi_full
        NetworkKind.CELLULAR -> R.drawable.ic_ags_cell
        NetworkKind.NO_INTERNET -> R.drawable.ic_ags_wifi_no_net
        NetworkKind.OFFLINE -> R.drawable.ic_ags_wifi_off
    }
    val tint = when (network.kind) {
        NetworkKind.WIFI, NetworkKind.CELLULAR -> AgsPalette.TextPrimary
        NetworkKind.NO_INTERNET -> AgsPalette.WarnYellow
        NetworkKind.OFFLINE -> AgsPalette.CriticalRed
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
    val fillFraction = (battery.percent / 100f).coerceIn(0f, 1f)
    val fillColor = when {
        battery.isCharging -> AgsPalette.OkGreen
        battery.percent <= 15 -> AgsPalette.CriticalRed
        battery.percent <= 30 -> AgsPalette.WarnYellow
        else -> AgsPalette.TextPrimary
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
                tint = AgsPalette.TextPrimary,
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
    Surface(
        modifier = modifier,
        color = AgsPalette.PillBg,
        shape = RoundedCornerShape(AgsPalette.PillRadius),
        border = BorderStroke(AgsPalette.BorderWidth, AgsPalette.BorderHairline)
    ) {
        Box(modifier = Modifier.padding(contentPadding)) {
            content()
        }
    }
}

@Composable
private fun AgsSupportDialog(
    system: LauncherSystemState,
    appsCount: Int,
    linksCount: Int,
    onDismiss: () -> Unit,
    onRefresh: () -> Unit,
    onOpenMainActivity: () -> Unit
) {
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
                .background(AgsPalette.BackdropScrim)
                .clickable(onClick = onDismiss)
                .padding(24.dp),
            contentAlignment = Alignment.Center
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(enabled = false) {},
                color = AgsPalette.ModalBg,
                shape = RoundedCornerShape(AgsPalette.CardRadius),
                border = BorderStroke(AgsPalette.BorderWidth, AgsPalette.BorderStrong)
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
                                tint = AgsPalette.OkGreen,
                                modifier = Modifier.size(16.dp)
                            )
                            Text(
                                text = "WatcherMDM · Soporte",
                                color = AgsPalette.TextPrimary,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold
                            )
                        }
                        Icon(
                            painter = painterResource(id = R.drawable.ic_ags_close),
                            contentDescription = "Cerrar",
                            tint = AgsPalette.TextMuted,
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
                            .background(AgsPalette.BorderHairline)
                    )

                    InfoRow("Equipo", system.deviceModel)
                    InfoRow(
                        "Device Owner",
                        if (system.isDeviceOwner) "Activo" else "No activo",
                        valueColor = if (system.isDeviceOwner) AgsPalette.OkGreen else AgsPalette.WarnYellow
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
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(8.dp))
                                .background(AgsPalette.ButtonSubtle)
                                .border(1.dp, AgsPalette.BorderHairline, RoundedCornerShape(8.dp))
                                .clickable(onClick = onRefresh)
                                .padding(vertical = 10.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "Recargar",
                                color = AgsPalette.TextPrimary,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold
                            )
                        }
                        Box(
                            modifier = Modifier
                                .weight(1.4f)
                                .clip(RoundedCornerShape(8.dp))
                                .background(AgsPalette.OkGreenBg)
                                .border(1.dp, AgsPalette.OkGreen.copy(alpha = 0.4f), RoundedCornerShape(8.dp))
                                .clickable(onClick = onOpenMainActivity)
                                .padding(vertical = 10.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "Abrir consola MDM",
                                color = AgsPalette.OkGreen,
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
    valueColor: Color = AgsPalette.TextPrimary
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = label,
            color = AgsPalette.TextMuted,
            fontSize = 11.sp
        )
        Text(
            text = value,
            color = valueColor,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

private fun formatRelativeSync(epochMs: Long): String {
    if (epochMs <= 0L) return "Sin sync"
    val diffSec = ((System.currentTimeMillis() - epochMs) / 1000L).coerceAtLeast(0L)
    return when {
        diffSec < 60 -> "Ahora"
        diffSec < 3600 -> "Hace ${diffSec / 60}m"
        diffSec < 86400 -> "Hace ${diffSec / 3600}h"
        else -> SimpleDateFormat("dd/MM HH:mm", Locale.getDefault()).format(Date(epochMs))
    }
}

private fun shortHost(url: String): String {
    return runCatching {
        val cleaned = url.removePrefix("https://").removePrefix("http://")
        cleaned.substringBefore('/').removePrefix("www.")
    }.getOrDefault(url)
}
