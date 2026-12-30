# Informe de Brechas: watcher-console ↔ watcher-backend

**Fecha:** 30 de diciembre de 2026  
**Estado:** Rebanada 0 completa, Rebanada 1 operativa (solo lectura), Rebanadas 2–4 pendientes  
**Backend:** `https://watcher-production-9060bc5b.up.railway.app`  
**Consola:** Desplegada aparte en Vercel (servicios separados, sin embed.FS)

---

## 1. Resumen de lo implementado

### Backend (`watcher-backend`)
- **Autenticación por cookie:** `POST /api/v1/admin/login` establece cookie `HttpOnly; SameSite=Strict; Path=/` (`watcher_session`). `Secure` controlado por `COOKIE_SECURE`. `SetSessionCookie` recibe ahora `time.Time` (antes una cadena RFC3339 que, si el formato fallaba, dejaba la cookie ya caducada).
- **CSRF (solo admin):** `X-Watcher-Request: 1` + `Origin` validado contra `ALLOWED_ORIGINS` **únicamente en rutas mutables bajo `/api/v1/admin/`** (login, logout, reauth, dispositivos, grupos, políticas, subidas). **No** envuelve el `mux` completo: `/api/v1/enroll`, `/api/v1/checkin`, `/api/v1/agent/*`, `/api/v1/stream`, `/api/v1/cd/*`, `/api/v1/integrations/*` y `/public/*` siguen sin exigir cabeceras y autentican con `Bearer`/token.
- **Orígenes:** `isOriginAllowed` parsea con `net/url` esquema + host + puerto exactos, o wildcard con esquema (`https://*.vercel.app`: mismo esquema, mismo puerto y exactamente una etiqueta extra; nunca `strings.HasSuffix` sin esquema).
- **CORS:** no envía jamás `Access-Control-Allow-Origin: *` junto con `Access-Control-Allow-Credentials: true`. Refleja solo el `Origin` concreto si está en `ALLOWED_ORIGINS`/`CORS_ORIGIN`, añade `Vary: Origin` y omite las credenciales cuando el origen no está permitido.
- **Rate limiting login:** `POST /api/v1/admin/login` limitado por **IP + usuario** (normalizado en minúsculas; ventana 5 min, máx 10 intentos). El limiter se invoca dentro de `handleLogin` (no como middleware global) y purga entradas vencidas cada minuto para evitar crecimiento de memoria. Un login correcto limpia el contador de esa clave. La extracción de IP (`middleware.ClientIP`) asume **proxy de confianza delante (Cloudflare + router de Railway)**: usa `CF-Connecting-IP` o la primera entrada de `X-Forwarded-For` solo si parsea como IP; si el contenedor se expusiera sin proxy, esas cabeceras serían falsificables (ver §4).
- **Logout / Reauth:** `POST /api/v1/admin/logout` borra la cookie y revoca la sesión. `POST /api/v1/admin/reauth` actualiza `reauth_at` sin tocar la cookie (la caducidad sigue siendo la de la sesión original).
- **GET /api/v1/admin/me:** Devuelve usuario, permisos, `reauthActive`, `expiresAt` **y `protectedPackages`** (alineado con `PolicyEngine.kt`).
- **GET /api/v1/admin/audit (paginado):** Implementado (`limit` 1–200 por defecto 50, `offset`), requiere permiso `audit.read`. Usa la tabla `audit_log` existente: **sin migraciones**.
- **CD Canario:** `CANARY_GROUP_ID` opcional desvía órdenes `update_watcher` automáticas al grupo canario. Es **configuración por instancia** (`CDService.WithCanaryGroup`), no una variable global, para que los tests no filtren estado. Pruebas unitarias añadidas.
- **Config nuevas:** `ALLOWED_ORIGINS`, `COOKIE_SECURE`, `CANARY_GROUP_ID` en `internal/config/config.go`.
- **Sin migración nueva:** `reauth_at` y `audit_log` ya existían en `00001_init_v2.sql`.
- **Agentes y CD sin cambios:** Siguen usando `Bearer` token.

