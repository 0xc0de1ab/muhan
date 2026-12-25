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

const (
	defaultMaxWSConns = 256
	wsDialTimeout     = 5 * time.Second
)

func parseTrustedProxyCIDRs(raw string) []*net.IPNet {
	var nets []*net.IPNet
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, ipNet, err := net.ParseCIDR(entry); err == nil {
				nets = append(nets, ipNet)
			}
			continue
		}
		if ip := net.ParseIP(strings.Trim(entry, "[]")); ip != nil {
			bits := 128
			if ip4 := ip.To4(); ip4 != nil {
				ip = ip4
				bits = 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return nets
}

func isTrustedProxyPeer(host string, peerIP net.IP, extraTrusted []*net.IPNet) bool {
	if strings.EqualFold(host, "localhost") || (peerIP != nil && peerIP.IsLoopback()) {
		return true
	}
	if peerIP == nil {
		return false
	}
	for _, cidr := range extraTrusted {
		if cidr.Contains(peerIP) {
			return true
		}
	}
	return false
}

func extractWSClientIP(r *http.Request) string {
	return extractWSClientIPWithTrusted(r, parseTrustedProxyCIDRs(os.Getenv("MUHAN_TRUSTED_PROXIES")))
}

func extractWSClientIPWithTrusted(r *http.Request, extraTrusted []*net.IPNet) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	peerIP := net.ParseIP(host)
	isTrustedProxy := isTrustedProxyPeer(host, peerIP, extraTrusted)
	if isTrustedProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			var fallbackTrusted net.IP
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if ip := net.ParseIP(cand); ip != nil {
					if !isTrustedProxyPeer(cand, ip, extraTrusted) {
						return ip.String()
					}
					if fallbackTrusted == nil {
						fallbackTrusted = ip
					}
				}
			}
			if fallbackTrusted != nil {
				return fallbackTrusted.String()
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

// telnetIACFilter strips Telnet IAC control sequences (such as RFC 857 ECHO
// negotiation 0xff 0xfb/0xfc 0x01) from the TCP->WebSocket stream so browser
// WebUI terminals never display raw control bytes (#24).
type telnetIACFilter struct {
	state uint8 // 0=normal, 1=saw IAC, 2=expect option byte after WILL/WONT/DO/DONT
}

func (f *telnetIACFilter) filter(src []byte) []byte {
	out := make([]byte, 0, len(src))
	for _, b := range src {
		switch f.state {
		case 0:
			if b == 0xff {
				f.state = 1
			} else {
				out = append(out, b)
			}
		case 1:
			switch b {
			case 0xff:
				out = append(out, 0xff)
				f.state = 0
			case 0xfb, 0xfc, 0xfd, 0xfe: // WILL, WONT, DO, DONT -> 1 option byte follows
				f.state = 2
			default:
				f.state = 0
			}
		case 2:
			f.state = 0
		}
	}
	return out
}

func copyTCPToWSStripIAC(ws io.Writer, tcp io.Reader) error {
	buf := make([]byte, 4096)
	var filter telnetIACFilter
	for {
		n, err := tcp.Read(buf)
		if n > 0 {
			cleaned := filter.filter(buf[:n])
			if len(cleaned) > 0 {
				if _, werr := ws.Write(cleaned); werr != nil {
					return werr
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func newWebSocketProxyHandler(wsListen string, tcpAddr string, maxConns int) http.Handler {
	allowedOrigins := wsAllowedOrigins(wsListen)
	if maxConns <= 0 {
		maxConns = defaultMaxWSConns
	}
	connSem := make(chan struct{}, maxConns)

	wsHandler := websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		clientIP := extractWSClientIP(ws.Request())
		wsClientIPMu.Lock()
		wsPendingDials++
		wsClientIPMu.Unlock()
		tcpConn, err := net.DialTimeout("tcp", tcpAddr, wsDialTimeout)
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
			errCh <- copyTCPToWSStripIAC(ws, tcpConn)
		}()
		go func() {
			_, err := io.Copy(tcpConn, ws)
			errCh <- err
		}()

		<-errCh
		// Tear down both sides so the second copy goroutine exits promptly (#27).
		_ = tcpConn.Close()
		_ = ws.Close()
		<-errCh
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !wsOriginAllowed(origin, allowedOrigins) {
			slog.Warn(fmt.Sprintf("WS Proxy rejected origin: %s", origin))
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		// #27: bound concurrent WebSocket proxy connections to prevent FD/goroutine DoS.
		select {
		case connSem <- struct{}{}:
			defer func() { <-connSem }()
		default:
			slog.Warn(fmt.Sprintf("WS Proxy rejected: max connections (%d) reached from %s", maxConns, r.RemoteAddr))
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
			return
		}
		wsHandler.ServeHTTP(w, r)
	})
}

func startWebSocketProxy(wsListen string, tcpAddr string, stdout io.Writer) *http.Server {
	fmt.Fprintf(stdout, "websocket proxy listening: ws://%s -> tcp://%s\n", wsListen, tcpAddr)

	handler := newWebSocketProxyHandler(wsListen, tcpAddr, defaultMaxWSConns)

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
