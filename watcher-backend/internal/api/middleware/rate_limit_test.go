package middleware

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestLoginKeyNormalizesUser(t *testing.T) {
	got := LoginKey("203.0.113.9", "  SuperAdmin ")
	want := "203.0.113.9|superadmin"
	if got != want {
		t.Errorf("LoginKey = %q, want %q", got, want)
	}
	// La misma IP con usuarios distintos NO comparte contador (NAT de oficina).
	if LoginKey("203.0.113.9", "ana") == LoginKey("203.0.113.9", "luis") {
		t.Error("usuarios distintos desde la misma IP deben tener claves distintas")
	}
}

func TestRateLimiterAllowAndLimit(t *testing.T) {
	rl := NewRateLimiterLogin(time.Minute, 3)
	key := LoginKey("198.51.100.7", "admin")

	for i := 1; i <= 3; i++ {
		if !rl.Allow(key) {
			t.Fatalf("intento %d debería estar permitido", i)
		}
	}
	if rl.Allow(key) {
		t.Error("4º intento dentro de la ventana debería bloquearse")
	}

	// Otra clave (otro usuario o IP) sigue teniendo sus propios intentos.
	if !rl.Allow(LoginKey("198.51.100.7", "otro")) {
		t.Error("otro usuario desde la misma IP no debería estar bloqueado")
	}

	// Tras un login correcto el contador se limpia.
	rl.Reset(key)
	if !rl.Allow(key) {
		t.Error("tras Reset debería permitirse de nuevo")
	}
}

func TestRateLimiterWindowExpires(t *testing.T) {
	rl := NewRateLimiterLogin(20*time.Millisecond, 2)
	key := LoginKey("198.51.100.8", "admin")

	if !rl.Allow(key) || !rl.Allow(key) || rl.Allow(key) {
		t.Fatal("los dos primeros intentos deben pasar y el tercero no")
	}
	time.Sleep(40 * time.Millisecond)
	if !rl.Allow(key) {
		t.Error("vencida la ventana debería permitirse de nuevo")
	}
}

func TestRateLimiterSweepsExpiredEntries(t *testing.T) {
	rl := NewRateLimiterLogin(time.Millisecond, 3)
	rl.Allow(LoginKey("198.51.100.9", "uno"))

	// Fuerza que el próximo Allow ejecute la barrida (lastSweep antiguo).
	rl.mu.Lock()
	rl.lastSweep = time.Now().Add(-2 * sweepInterval)
	rl.mu.Unlock()
	time.Sleep(3 * time.Millisecond) // la ventana de "uno" queda vencida

	rl.Allow(LoginKey("198.51.100.9", "dos"))

	rl.mu.Lock()
	defer rl.mu.Unlock()
	if len(rl.entries) != 1 {
		t.Errorf("entries = %d, quiere 1 (la vencida debió barrerse)", len(rl.entries))
	}
	if _, ok := rl.entries[LoginKey("198.51.100.9", "uno")]; ok {
		t.Error("la entrada vencida no debería quedar en el mapa")
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       string
	}{
		{"conexión directa", "192.0.2.55:44321", nil, "192.0.2.55"},
		{"CF-Connecting-IP", "10.0.0.2:1024", map[string]string{"CF-Connecting-IP": "198.51.100.20"}, "198.51.100.20"},
		{"X-Forwarded-For primera entrada", "10.0.0.2:1024",
			map[string]string{"X-Forwarded-For": "198.51.100.21, 10.1.1.1, 10.1.1.2"}, "198.51.100.21"},
		{"cabecera falsa que no parsea como IP", "10.0.0.2:1024",
			map[string]string{"X-Forwarded-For": "no-es-ip"}, "10.0.0.2"},
		{"IPv6 directa", "[2001:db8::1]:9999", nil, "2001:db8::1"},
		{"CF gana sobre XFF", "10.0.0.2:1024",
			map[string]string{"CF-Connecting-IP": "198.51.100.30", "X-Forwarded-For": "198.51.100.31"}, "198.51.100.30"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/admin/login", nil)
			req.RemoteAddr = c.remoteAddr
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			if got := ClientIP(req); got != c.want {
				t.Errorf("ClientIP = %q, want %q", got, c.want)
			}
		})
	}
}
