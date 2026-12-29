package com.tercia.watchermdm.launcher

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/**
 * Palette and dimensions derived directly from c4l3bq5/AgsBar (style.scss).
 * Designed without real-time blur for smooth rendering on Samsung SM-A015M.
 */
object AgsPalette {
    // Deep neutral dark canvas so semi-transparent pills read cleanly without wallpaper blur
    val CanvasTop = Color(0xFF0E1016)
    val CanvasBottom = Color(0xFF151822)

    // AgsBar surface tokens: rgba(30,32,40,0.5), rgba(20,20,24,0.85), #1a1a1e
    val PillBg = Color(0xCC1E2028)
    val CardBg = Color(0xD9141418)
    val CardBgPressed = Color(0xF0252834)
    val ModalBg = Color(0xFF1A1A1E)
    val BackdropScrim = Color(0x99000000)

    // Subtle hairline borders and dividers
    val BorderHairline = Color(0x1FFFFFFF) // ~12% white for crisp 1.dp edges
    val BorderStrong = Color(0x33FFFFFF)   // ~20% white for focused/active chips
    val DividerLine = Color(0x73FFFFFF)    // rgba(255,255,255,0.45) from ClockScreen

    // Workspace pills
    val WorkspaceActive = Color(0xFF5C5B5B)
    val WorkspaceInactive = Color(0x59FFFFFF) // rgba(255,255,255,0.35)

    // Typography / foreground
    val TextPrimary = Color(0xF2FFFFFF)    // rgba(255,255,255,0.95)
    val TextSecondary = Color(0xBFFFFFFF)  // rgba(255,255,255,0.75)
    val TextMuted = Color(0x8CFFFFFF)      // rgba(255,255,255,0.55)
    val TextDim = Color(0x73FFFFFF)        // rgba(255,255,255,0.45)

    // Semantic accents from AgsBar style.scss
    val OkGreen = Color(0xFFA3E635)        // .island-charging / .pairing-btn-accept
    val OkGreenBg = Color(0x28A3E635)
    val WarnYellow = Color(0xFFF9E2AF)     // .batt-low
    val CriticalRed = Color(0xFFF38BA8)    // .batt-critical / .island-alert-msg
    val CriticalRedBg = Color(0x24F38BA8)
    val ButtonSubtle = Color(0x14FFFFFF)   // rgba(255,255,255,0.08)

    // Radii and strokes
    val PillRadius = 12.dp
    val CardRadius = 14.dp
    val TileRadius = 14.dp
    val BorderWidth = 1.dp
}
