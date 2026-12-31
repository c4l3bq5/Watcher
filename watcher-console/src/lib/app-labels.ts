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
  'com.google.android.youtube': 'YouTube',
  'com.google.android.gm': 'Gmail',
  'com.google.android.apps.maps': 'Google Maps',
  'com.google.android.apps.docs': 'Google Drive',
  'com.google.android.apps.meetings': 'Google Meet',
  'com.google.android.calendar': 'Google Calendar',
  'com.google.android.dialer': 'Teléfono',
  'com.google.android.apps.messaging': 'Mensajes',
  'com.android.vending': 'Google Play Store',
  'com.microsoft.teams': 'Microsoft Teams',
  'com.microsoft.office.outlook': 'Outlook',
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

const KNOWN_USER_FACING_SAMSUNG_PKGS = new Set([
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
])

const TECHNICAL_EXACT_PKGS = new Set([
  'android',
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
  if (isSystem === true) return true
  return isTechnicalPackageHeuristic(packageName, isSystem)
}

/**
 * Heurística usada únicamente como compatibilidad para inventarios antiguos (ej. agente 1.4.1)
 * que todavía no incluyen `isLaunchable`.
 */
export function isTechnicalPackageHeuristic(packageName: string, isSystem?: boolean | null): boolean {
  const pkg = packageName.toLowerCase()
  if (TECHNICAL_EXACT_PKGS.has(pkg)) return true
  if (pkg.includes('auto_generated_rro')) return true
  if (pkg.includes('.overlay.') || pkg.endsWith('.overlay') || pkg.startsWith('com.google.android.overlay.')) return true
  if (pkg.includes('configapk')) return true
  if (pkg.startsWith('com.android.')) {
    return !KNOWN_USER_FACING_ANDROID_PKGS.has(pkg)
  }
  if (pkg.startsWith('com.samsung.android.') || pkg.startsWith('com.sec.android.')) {
    if (KNOWN_USER_FACING_SAMSUNG_PKGS.has(pkg)) return false
    return true
  }
  if (
    pkg.startsWith('com.qualcomm.') ||
    pkg.startsWith('com.mediatek.') ||
    pkg.startsWith('org.codeaurora.') ||
    pkg.startsWith('com.google.android.modulemetadata') ||
    pkg.startsWith('com.google.android.providers.') ||
    pkg.includes('.printservice') ||
    pkg.includes('.bluetooth') ||
    pkg.includes('.wallpaperbackup') ||
    pkg.includes('.theme.') ||
    pkg.includes('.rro')
  ) {
    return true
  }
  if (isSystem === true && !COMMON_APP_NAMES[pkg] && !KNOWN_USER_FACING_ANDROID_PKGS.has(pkg) && !KNOWN_USER_FACING_SAMSUNG_PKGS.has(pkg)) {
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
