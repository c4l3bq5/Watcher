const COMMON_APP_NAMES: Record<string, string> = {
  'com.facebook.katana': 'Facebook',
  'com.facebook.orca': 'Messenger',
  'com.facebook.lite': 'Facebook Lite',
  'com.whatsapp': 'WhatsApp',
  'com.whatsapp.w4b': 'WhatsApp Business',
  'com.instagram.android': 'Instagram',
  'com.zhiliaoapp.musically': 'TikTok',
  'com.ss.android.ugc.trill': 'TikTok',
  'com.android.chrome': 'Chrome',
  'com.android.vending': 'Google Play Store',
  'com.android.settings': 'Ajustes',
  'com.android.camera': 'Cámara',
  'com.android.camera2': 'Cámara',
  'com.android.calculator2': 'Calculadora',
  'com.android.deskclock': 'Reloj',
  'com.android.contacts': 'Contactos',
  'com.android.dialer': 'Teléfono',
  'com.android.mms': 'Mensajes',
  'com.google.android.youtube': 'YouTube',
  'com.google.android.apps.youtube.music': 'YouTube Music',
  'com.google.android.gm': 'Gmail',
  'com.google.android.apps.maps': 'Google Maps',
  'com.google.android.apps.docs': 'Google Drive',
  'com.google.android.apps.photos': 'Google Fotos',
  'com.google.android.apps.meetings': 'Google Meet',
  'com.google.android.apps.tachyon': 'Google Meet',
  'com.google.android.calendar': 'Google Calendar',
  'com.google.android.dialer': 'Teléfono',
  'com.google.android.apps.messaging': 'Mensajes',
  'com.google.android.googlequicksearchbox': 'Google',
  'com.google.android.keep': 'Google Keep',
  'com.google.android.apps.magazines': 'Google News',
  'com.google.android.apps.nbu.files': 'Files de Google',
  'com.sec.android.app.camera': 'Cámara',
  'com.sec.android.gallery3d': 'Galería',
  'com.sec.android.app.clockpackage': 'Reloj',
  'com.sec.android.app.popupcalculator': 'Calculadora',
  'com.sec.android.app.myfiles': 'Mis archivos',
  'com.sec.android.app.voicenote': 'Grabadora de voz',
  'com.sec.android.app.sbrowser': 'Samsung Internet',
  'com.sec.android.app.samsungapps': 'Galaxy Store',
  'com.sec.android.app.fm': 'Radio FM',
  'com.samsung.android.dialer': 'Teléfono',
  'com.samsung.android.messaging': 'Mensajes',
  'com.samsung.android.app.contacts': 'Contactos',
  'com.samsung.android.app.notes': 'Samsung Notes',
  'com.samsung.android.calendar': 'Calendario',
  'com.samsung.android.email.provider': 'Correo',
  'com.samsung.android.app.camera': 'Cámara',
  'com.samsung.android.gallery3d': 'Galería',
  'com.samsung.android.app.sbrowser': 'Samsung Internet',
  'com.samsung.android.app.clockpackage': 'Reloj',
  'com.samsung.android.app.popupcalculator': 'Calculadora',
  'com.samsung.android.app.myfiles': 'Mis archivos',
  'com.samsung.android.app.voicenote': 'Grabadora de voz',
  'com.samsung.android.app.reminder': 'Recordatorios',
  'com.samsung.android.oneconnect': 'SmartThings',
  'com.samsung.android.forest': 'Bienestar digital',
  'com.samsung.android.app.tips': 'Consejos',
  'com.microsoft.teams': 'Microsoft Teams',
  'com.microsoft.office.outlook': 'Outlook',
  'com.microsoft.office.officehubrow': 'Microsoft 365',
  'com.azure.authenticator': 'Microsoft Authenticator',
  'com.google.android.apps.authenticator2': 'Google Authenticator',
  'com.spotify.music': 'Spotify',
  'com.netflix.mediaclient': 'Netflix',
  'com.tercia.watchermdm': 'WatcherMDM',
  'net.christianbeier.droidvnc_ng': 'droidVNC-NG',
  'org.telegram.messenger': 'Telegram',
  'us.zoom.videomeetings': 'Zoom',
}

const KNOWN_USER_FACING_ANDROID_PKGS = new Set([
  'com.android.chrome',
  'com.android.vending',
  'com.android.settings',
  'com.android.camera',
  'com.android.camera2',
  'com.android.calculator2',
  'com.android.deskclock',
  'com.android.contacts',
  'com.android.dialer',
  'com.android.mms',
])

const KNOWN_USER_FACING_VENDOR_PKGS = new Set([
  // Samsung (Android 12 / One UI)
  'com.sec.android.app.camera',
  'com.sec.android.gallery3d',
  'com.sec.android.app.clockpackage',
  'com.sec.android.app.popupcalculator',
  'com.sec.android.app.myfiles',
  'com.sec.android.app.voicenote',
  'com.sec.android.app.sbrowser',
  'com.sec.android.app.samsungapps',
  'com.sec.android.app.fm',
  'com.samsung.android.dialer',
  'com.samsung.android.messaging',
  'com.samsung.android.app.contacts',
  'com.samsung.android.app.notes',
  'com.samsung.android.calendar',
  'com.samsung.android.email.provider',
  'com.samsung.android.app.camera',
  'com.samsung.android.gallery3d',
  'com.samsung.android.app.sbrowser',
  'com.samsung.android.app.clockpackage',
  'com.samsung.android.app.popupcalculator',
  'com.samsung.android.app.myfiles',
  'com.samsung.android.app.voicenote',
  'com.samsung.android.app.reminder',
  'com.samsung.android.oneconnect',
  'com.samsung.android.forest',
  'com.samsung.android.app.tips',
  // Google user-facing apps
  'com.google.android.youtube',
  'com.google.android.apps.youtube.music',
  'com.google.android.gm',
  'com.google.android.apps.maps',
  'com.google.android.apps.docs',
  'com.google.android.apps.photos',
  'com.google.android.apps.meetings',
  'com.google.android.apps.tachyon',
  'com.google.android.calendar',
  'com.google.android.dialer',
  'com.google.android.apps.messaging',
  'com.google.android.googlequicksearchbox',
  'com.google.android.keep',
  'com.google.android.apps.magazines',
  'com.google.android.apps.nbu.files',
  'com.google.android.apps.authenticator2',
])

