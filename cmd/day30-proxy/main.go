// Command day30-proxy is the server-side gateway for the Day30 hybrid router.
//
// The client (cmd/day30-hybrid) never receives the cloud API key. It points at
// this proxy with a local token, and the proxy adds the real Authorization
// header and any gateway-specific headers before forwarding the request.
//
// The proxy is an OpenAI-compatible pass-through: it forwards /v1/... paths to
// <upstream>/... and streams SSE responses without buffering them.
package main

import (
	"context"
	"crypto/subtle"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

type proxy struct {
	upstream    string
	apiKey      string
	extra       map[string]string
	clientToken string
	http        *http.Client
}

func main() {
	log.SetFlags(log.LstdFlags)
	addr := flag.String("addr", envOr("DAY30_PROXY_ADDR", "127.0.0.1:8090"), "адрес прокси")
	upstream := flag.String("upstream", envOr("DAY30_PROXY_UPSTREAM", os.Getenv("LLM_BASE_URL")), "базовый URL облака, например https://host/v1")
	apiKey := flag.String("upstream-key", os.Getenv("OPENAI_API_KEY"), "ключ облака; хранится только на прокси")
	headers := flag.String("upstream-headers", os.Getenv("LLM_EXTRA_HEADERS"), "доп. заголовки облака: Name: value; Name2: value2")
	clientToken := flag.String("client-token", envOr("DAY30_PROXY_TOKEN", "local-proxy"), "токен клиента; пусто — без проверки (только localhost)")
	headerTimeout := flag.Duration("response-header-timeout", 180*time.Second, "таймаут заголовков ответа облака")
	flag.Parse()

	if strings.TrimSpace(*upstream) == "" {
		log.Fatal("day30-proxy: не задан -upstream или LLM_BASE_URL")
	}
	if strings.TrimSpace(*apiKey) == "" {
		log.Fatal("day30-proxy: не задан -upstream-key или OPENAI_API_KEY")
	}

	p := &proxy{
		upstream:    strings.TrimRight(*upstream, "/"),
		apiKey:      *apiKey,
		extra:       llm.ParseExtraHeaders(*headers),
		clientToken: *clientToken,
		http: &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          100,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   10 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
				ResponseHeaderTimeout: *headerTimeout,
			},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`+"\n")
	})
	mux.Handle("/", p)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Printf("day30-proxy: %s -> %s (client token %s)", *addr, p.upstream, tokenState(*clientToken))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("day30-proxy: %v", err)
	}
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`+"\n")
		return
	}
	if r.URL.Path == "/healthz/upstream" {
		if !p.upstreamReachable(r.Context()) {
			http.Error(w, "proxy: upstream unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`+"\n")
		return
	}
	if !p.authorized(r) {
		http.Error(w, "proxy: unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		http.Error(w, "proxy: method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body := http.MaxBytesReader(w, r.Body, 32<<20)
	target := p.upstream + upstreamPath(r.URL.Path)
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		http.Error(w, "proxy: bad request", http.StatusBadRequest)
		return
	}
	copyHeaders(req.Header, r.Header)
	req.Header.Del("Authorization")
	req.Header.Del("Host")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	for name, value := range p.extra {
		req.Header.Set(name, value)
	}
	if r.ContentLength >= 0 {
		req.ContentLength = r.ContentLength
	}

	resp, err := p.http.Do(req)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		log.Printf("proxy: %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "proxy: upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	n, err := copyFlush(w, resp.Body)
	log.Printf("proxy: %s %s -> %d, %d bytes", r.Method, r.URL.Path, resp.StatusCode, n)
	if err != nil && r.Context().Err() == nil {
		log.Printf("proxy: stream %s: %v", r.URL.Path, err)
	}
}

// upstreamReachable is a cheap TCP probe for the client's auto-recovery. It
// proves that DNS and the route to the real cloud host are back; it does not
// send an API request and does not need the cloud key.
func (p *proxy) upstreamReachable(ctx context.Context) bool {
	u, err := url.Parse(p.upstream)
	if err != nil || u.Hostname() == "" {
		return false
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		default:
			return false
		}
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (p *proxy) authorized(r *http.Request) bool {
	if p.clientToken == "" {
		return true
	}
	got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if got == "" {
		got = strings.TrimSpace(r.Header.Get("X-Proxy-Token"))
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.clientToken)) == 1
}

// upstreamPath maps the client-facing /v1 prefix to the upstream base. The
// client is configured with http://proxy/v1, so /v1/chat/completions becomes
// <upstream>/chat/completions; a client configured without /v1 still works.
func upstreamPath(path string) string {
	if strings.HasPrefix(path, "/v1/") {
		return strings.TrimPrefix(path, "/v1")
	}
	return path
}

func copyHeaders(dst, src http.Header) {
	for name, values := range src {
		if isHopByHop(name) || strings.EqualFold(name, "Authorization") {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}

func isHopByHop(name string) bool {
	switch strings.ToLower(name) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailer", "transfer-encoding", "upgrade":
		return true
	}
	return false
}

// copyFlush forwards bytes as soon as they arrive. The OpenAI streaming
// protocol is SSE, so buffering the whole body would hide the first tokens.
func copyFlush(dst http.ResponseWriter, src io.Reader) (int64, error) {
	flusher, _ := dst.(http.Flusher)
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			total += int64(written)
			if flusher != nil {
				flusher.Flush()
			}
			if writeErr != nil {
				return total, writeErr
			}
			if written != n {
				return total, io.ErrShortWrite
			}
		}
		if readErr == io.EOF {
			return total, nil
		}
		if readErr != nil {
			return total, readErr
		}
	}
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func tokenState(token string) string {
	if token == "" {
		return "выключен"
	}
	return "включён"
}
