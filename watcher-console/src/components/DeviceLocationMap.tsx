import { useEffect, useRef } from 'react'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { ExternalLink } from 'lucide-react'
import { formatLaPaz } from '@/lib/time'

export interface DeviceLocationMapProps {
  lat: number
  lon: number
  accuracy?: number | null
  battery?: number | null
  recordedAt: string
  heightClassName?: string
}

export function DeviceLocationMap({
  lat,
  lon,
  accuracy,
  battery,
  recordedAt,
  heightClassName = 'h-64',
}: DeviceLocationMapProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<L.Map | null>(null)
  const markerRef = useRef<L.CircleMarker | null>(null)
  const circleRef = useRef<L.Circle | null>(null)
  const initialCenterRef = useRef<[number, number]>([lat, lon])

  useEffect(() => {
    if (!containerRef.current || mapRef.current) return

    const map = L.map(containerRef.current, {
      center: initialCenterRef.current,
      zoom: 16,
    })

    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      attribution: '&copy; OpenStreetMap contributors',
      maxZoom: 19,
    }).addTo(map)

    mapRef.current = map

    const container = containerRef.current
    const rafId = requestAnimationFrame(() => {
      map.invalidateSize()
    })
    const timeoutId = window.setTimeout(() => {
      map.invalidateSize()
    }, 150)
    const observer = new ResizeObserver(() => {
      map.invalidateSize()
    })
    observer.observe(container)

    return () => {
      cancelAnimationFrame(rafId)
      window.clearTimeout(timeoutId)
      observer.disconnect()
      map.remove()
      mapRef.current = null
      markerRef.current = null
      circleRef.current = null
    }
  }, [])

  useEffect(() => {
    const map = mapRef.current
    if (!map) return

    const popupHtml = `
      <div style="font-size:12px;line-height:1.4">
        <div><strong>Ubicación del equipo</strong></div>
        <div>Fecha: ${formatLaPaz(recordedAt)}</div>
        ${battery !== null && battery !== undefined ? `<div>Batería: ${battery}%</div>` : ''}
        <div>${lat.toFixed(6)}, ${lon.toFixed(6)}</div>
      </div>
    `

    if (!markerRef.current) {
      markerRef.current = L.circleMarker([lat, lon], {
        radius: 9,
        color: '#06121b',
        weight: 2,
        fillColor: '#34d399',
        fillOpacity: 1,
      }).addTo(map)
    } else {
      markerRef.current.setLatLng([lat, lon])
    }
    markerRef.current.bindPopup(popupHtml)

    if (accuracy && accuracy > 0) {
      if (!circleRef.current) {
        circleRef.current = L.circle([lat, lon], {
          radius: accuracy,
          color: '#34d399',
          fillColor: '#34d399',
          fillOpacity: 0.15,
          weight: 1,
        }).addTo(map)
      } else {
        circleRef.current.setLatLng([lat, lon]).setRadius(accuracy)
      }
    } else if (circleRef.current) {
      circleRef.current.remove()
      circleRef.current = null
    }

    map.setView([lat, lon], map.getZoom(), { animate: true })
  }, [lat, lon, accuracy, battery, recordedAt])

  const osmUrl = `https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=17/${lat}/${lon}`
  const gmapsUrl = `https://www.google.com/maps?q=${lat},${lon}`

  return (
    <div className="space-y-2">
      <div
        ref={containerRef}
        className={`w-full rounded-lg overflow-hidden border border-border z-0 ${heightClassName}`}
      />
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>
          {lat.toFixed(6)}, {lon.toFixed(6)}
          {accuracy ? ` (±${Math.round(accuracy)} m)` : ''}
        </span>
        <div className="flex items-center gap-3">
          <a
            href={osmUrl}
            target="_blank"
            rel="noreferrer"
            className="text-primary hover:underline inline-flex items-center gap-1"
          >
            OpenStreetMap
            <ExternalLink className="w-3 h-3" />
          </a>
          <a
            href={gmapsUrl}
            target="_blank"
            rel="noreferrer"
            className="text-primary hover:underline inline-flex items-center gap-1"
          >
            Google Maps
            <ExternalLink className="w-3 h-3" />
          </a>
        </div>
      </div>
    </div>
  )
}