### Frontend (`watcher-console`)
- `vercel.json` con rewrites: `/api/*` y `/public/*` → Railway, `/(.*)` → `/index.html`.
- `vite.config.ts` con `server.proxy` para `/api` y `/public` (target por `VITE_API_PROXY_TARGET`).
- React Router + TanStack Query + Zod + Tailwind (tema oscuro `#06121B`).
- Cliente HTTP único (`src/api/client.ts`) con `credentials: 'include'`, `X-Watcher-Request`, sin `localStorage`/`sessionStorage`.
- `lib/can.ts` para evaluación de permisos. `lib/time.ts` con zona `America/La_Paz`.
- Pantalla de login, shell con sidebar filtrada por `can()`, modal de reautenticación.
- **Rebanada 1:** Lista de equipos (polling 20s) con filtros, estado online/offline, política sincronizada, alerta de silencio (12h/48h), detalle de equipo (polling 10s) con pestañas Resumen/Apps/Órdenes.
- Bloque de soporte remoto (`droidVNC-NG`) preparado: si el backend envía IP Wi-Fi, muestra IP + `:5900` + botón copiar + enlace `vnc://`. Si no, estado informativo (ver brechas abajo).

---

## 2. Brechas por dominio

### 2.1 Autenticación y sesiones

| Ítem | Estado | Brecha |
|------|--------|--------|
| Login con cookie HttpOnly | ✅ Implementado | Ninguna |
| CSRF (`X-Watcher-Request` + `Origin`) | ✅ Implementado (solo `/api/v1/admin/`) | Ninguna. Agentes/CD/public no lo exigen. |
| Rate limiting login | ✅ Implementado (IP + usuario) | Sin brecha: clave `IP|usuario` en minúsculas; no bloquea a toda una oficina bajo NAT. |
| Logout (borra cookie + revoca sesión) | ✅ Implementado | Ninguna |
| Reauth (actualiza `reauth_at`) | ✅ Implementado | Ninguna |
| `GET /api/v1/admin/me` con `protectedPackages` | ✅ Implementado | Devuelve los 9 paquetes de `PolicyEngine.kt`. `MeResponseSchema.protectedPackages` (opcional) y `AdminSession.protectedPackages` en la consola ya están alineados. |
| `GET /api/v1/admin/audit` paginado | ✅ Implementado | Requiere permiso `audit.read`; sin migraciones (`audit_log` + índices ya existen). Falta la UI en consola (Rebanada 4). |

### 2.2 Equipos (Rebanada 1)

| Ítem | Estado | Brecha |
|------|--------|--------|
| Lista de equipos (GET /admin/devices) | ✅ Conectado | Ninguna |
| Polling 20s | ✅ Implementado | Ninguna |
| Filtros por grupo, búsqueda | ✅ Implementado | Ninguna |
| Alerta silencio 12h / 48h | ✅ Implementado (basado en `lastSeenAt`) | Usa `lastSeenAt` del backend, no un campo dedicado de "último check-in Wi-Fi". |
| Detalle de equipo (GET /admin/devices/{id}) | ✅ Conectado | Ninguna |
| Polling 10s en detalle | ✅ Implementado | Ninguna |
| IP Wi-Fi + timestamp en detalle | ❌ Faltante | **La tabla `devices` no tiene columna de IP Wi-Fi ni timestamp.** La ubicación vive en `device_locations_latest/history` (GPS, separado). El bloque de soporte remoto muestra estado informativo "IP Wi-Fi no disponible en el backend". |
| Botón copiar `<IP>:5900` | ⚠️ Preparado | Solo funciona si el backend envía la IP. |
| Enlaces `vnc://<IP>:5900` | ⚠️ Preparado | Igual que arriba. |

### 2.3 Grupos y Política v6