const TECHNICAL_EXACT_PKGS = new Set([
  'android',
  'com.android.cts.ctsshim',
  'com.android.cts.priv.ctsshim',
  'com.android.dreams.basic',
  'com.android.dreams.phototable',
  'com.android.dynsystem',
  'com.android.egg',
  'com.facebook.services',
  'com.facebook.system',
  'com.facebook.appmanager',
  'com.google.android.gms',
  'com.google.android.gsf',
  'com.google.android.webview',
  'com.google.android.ext.services',
  'com.google.android.ext.shared',
  'com.google.android.packageinstaller',
  'com.google.android.permissioncontroller',
  'com.google.android.networkstack',
  'com.google.android.captiveportallogin',
  'com.google.android.cellbroadcastreceiver',
  'com.google.android.configupdater',
  'com.google.android.feedback',
  'com.google.android.onetimeinitializer',
  'com.google.android.partnersetup',
  'com.google.android.printservice.recommendation',
  'com.google.android.projection.gearhead',
  'com.google.android.setupwizard',
  'com.google.android.syncadapters.calendar',
  'com.google.android.syncadapters.contacts',
  'com.google.android.tts',
  'com.sec.android.app.launcher',
])

export function formatAppName(packageName: string, appLabel?: string | null): string {
  const cleanLabel = appLabel?.trim()
  if (cleanLabel) return cleanLabel
  const known = COMMON_APP_NAMES[packageName]
  if (known) return known

  const parts = packageName.split('.').filter(Boolean)
  const generic = new Set(['com', 'org', 'net', 'io', 'android', 'app', 'apps', 'google', 'sec', 'samsung'])
  const candidate = [...parts].reverse().find((p) => !generic.has(p.toLowerCase())) || parts[parts.length - 1] || packageName
  return candidate
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, (c) => c.toUpperCase())
}

export function isSystemOrOverlayApp(packageName: string, isSystem?: boolean | null): boolean {
  return isTechnicalPackageHeuristic(packageName, isSystem)
}

/**
 * Heurística usada únicamente como compatibilidad para inventarios antiguos (ej. agente 1.4.1)
 * que todavía no incluyen `isLaunchable`. Conserva apps reales visibles de usuario/Samsung/Google
 * y oculta overlays RRO, shims, dreams, dynsystem, egg, ConfigAPK y daemons internos.
 */
export function isTechnicalPackageHeuristic(packageName: string, isSystem?: boolean | null): boolean {
  const pkg = packageName.toLowerCase()
  if (KNOWN_USER_FACING_ANDROID_PKGS.has(pkg) || KNOWN_USER_FACING_VENDOR_PKGS.has(pkg)) {
    return false
  }
  if (TECHNICAL_EXACT_PKGS.has(pkg)) return true
  if (pkg.includes('auto_generated_rro')) return true
  if (pkg.includes('.overlay.') || pkg.endsWith('.overlay') || pkg.startsWith('com.google.android.overlay.')) return true
  if (pkg.includes('configapk')) return true
  if (pkg.includes('ctsshim') || pkg.includes('.dreams.') || pkg.includes('.dynsystem') || pkg === 'com.android.egg') return true
  if (pkg.startsWith('com.android.')) {
    return true
  }
  if (pkg.startsWith('com.samsung.android.') || pkg.startsWith('com.sec.android.')) {
    return true
  }
  if (
    pkg.startsWith('com.qualcomm.') ||
    pkg.startsWith('com.mediatek.') ||
    pkg.startsWith('org.codeaurora.') ||
    pkg.startsWith('com.google.android.modulemetadata') ||
    pkg.startsWith('com.google.android.providers.') ||
    pkg.startsWith('com.google.android.as') ||
    pkg.startsWith('com.google.android.hotspot') ||
    pkg.startsWith('com.google.android.sdksandbox') ||
    pkg.includes('.printservice') ||
    pkg.includes('.bluetooth') ||
    pkg.includes('.wallpaperbackup') ||
    pkg.includes('.theme.') ||
    pkg.includes('.rro') ||
    pkg.includes('.providers.') ||
    pkg.includes('.setupwizard') ||
    pkg.includes('.syncadapters.') ||
    pkg.includes('.carrier') ||
    pkg.includes('.telephony')
  ) {
    return true
  }
  if (isSystem === true && !COMMON_APP_NAMES[pkg]) {
    // Mantiene apps de terceros/Google con marca propia si no caen en patrones técnicos
    if (pkg.startsWith('com.google.android.apps.') || pkg.startsWith('com.microsoft.')) {
      return false
    }
    return true
  }
  return false
}

export function isVisibleRealApp(
  app: { package: string; isSystem?: boolean | null; isLaunchable?: boolean | null; isHidden?: boolean | null },
  managedPackages: Set<string>
): boolean {
  if (app.isHidden === true || managedPackages.has(app.package)) return true
  if (typeof app.isLaunchable === 'boolean') return app.isLaunchable
  return !isTechnicalPackageHeuristic(app.package, app.isSystem)
}
