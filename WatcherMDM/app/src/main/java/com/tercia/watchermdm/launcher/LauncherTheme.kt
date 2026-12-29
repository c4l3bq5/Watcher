package com.tercia.watchermdm.launcher

import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * Palette and dimensions derived directly from c4l3bq5/AgsBar (style.scss),
 * re-expressed as two user-selectable themes (dark is the default).
 * Designed without real-time blur for smooth rendering on Samsung SM-A015M.
 *
 * Hex tokens are grouped here so both themes stay auditable at a glance.
 */

// --- Dark theme tokens -----------------------------------------------------
private const val DARK_BASE = 0xFF06121B            // #06121B window/canvas base
private const val DARK_SURFACE = 0xCC0C1F2E         // #CC0C1F2E pills & cards
private const val DARK_SURFACE_SOLID = 0xFF0C1F2E   // opaque modal surface
private const val DARK_BORDER = 0x1FFFFFFF          // #1FFFFFFF hairlines
private const val DARK_BORDER_STRONG = 0x33FFFFFF
private const val DARK_DIVIDER = 0x73FFFFFF
private const val DARK_PRIMARY = 0xFFFAFAF7         // #FAFAF7 primary text
private const val DARK_SECONDARY = 0xFF9BB0C1       // #9BB0C1 secondary text
private const val DARK_SECONDARY_MUTED = 0xB39BB0C1 // secondary @70%
private const val DARK_SECONDARY_DIM = 0x8C9BB0C1   // secondary @55%
private const val DARK_ACCENT_OK = 0xFFA3E635       // #A3E635
private const val DARK_ACCENT_WARN = 0xFFF9E2AF     // #F9E2AF
private const val DARK_ACCENT_CRIT = 0xFFF38BA8     // #F38BA8
private const val DARK_ACCENT_OK_BG = 0x28A3E635
private const val DARK_ACCENT_CRIT_BG = 0x24F38BA8
private const val DARK_WORKSPACE_ACTIVE = 0xFF5C5B5B
private const val DARK_WORKSPACE_INACTIVE = 0x59FFFFFF
private const val DARK_BUTTON_SUBTLE = 0x14FFFFFF
private const val DARK_CARD_PRESSED = 0xF01A2C3D

// --- Light theme tokens ----------------------------------------------------
private const val LIGHT_BASE = 0xFFFAFAF7           // #FAFAF7 window/canvas base
private const val LIGHT_SURFACE = 0xE6FFFFFF        // #E6FFFFFF pills & cards
private const val LIGHT_SURFACE_SOLID = 0xFFFFFFFF  // opaque modal surface
private const val LIGHT_BORDER = 0x1F06121B         // #1F06121B hairlines
private const val LIGHT_BORDER_STRONG = 0x3306121B
private const val LIGHT_DIVIDER = 0x7306121B
private const val LIGHT_PRIMARY = 0xFF06121B        // #06121B primary text
private const val LIGHT_SECONDARY = 0xFF475569      // #475569 secondary text
private const val LIGHT_SECONDARY_MUTED = 0xB3475569 // secondary @70%
private const val LIGHT_SECONDARY_DIM = 0x8C475569   // secondary @55%
private const val LIGHT_ACCENT_OK = 0xFF4D7C0F      // #4D7C0F
private const val LIGHT_ACCENT_WARN = 0xFFB45309    // #B45309
private const val LIGHT_ACCENT_CRIT = 0xFFBE123C    // #BE123C
private const val LIGHT_ACCENT_OK_BG = 0x284D7C0F
private const val LIGHT_ACCENT_CRIT_BG = 0x24BE123C
private const val LIGHT_WORKSPACE_ACTIVE = 0xFFE2E6E9
private const val LIGHT_WORKSPACE_INACTIVE = 0x5906121B
private const val LIGHT_BUTTON_SUBTLE = 0x1406121B
private const val LIGHT_CARD_PRESSED = 0xF0E7EBEF

// --- Shared tokens ---------------------------------------------------------
private const val BACKDROP_SCRIM = 0x99000000

/**
 * Immutable set of colors (and radii) used by the corporate launcher UI.
 * Every composable reads it through [LocalLauncherPalette], so switching
 * [darkPalette] / [lightPalette] re-themes the whole screen instantly.
 */