| Ítem | Estado | Brecha |
|------|--------|--------|
| `schemas/policy.v6.schema.json` | ✅ Creado en monorepo | Ninguna |
| GET /admin/groups (listado) | ✅ Conectado | Ninguna |
| GET /admin/groups/{id} (detalle con política JSON) | ✅ Backend existe, no conectado en consola | Consola muestra placeholder "Próxima rebanada". |
| PUT /admin/groups/{id}/policy (editar política) | ✅ Backend existe, no conectado | Requiere `policies.write` + reauth reciente si es peligroso. |
| POST /admin/groups/{id}/policy/rollback | ✅ Backend existe, no conectado | Requiere `policies.rollback`. |
| Historial de versiones de política | ✅ Backend existe (`policy_versions`), no conectado | No hay pantalla en consola. |
| Diff de política (antes/después) | ❌ Faltante | Requiere endpoint o lógica de diff en backend. |
| CodeMirror para JSON de política | ❌ Preparado | Dependencia no instalada. Ver Rebanada 2. |

### 2.4 Catálogo APK / Despliegues

| Ítem | Estado | Brecha |
|------|--------|--------|
| POST /admin/apks (subida APK) | ✅ Backend existe, no conectado | Límite 256 MB. |
| GET /public/apks/{filename} (descarga) | ✅ Backend existe | Público, sin auth. |
| POST /api/v1/cd/watcher-agent (publicación CD) | ✅ Backend existe | Protegido por `WATCHER_CD_TOKEN`. |
| GET /public/watcher-latest.apk/json | ✅ Backend existe | Público. |
| Release canario y promoción manual | ⚠️ Parcial | `CANARY_GROUP_ID` desvía actualizaciones automáticas al canario, pero no hay UI para promoción manual de canario → producción. |
| Programar despliegues por lotes | ✅ Backend existe (`command_batches`), no conectado | No hay UI en consola. |
| `install_app` por lotes | ❌ Faltante | No hay endpoint dedicado para instalación masiva de apps del catálogo. |

### 2.5 Enrolamiento QR

| Ítem | Estado | Brecha |
|------|--------|--------|
| Tokens de enrolamiento (listar/crear/revocar) | ✅ Backend existe, no conectado | No hay UI en consola. |
| Generación de código QR | ❌ Faltante | No hay endpoint de generación de QR. |

### 2.6 Fondos de pantalla (Wallpapers)

| Ítem | Estado | Brecha |
|------|--------|--------|
| GET/POST/DELETE /admin/wallpapers | ✅ Backend existe, no conectado | Límite 10 MB, formatos JPG/PNG/WebP. |
| GET /public/wallpapers/{filename} | ✅ Backend existe | Público, caché 1 año. |
| Aplicar wallpaper a grupo | ❌ Faltante | No hay endpoint para asignar wallpaper a grupo (la clave `wallpaper_url` vive en la política JSON). |

### 2.7 Contactos y enlaces corporativos

| Ítem | Estado | Brecha |
|------|--------|--------|
| GET /admin/contacts (directorio AD) | ✅ Backend existe, no conectado | No hay UI en consola. |
| POST /integrations/ad/sync | ✅ Backend existe | Protegido por `WATCHER_AD_SYNC_TOKEN`. |
| Enlaces corporativos (corporateLinks) | ✅ Backend existe (en política JSON) | No hay UI dedicada en consola. |

### 2.8 Usuarios y Roles

| Ítem | Estado | Brecha |
|------|--------|--------|
| Usuarios (listar/crear/editar/eliminar) | ❌ Faltante | No hay endpoints de gestión de usuarios en el backend (solo bootstrap inicial). |
| Roles y permisos | ❌ Faltante | No hay endpoints para crear roles o asignar permisos. |
| Mapeo AD → roles | ❌ Faltante | Tabla `ad_role_mappings` existe pero no hay endpoints. |

### 2.9 Auditoría

| Ítem | Estado | Brecha |
|------|--------|--------|
| GET /admin/audit (paginado) | ✅ Implementado | `GET /api/v1/admin/audit?limit=&offset=` con permiso `audit.read`; sin migración. Falta UI en consola. |
| Exportación de auditoría | ❌ Faltante | Ninguna. |

---

## 3. Campos faltantes en WatcherMDM o watcher-backend

