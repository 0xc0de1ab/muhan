package main

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

var (
	wsClientIPMu   sync.Mutex
	wsClientIPByEP = map[string]string{}
	wsPendingDials int
	wsDialWaiters  = map[chan struct{}]struct{}{}
)

func notifyWSWaitersLocked() {
	for ch := range wsDialWaiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func isLoopbackEndpoint(endpoint string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(endpoint))
	if err != nil {
		host = strings.TrimSpace(endpoint)
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func registerWSClientIP(localEndpoint, clientIP string) {
	if localEndpoint == "" || clientIP == "" {
		return
	}
	wsClientIPMu.Lock()
	wsClientIPByEP[localEndpoint] = clientIP
	notifyWSWaitersLocked()
	wsClientIPMu.Unlock()
}

func unregisterWSClientIP(localEndpoint string) {
	if localEndpoint == "" {
		return
	}
	wsClientIPMu.Lock()
	delete(wsClientIPByEP, localEndpoint)
	wsClientIPMu.Unlock()
}

func resolveWSClientIP(remoteEndpoint string) (string, bool) {
	if remoteEndpoint == "" {
		return "", false
	}
	wsClientIPMu.Lock()
	if ip, ok := wsClientIPByEP[remoteEndpoint]; ok {
		wsClientIPMu.Unlock()
		return ip, true
	}
	if wsPendingDials <= 0 || !isLoopbackEndpoint(remoteEndpoint) {
		wsClientIPMu.Unlock()
		return "", false
	}
	waitCh := make(chan struct{}, 1)
	wsDialWaiters[waitCh] = struct{}{}
	wsClientIPMu.Unlock()

	defer func() {
		wsClientIPMu.Lock()
		delete(wsDialWaiters, waitCh)
		wsClientIPMu.Unlock()
	}()

	deadline := time.NewTimer(10 * time.Millisecond)
	defer deadline.Stop()
	for {
		select {
		case <-waitCh:
			wsClientIPMu.Lock()
			if ip, ok := wsClientIPByEP[remoteEndpoint]; ok {
				wsClientIPMu.Unlock()
				return ip, true
			}
			pending := wsPendingDials > 0
			wsClientIPMu.Unlock()
			if !pending {
				return "", false
			}
		case <-deadline.C:
			wsClientIPMu.Lock()
			ip, ok := wsClientIPByEP[remoteEndpoint]
			wsClientIPMu.Unlock()
			return ip, ok
		}
	}
}

func extractWSClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	peerIP := net.ParseIP(host)
	isTrustedProxy := strings.EqualFold(host, "localhost") || (peerIP != nil && peerIP.IsLoopback())
	if isTrustedProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			var fallbackLoopback net.IP
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if ip := net.ParseIP(cand); ip != nil {
					if !ip.IsLoopback() {
						return ip.String()
					}
					if fallbackLoopback == nil {
						fallbackLoopback = ip
					}
				}
			}
			if fallbackLoopback != nil {
				return fallbackLoopback.String()
			}
		}
		if xri := strings.Trim(strings.TrimSpace(r.Header.Get("X-Real-IP")), "[]"); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
	}
	if peerIP != nil {
		return peerIP.String()
	}
	return host
}

func startWebSocketProxy(wsListen string, tcpAddr string, stdout io.Writer) *http.Server {
	fmt.Fprintf(stdout, "websocket proxy listening: ws://%s -> tcp://%s\n", wsListen, tcpAddr)

	// C4: 허용된 Origin 목록 구성
	allowedOrigins := wsAllowedOrigins(wsListen)

	wsHandler := websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		clientIP := extractWSClientIP(ws.Request())
		wsClientIPMu.Lock()
		wsPendingDials++
		wsClientIPMu.Unlock()
		tcpConn, err := net.Dial("tcp", tcpAddr)
		if err != nil {
			wsClientIPMu.Lock()
			wsPendingDials--
			notifyWSWaitersLocked()
			wsClientIPMu.Unlock()
			slog.Error(fmt.Sprintf("WS Proxy dial error: %v", err))
			return
		}
		localEP := ""
		if tcpConn.LocalAddr() != nil {
			localEP = tcpConn.LocalAddr().String()
		}
		wsClientIPMu.Lock()
		if localEP != "" && clientIP != "" {
			wsClientIPByEP[localEP] = clientIP
		}
		wsPendingDials--
		notifyWSWaitersLocked()
		wsClientIPMu.Unlock()
		defer tcpConn.Close()
		defer unregisterWSClientIP(localEP)

		errCh := make(chan error, 2)
		go func() {
			_, err := io.Copy(ws, tcpConn)
			errCh <- err
		}()
		go func() {
			_, err := io.Copy(tcpConn, ws)
			errCh <- err
		}()

		<-errCh
	})

	// C4: Origin 검증 래퍼
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !wsOriginAllowed(origin, allowedOrigins) {
			slog.Warn(fmt.Sprintf("WS Proxy rejected origin: %s", origin))
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		wsHandler.ServeHTTP(w, r)
	})

	httpServer := &http.Server{
		Addr:              wsListen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error(fmt.Sprintf("WS Proxy HTTP server error: %v", err))
		}
	}()
	return httpServer
}

func normalizeAllowedOriginHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		return strings.ToLower(strings.Trim(host, "[]"))
	}
	return strings.ToLower(strings.Trim(raw, "[]"))
}

func wsAllowedOrigins(wsListen string) map[string]bool {
	origins := map[string]bool{
		"localhost": true,
		"127.0.0.1": true,
		"::1":       true,
	}
	// wsListen 주소에서 호스트 추출
	if host, _, err := net.SplitHostPort(wsListen); err == nil {
		host = strings.ToLower(strings.Trim(host, "[]"))
		if host != "" && host != "0.0.0.0" && host != "::" {
			origins[host] = true
		}
	}
	// 환경변수로 추가 Origin 허용
	if extra := os.Getenv("MUHAN_WS_ALLOWED_ORIGINS"); extra != "" {
		for _, o := range strings.Split(extra, ",") {
			if host := normalizeAllowedOriginHost(o); host != "" {
				origins[host] = true
			}
		}
	}
	return origins
}

func wsOriginAllowed(origin string, allowed map[string]bool) bool {
	if origin == "" {
		return true // 비브라우저 클라이언트 허용
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	return host != "" && allowed[host]
}
