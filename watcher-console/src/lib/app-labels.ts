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
  if (packageName.startsWith('android.auto_generated_rro')) return true
  if (packageName === 'android') return true
  if (packageName.startsWith('com.android.') && packageName !== 'com.android.chrome' && packageName !== 'com.android.vending') {
    return true
  }
  return false
}