### 3.1 IP Wi-Fi + timestamp en check-in
El agente Android (`LocalStateStore.kt`) no reporta IP Wi-Fi ni su marca de tiempo en el check-in. El backend (`devices` tabla) no tiene columna para almacenarla. Se requiere:
- Android: enviar `wifi_ip` y `wifi_ip_reported_at` en `CheckinInput`.
- Backend: agregar columnas a `devices` (o extender `profile` jsonb) y exponerlas en `GET /admin/devices/{id}`.
- Impacto: bloquea el bloque de soporte remoto (`droidVNC-NG`) en Rebanada 1.

### 3.2 `protectedPackages` en GET /admin/me — ✅ resuelto
`GET /api/v1/admin/me` (y el login) devuelven ya `protectedPackages` con la lista fija alineada con `PolicyEngine.kt`:
```
com.tercia.watchermdm, android, com.android.systemui, com.android.settings,
com.android.phone, com.android.providers.telephony, com.android.packageinstaller,
com.google.android.packageinstaller, com.samsung.android.packageinstaller
```
En `watcher-console`: `MeResponseSchema.protectedPackages` (opcional, `src/api/schemas.ts`) y `AdminSession.protectedPackages` ya lo contemplan; `session.tsx` lo propaga con el spread de `me()`.

### 3.3 `start_remote_support` para auditoría VNC
No hay comando ni evento de auditoría para iniciar soporte remoto (VNC). Se requiere:
- Comando `start_remote_support` en el agente.
- Evento de telemetría `remote_support_started` con IP, puerto, duración.
- Permiso `emergency.view_log` o similar para auditar.

### 3.4 `launcherWasForeground` para relanzar tras OTA
`LocalStateStore.kt` ya tiene `launcherWasForeground`, pero no hay mecanismo en el backend para notificar al agente que debe relanzar el launcher tras una OTA. Se requiere comando `relaunch_launcher` o similar.

---

## 4. Variables de entorno requeridas

### Railway (watcher-backend)

Variables de la pasada de correcciones (todas se leen en `internal/config/config.go`):

| Variable | Valor ejemplo | Obligatoria | Notas |
|----------|--------------|-------------|-------|
| `DATABASE_URL` | `postgresql://...` | Sí | Conexión principal (pooler) |
| `DATABASE_URL_DIRECT` | `postgresql://...` | Sí | Para migraciones goose (sin `-pooler`) |
| `ALLOWED_ORIGINS` | `https://watcher-consola.vercel.app,http://localhost:5173` | **Sí** | Lista de orígenes usada por **CSRF** (solo mutables de `/api/v1/admin/`) y por **CORS**. Debe contener el origen exacto de la consola en Vercel (con esquema y puerto) y, en local, `http://localhost:5173`. Si está vacía, toda petición mutativa del admin recibe 403. |
| `COOKIE_SECURE` | `true` | No | `true` en producción (HTTPS), `false` en dev local HTTP. Controla el atributo `Secure` de la cookie `watcher_session`. |
| `CANARY_GROUP_ID` | `720a25d7-af66-4caa-a8d1-bf38faf8be34` | No | Grupo canario para actualizaciones automáticas CD (se inyecta con `CDService.WithCanaryGroup`). Vacío = sin desvío. |
| `CORS_ORIGIN` | `*` | No | Origen CORS heredado. Se une a `ALLOWED_ORIGINS` para las cabeceras CORS; **`*` nunca se refleja con credenciales** (las respuestas solo llevan `Access-Control-Allow-Origin` si el `Origin` pedido está en la lista). |
| `WATCHER_CD_TOKEN` | `...` | No | Token para endpoint CD (GitHub Actions) |
| `WATCHER_AD_SYNC_TOKEN` | `...` | No | Token para sincronización AD |
| `ADMIN_BOOTSTRAP_USER` | `superadmin` | No | Usuario inicial |
| `ADMIN_BOOTSTRAP_PASS` | `...` | No | Contraseña inicial (cambiar en producción) |

> **IP de cliente (rate limit/auditoría):** `middleware.ClientIP` asume un **proxy de confianza delante** (Cloudflare + el proxy/router de Railway), que es quien escribe `CF-Connecting-IP` / `X-Forwarded-For`. Si el servicio se publicara exponiendo el contenedor directamente, esas cabeceras serían falsificables: mantén siempre el tráfico pasando por el proxy de Railway/Cloudflare.

