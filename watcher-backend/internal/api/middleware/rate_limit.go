package middleware

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// sweepInterval es la cadencia mínima con la que se purgan las entradas
// vencidas de RateLimiterLogin.entries (evita crecimiento ilimitado de memoria
// cuando llegan claves nuevas que nunca se repiten, p. ej. un ataque de
// usernames distintos desde muchas IPs).
const sweepInterval = time.Minute

// loginAttempt registra un intento de autenticación.
type loginAttempt struct {
	count     int
	firstSeen time.Time
}

// RateLimiterLogin implementa un rate limiter simple por clave.
// La clave la arma LoginKey (IP + usuario); se usa solo en
// POST /api/v1/admin/login para evitar fuerza bruta.
type RateLimiterLogin struct {
	mu        sync.Mutex
	entries   map[string]*loginAttempt
	window    time.Duration
	max       int
	lastSweep time.Time
}

func NewRateLimiterLogin(window time.Duration, max int) *RateLimiterLogin {
	return &RateLimiterLogin{
		entries: make(map[string]*loginAttempt),
		window:  window,
		max:     max,
	}
}

// LoginKey arma la clave de rate limiting: IP + usuario normalizado en
// minúsculas. Limitar solo por IP bloquearía a TODA una oficina que sale a
// Internet con la misma IP pública (NAT); por IP + usuario cada combinación
// tiene su propia ventana de intentos.
func LoginKey(ip, username string) string {
	return ip + "|" + strings.ToLower(strings.TrimSpace(username))
}

// Allow registra un intento para key y devuelve false cuando se supera el
// máximo de intentos dentro de la ventana.
func (rl *RateLimiterLogin) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	rl.sweep(now)

	att, ok := rl.entries[key]
	if !ok {
		rl.entries[key] = &loginAttempt{count: 1, firstSeen: now}
		return true
	}

	if now.Sub(att.firstSeen) > rl.window {
		att.count = 1
		att.firstSeen = now
		return true
	}

	att.count++
	return att.count <= rl.max
}

// Reset borra la clave. Se invoca tras un login CORRECTO para que un usuario
// legítimo que por fin acierta la contraseña no arrastre el contador de sus
// intentos fallidos hacia el siguiente intento.
func (rl *RateLimiterLogin) Reset(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.entries, key)
}

// sweep elimina las entradas cuya ventana ya venció. Como cada entrada solo
// se consulta al volver a usar su clave, borrarla es equivalente a reiniciarla,
// pero evita que el mapa crezca sin límite. Corre dentro del lock y como máximo
// una vez por sweepInterval.
func (rl *RateLimiterLogin) sweep(now time.Time) {
	if !rl.lastSweep.IsZero() && now.Sub(rl.lastSweep) < sweepInterval {
		return
	}
	rl.lastSweep = now
	for k, att := range rl.entries {
		if now.Sub(att.firstSeen) > rl.window {
			delete(rl.entries, k)
		}
	}
}

// ClientIP extrae la IP del cliente para rate limiting y auditoría.
//
// Asume un proxy de confianza DELANTE del backend (en producción: Cloudflare
// + el router de Railway), es decir, la conexión TCP real del cliente termina
// en el proxy y solo él puede escribir de forma fiable estas cabeceras:
//
//   - CF-Connecting-IP: la fija Cloudflare a la IP real del cliente; el valor
//     que envíe el navegador lo sustituye Cloudflare, así que no es
//     suplantable desde Internet.
//   - X-Forwarded-For: se toma la PRIMERA entrada (la más cercana al cliente)
//     y solo si parsea como IP; si la cadena es ilegible se ignora la cabecera
//     y se cae a r.RemoteAddr.
//
// IMPORTANTE: si el contenedor se expusiera SIN ese proxy delante, cualquier
// cliente podría fabricar ambas cabeceras para saltarse el rate limiting o
// ensuciar la auditoría. Por eso en Railway el servicio debe seguir detrás de
// su proxy/Cloudflare (no exponer el puerto directamente). Como respaldo, si
// no hay cabeceras se usa la IP de conexión directa (r.RemoteAddr).
func ClientIP(r *http.Request) string {
	if ip := firstHopIP(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if ip := firstHopIP(r.Header.Get("X-Forwarded-For")); ip != "" {
		return ip
	}
	return RemoteAddrIP(r)
}

// firstHopIP devuelve la primera entrada de la cabecera si es una IP válida
// (admite el formato "ip:puerto" que añaden algunos proxies); si la primera
// entrada no es una IP, devuelve "" y se ignora toda la cabecera.
func firstHopIP(header string) string {
	first, _, _ := strings.Cut(header, ",")
	first = strings.TrimSpace(first)
	if host, _, err := net.SplitHostPort(first); err == nil {
		first = host
	}
	if net.ParseIP(first) == nil {
		return ""
	}
	return first
}

// RemoteAddrIP devuelve la IP de la conexión directa (sin cabeceras).
func RemoteAddrIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