data class LauncherPalette(
    val isDark: Boolean,
    val Base: Color,
    val CanvasTop: Color,
    val CanvasBottom: Color,
    val PillBg: Color,
    val CardBg: Color,
    val CardBgPressed: Color,
    val ModalBg: Color,
    val BackdropScrim: Color,
    val BorderHairline: Color,
    val BorderStrong: Color,
    val DividerLine: Color,
    val WorkspaceActive: Color,
    val WorkspaceInactive: Color,
    val TextPrimary: Color,
    val TextSecondary: Color,
    val TextMuted: Color,
    val TextDim: Color,
    val OkGreen: Color,
    val OkGreenBg: Color,
    val WarnYellow: Color,
    val CriticalRed: Color,
    val CriticalRedBg: Color,
    val ButtonSubtle: Color,
    val PillRadius: Dp,
    val CardRadius: Dp,
    val TileRadius: Dp,
    val BorderWidth: Dp
)

fun darkPalette(): LauncherPalette = LauncherPalette(
    isDark = true,
    Base = Color(DARK_BASE),
    CanvasTop = Color(DARK_BASE),
    CanvasBottom = Color(DARK_BASE),
    PillBg = Color(DARK_SURFACE),
    CardBg = Color(DARK_SURFACE),
    CardBgPressed = Color(DARK_CARD_PRESSED),
    ModalBg = Color(DARK_SURFACE_SOLID),
    BackdropScrim = Color(BACKDROP_SCRIM),
    BorderHairline = Color(DARK_BORDER),
    BorderStrong = Color(DARK_BORDER_STRONG),
    DividerLine = Color(DARK_DIVIDER),
    WorkspaceActive = Color(DARK_WORKSPACE_ACTIVE),
    WorkspaceInactive = Color(DARK_WORKSPACE_INACTIVE),
    TextPrimary = Color(DARK_PRIMARY),
    TextSecondary = Color(DARK_SECONDARY),
    TextMuted = Color(DARK_SECONDARY_MUTED),
    TextDim = Color(DARK_SECONDARY_DIM),
    OkGreen = Color(DARK_ACCENT_OK),
    OkGreenBg = Color(DARK_ACCENT_OK_BG),
    WarnYellow = Color(DARK_ACCENT_WARN),
    CriticalRed = Color(DARK_ACCENT_CRIT),
    CriticalRedBg = Color(DARK_ACCENT_CRIT_BG),
    ButtonSubtle = Color(DARK_BUTTON_SUBTLE),
    PillRadius = 12.dp,
    CardRadius = 14.dp,
    TileRadius = 14.dp,
    BorderWidth = 1.dp
)

fun lightPalette(): LauncherPalette = LauncherPalette(
    isDark = false,
    Base = Color(LIGHT_BASE),
    CanvasTop = Color(LIGHT_BASE),
    CanvasBottom = Color(LIGHT_BASE),
    PillBg = Color(LIGHT_SURFACE),
    CardBg = Color(LIGHT_SURFACE),
    CardBgPressed = Color(LIGHT_CARD_PRESSED),
    ModalBg = Color(LIGHT_SURFACE_SOLID),
    BackdropScrim = Color(BACKDROP_SCRIM),
    BorderHairline = Color(LIGHT_BORDER),
    BorderStrong = Color(LIGHT_BORDER_STRONG),
    DividerLine = Color(LIGHT_DIVIDER),
    WorkspaceActive = Color(LIGHT_WORKSPACE_ACTIVE),
    WorkspaceInactive = Color(LIGHT_WORKSPACE_INACTIVE),
    TextPrimary = Color(LIGHT_PRIMARY),
    TextSecondary = Color(LIGHT_SECONDARY),
    TextMuted = Color(LIGHT_SECONDARY_MUTED),
    TextDim = Color(LIGHT_SECONDARY_DIM),
    OkGreen = Color(LIGHT_ACCENT_OK),
    OkGreenBg = Color(LIGHT_ACCENT_OK_BG),
    WarnYellow = Color(LIGHT_ACCENT_WARN),
    CriticalRed = Color(LIGHT_ACCENT_CRIT),
    CriticalRedBg = Color(LIGHT_ACCENT_CRIT_BG),
    ButtonSubtle = Color(LIGHT_BUTTON_SUBTLE),
    PillRadius = 12.dp,
    CardRadius = 14.dp,
    TileRadius = 14.dp,
    BorderWidth = 1.dp
)

/** Ambient palette consumed by every launcher composable. */
val LocalLauncherPalette = staticCompositionLocalOf { darkPalette() }