### Vercel (watcher-console)

| Variable | Valor ejemplo | Obligatoria | Notas |
|----------|--------------|-------------|-------|
| `VITE_API_PROXY_TARGET` | `http://localhost:8080` | Solo local | **Únicamente en desarrollo local** para `vite.config.ts` (`server.proxy` de `/api` y `/public`). **No se usa en Vercel:** allí las rutas se reenvían con los `rewrites` de `vercel.json` (`/api/*` y `/public/*` → Railway), por lo que no hace falta definirla en el entorno de producción. |

Sin más variables: la consola no guarda tokens (cookie `HttpOnly` con `credentials: 'include'`).

---

## 5. Pruebas recomendadas

1. **Subida de APKs (hasta 10 MB) a través de rewrites de Vercel:** Verificar que el proxy de Vercel no corte la conexión ni tenga límites de tamaño inesperados para archivos grandes.
2. **Subida de wallpapers (hasta 10 MB):** Igual que arriba, verificar límites del proxy.
3. **Cookies HttpOnly en Vercel:** Verificar que `SameSite=Strict` y `Secure` funcionen correctamente con el dominio de Vercel y Railway (diferentes dominios).
4. **Rate limiting bajo NAT:** Verificar que múltiples usuarios de una misma oficina (misma IP pública) no se bloqueen entre sí: el límite es por **IP + usuario** (`IP|usuario` en minúsculas), 10 intentos / 5 min por combinación.
5. **Canary group:** Verificar que con `CANARY_GROUP_ID` configurado, las actualizaciones automáticas CD vayan al grupo canario y no a toda la flota.
6. **Alcance CSRF:** Comprobar que `POST /api/v1/enroll`, `POST /api/v1/checkin`, `POST /api/v1/cd/watcher-agent` y `GET /api/v1/stream` funcionan **sin** `X-Watcher-Request`/`Origin`, y que `POST /api/v1/admin/login` devuelve 403 sin ellos (hay pruebas automatizadas en `internal/api/middleware/csrf_test.go`).
7. **CORS:** Verificar que nunca aparece `Access-Control-Allow-Origin: *` junto con `Access-Control-Allow-Credentials: true` y que las respuestas incluyen `Vary: Origin` (`internal/api/middleware/http_test.go`).

---

## 6. Plan de acción para Rebanadas 2–4

### Rebanada 2 — Grupos, Política v6 y Catálogo
- Conectar `GET /admin/groups/{id}` y editor de política v6 con validación Zod usando `schemas/policy.v6.schema.json`.
- ~~Añadir `protectedPackages` a `GET /admin/me` en backend.~~ ✅ Hecho.
- Conectar catálogo APK (listar, subir, asignar a grupos).
- Añadir CodeMirror para edición JSON de política.

### Rebanada 3 — Release Canario, Wallpapers, Enrolamiento
- UI para promover release de canario a producción.
- Conectar wallpapers (listar, subir, asignar a grupos/política).
- Generación de códigos QR de enrolamiento.

### Rebanada 4 — Contactos, Auditoría, Usuarios/Roles
- ~~`GET /api/v1/admin/audit` paginado en backend~~ ✅ Hecho (falta solo la UI en consola).
- Gestión de usuarios y roles (requiere nuevos endpoints en backend).
- Sincronización de contactos AD desde la consola.

---

## 7. Notas sobre WatcherMDM (Android)

- `PolicyEngine.kt` ya implementa todas las claves de política v6 definidas en `schemas/policy.v6.schema.json`.
- `LocalStateStore.kt` ya tiene `launcherWasForeground` y `lastCheckinEpochMs`.
- **No se activa `setScreenCaptureDisabled`** (soporte remoto usa droidVNC-NG bajo demanda).
- Paquetes protegidos en `PolicyEngine.kt` coinciden con la lista requerida para `protectedPackages`.
- Falta: envío de IP Wi-Fi + timestamp en check-in, comando `start_remote_support`, comando `relaunch_launcher`.
