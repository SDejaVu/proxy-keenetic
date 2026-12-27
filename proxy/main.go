package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/net/idna"
)

const Version = "1.2.0"

//go:embed ui.html
var uiHTML []byte

//go:embed favicon.svg
var faviconSVG []byte

//go:embed favicon.ico
var faviconICO []byte

//go:embed favicon-32.png
var favicon32 []byte

//go:embed favicon-64.png
var favicon64 []byte

//go:embed favicon-256.png
var favicon256 []byte

//go:embed apple-touch-icon.png
var favicon180 []byte

type ClientConfig struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Server    string `json:"server"`
	Port      int    `json:"port"`
	API       string `json:"api"`
	CA        string `json:"ca"`
	Cert      string `json:"cert"`
	Key       string `json:"key"`
	Auth      string `json:"auth,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	Insecure  bool   `json:"insecure,omitempty"`
	LocalPort int    `json:"local_port"`
}

func normalizeAuth(cfg *ClientConfig) {
	cfg.Auth = strings.ToLower(strings.TrimSpace(cfg.Auth))
	if cfg.Auth == "" {
		if strings.TrimSpace(cfg.Cert) != "" || strings.TrimSpace(cfg.Key) != "" {
			cfg.Auth = "cert"
		} else {
			cfg.Auth = "password"
		}
	}
	cfg.Protocol = strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if cfg.Protocol == "" {
		if cfg.Auth == "cert" {
			cfg.Protocol = "https"
		} else {
			cfg.Protocol = "http"
		}
	}
}

func parseConfig(buf []byte) (*ClientConfig, error) {
	var c ClientConfig
	if err := json.Unmarshal(buf, &c); err != nil {
		return nil, err
	}
	normalizeAuth(&c)
	if c.Server == "" || c.Port == 0 {
		return nil, errors.New("неполные настройки")
	}
	switch c.Auth {
	case "cert":
		if c.Cert == "" || c.Key == "" || c.CA == "" {
			return nil, errors.New("неполные настройки")
		}
	case "password":
		if c.Username == "" || c.Password == "" {
			return nil, errors.New("неполные настройки")
		}
		if c.Protocol != "http" && c.Protocol != "https" {
			return nil, errors.New("неизвестный протокол")
		}
		if c.Protocol == "https" && !c.Insecure && c.CA == "" {
			return nil, errors.New("неполные настройки")
		}
	case "none":
		if c.Protocol != "http" && c.Protocol != "https" {
			return nil, errors.New("неизвестный протокол")
		}
		if c.Protocol == "https" && !c.Insecure && c.CA == "" {
			return nil, errors.New("неполные настройки")
		}
	default:
		return nil, errors.New("неизвестный тип авторизации")
	}
	if c.API == "" {
		c.API = "proxy-api.invalid"
	}
	if c.LocalPort == 0 {
		c.LocalPort = 13128
	}
	if c.Title == "" {
		c.Title = "Прокси " + c.Server
	}
	if c.Name == "" {
		c.Name = "router"
	}
	return &c, nil
}

func configDir() string {
	if d := os.Getenv("PROXY_DIR"); d != "" {
		return d
	}
	if os.Geteuid() == 0 {
		if _, err := os.Stat("/opt/etc"); err == nil {
			return "/opt/etc/proxy"
		}
		return "/etc/proxy"
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "proxy")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "proxy")
}

func loadClientConfigFile() (*ClientConfig, error) {
	b, err := os.ReadFile(filepath.Join(configDir(), "client.json"))
	if err != nil {
		return nil, err
	}
	return parseConfig(b)
}

type Settings struct {
	Enabled           bool     `json:"enabled"`
	Failsafe          bool     `json:"failsafe"`
	Personal          []string `json:"personal"`
	Shared            []string `json:"shared"`
	PersonalForce     []string `json:"personal_force"`
	SharedForce       []string `json:"shared_force"`
	SharedEdited      bool     `json:"shared_edited,omitempty"`
	SharedForceEdited bool     `json:"shared_force_edited,omitempty"`
	Token             string   `json:"token"`
	UIPort            int      `json:"ui_port"`
	UIBind            string   `json:"ui_bind,omitempty"`
}

type Store struct {
	mu   sync.Mutex
	path string
	S    Settings
}

func randToken() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st := &Store{path: filepath.Join(dir, "settings.json")}
	st.S = Settings{Enabled: true, Failsafe: true}
	if b, err := os.ReadFile(st.path); err == nil {
		_ = json.Unmarshal(b, &st.S)
	}
	if st.S.Token == "" {
		st.S.Token = randToken()
	}
	return st, st.save()
}

func (st *Store) save() error {
	b, _ := json.MarshalIndent(st.S, "", "  ")
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

func (st *Store) Update(fn func(s *Settings)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	fn(&st.S)
	_ = st.save()
}

func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.S
	s.Personal = append([]string(nil), st.S.Personal...)
	s.Shared = append([]string(nil), st.S.Shared...)
	s.PersonalForce = append([]string(nil), st.S.PersonalForce...)
	s.SharedForce = append([]string(nil), st.S.SharedForce...)
	return s
}

var privateNets = mustNets("127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"169.254.0.0/16", "100.64.0.0/10", "::1/128", "fc00::/7", "fe80::/10")

func mustNets(list ...string) []*net.IPNet {
	var r []*net.IPNet
	for _, s := range list {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			panic(err)
		}
		r = append(r, n)
	}
	return r
}

type entry struct {
	kind  string
	value string
	net   *net.IPNet
}

func parseEntry(raw string) (*entry, error) {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "#"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return nil, nil
	}
	s = strings.ToLower(s)
	for _, p := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	if _, n, err := net.ParseCIDR(s); err == nil {
		return &entry{kind: "cidr", value: n.String(), net: n}, nil
	}
	if i := strings.IndexAny(s, "/?"); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.Trim(s, "[]")
	if ip := net.ParseIP(s); ip != nil {
		return &entry{kind: "ip", value: ip.String()}, nil
	}
	kind := "domain"
	if strings.HasPrefix(s, "*.") {
		kind, s = "suffix", s[2:]
	} else if strings.HasPrefix(s, ".") {
		kind, s = "suffix", s[1:]
	}
	s = strings.TrimSuffix(s, ".")
	ascii, err := idna.Lookup.ToASCII(s)
	if err != nil {
		return nil, fmt.Errorf("непонятная запись: %s", strings.TrimSpace(raw))
	}
	s = ascii
	if !validDomain(s) {
		return nil, fmt.Errorf("непонятная запись: %s", strings.TrimSpace(raw))
	}
	return &entry{kind: kind, value: s}, nil
}

func validDomain(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

func cleanList(lines []string) ([]string, []string) {
	var ok, bad []string
	seen := map[string]bool{}
	for _, l := range lines {
		e, err := parseEntry(l)
		if err != nil {
			bad = append(bad, strings.TrimSpace(l))
			continue
		}
		if e == nil {
			continue
		}
		v := e.value
		if e.kind == "suffix" {
			v = "*." + v
		}
		if !seen[v] {
			seen[v] = true
			ok = append(ok, v)
		}
	}
	return ok, bad
}

func toDisplay(e string) string {
	if !strings.Contains(e, "xn--") {
		return e
	}
	labels := strings.Split(e, ".")
	for i, label := range labels {
		if strings.HasPrefix(label, "xn--") {
			if u, err := idna.Lookup.ToUnicode(label); err == nil {
				labels[i] = u
			}
		}
	}
	return strings.Join(labels, ".")
}

func displayList(list []string) []string {
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, toDisplay(x))
	}
	return out
}

type Matcher struct {
	exact    map[string]bool
	suffix   []string
	nets     []*net.IPNet
	resolved sync.Map
}

func newMatcher(lists ...[]string) *Matcher {
	m := &Matcher{exact: map[string]bool{}}
	var domains []string
	for _, list := range lists {
		for _, l := range list {
			e, err := parseEntry(l)
			if err != nil || e == nil {
				continue
			}
			switch e.kind {
			case "domain":
				m.exact[e.value] = true
				m.suffix = append(m.suffix, "."+e.value)
				domains = append(domains, e.value)
			case "suffix":
				m.suffix = append(m.suffix, "."+e.value)
				if strings.Contains(e.value, ".") {
					domains = append(domains, e.value)
				}
			case "ip":
				ip := net.ParseIP(e.value)
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				m.nets = append(m.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			case "cidr":
				m.nets = append(m.nets, e.net)
			}
		}
	}
	m.resolveDomains(domains)
	return m
}

func (m *Matcher) resolveDomains(domains []string) {
	if len(domains) == 0 {
		return
	}
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for _, raw := range domains {
		d := strings.TrimSpace(strings.ToLower(raw))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		wg.Add(1)
		go func(domain string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, domain)
			if err != nil {
				return
			}
			for _, a := range addrs {
				if ip4 := a.IP.To4(); ip4 != nil {
					m.resolved.Store(ip4.String(), true)
				}
			}
		}(d)
	}
	wg.Wait()
}

func (m *Matcher) Direct(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if ip := net.ParseIP(h); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			if _, ok := m.resolved.Load(ip4.String()); ok {
				return true
			}
		}
		for _, n := range privateNets {
			if n.Contains(ip) {
				return true
			}
		}
		for _, n := range m.nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	if h == "localhost" || !strings.Contains(h, ".") || strings.HasSuffix(h, ".local") {
		return true
	}
	if m.exact[h] {
		return true
	}
	for _, s := range m.suffix {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

func (m *Matcher) listed(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if ip := net.ParseIP(h); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			if _, ok := m.resolved.Load(ip4.String()); ok {
				return true
			}
		}
		for _, n := range m.nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	if m.exact[h] {
		return true
	}
	for _, s := range m.suffix {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

type Router struct {
	direct *Matcher
	force  *Matcher
}

func newRouter(direct, force []string) *Router {
	return &Router{direct: newMatcher(direct), force: newMatcher(force)}
}

func (r *Router) Direct(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() || h == "localhost" {
		return true
	}
	if r.force.listed(h) {
		return false
	}
	return r.direct.Direct(h)
}

type Link int

const (
	LinkUnknown Link = iota
	LinkOK
	LinkDown
	LinkDenied
)

type App struct {
	cfg    *ClientConfig
	store  *Store
	tls    *tls.Config
	upAddr string
	useTLS bool

	upTr, directTr *http.Transport
	matcher        atomic.Pointer[Router]

	mu       sync.Mutex
	link     Link
	fails    int
	lastErr  string
	lastOK   time.Time
	lastTry  time.Time
	sysOn    bool
	wake     chan struct{}
	OnChange func()
	listenAt string
}

func newApp(cfg *ClientConfig, store *Store) (*App, error) {
	normalizeAuth(cfg)
	a := &App{cfg: cfg, store: store, wake: make(chan struct{}, 1)}
	a.upAddr = net.JoinHostPort(cfg.Server, strconv.Itoa(cfg.Port))
	a.useTLS = !(cfg.Auth != "cert" && cfg.Protocol == "http")
	if a.useTLS {
		var certs []tls.Certificate
		if cfg.Auth == "cert" {
			cert, err := tls.X509KeyPair([]byte(cfg.Cert), []byte(cfg.Key))
			if err != nil {
				return nil, fmt.Errorf("сертификат клиента повреждён: %w", err)
			}
			certs = []tls.Certificate{cert}
		}
		var pool *x509.CertPool
		if strings.TrimSpace(cfg.CA) != "" {
			pool = x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(cfg.CA)) {
				return nil, errors.New("сертификат CA повреждён")
			}
		}
		tc := &tls.Config{Certificates: certs, MinVersion: tls.VersionTLS12, ServerName: cfg.Server}
		if cfg.Insecure {
			tc.InsecureSkipVerify = true
		} else if cfg.Auth == "cert" || pool != nil {
			if pool == nil {
				return nil, errors.New("сертификат CA повреждён")
			}
			tc.InsecureSkipVerify = true
			tc.VerifyConnection = func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("сервер не прислал сертификат")
				}
				inter := x509.NewCertPool()
				for _, c := range cs.PeerCertificates[1:] {
					inter.AddCert(c)
				}
				_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, Intermediates: inter,
					KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
				if err != nil {
					return fmt.Errorf("сертификат сервера не подписан нашим CA: %w", err)
				}
				return nil
			}
		}
		a.tls = tc
	}
	proxyURL := &url.URL{Scheme: "http", Host: a.upAddr}
	if cfg.Auth == "password" {
		proxyURL.User = url.UserPassword(cfg.Username, cfg.Password)
	}
	a.upTr = &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil },
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return a.dialUpstream(ctx)
		},
		MaxIdleConns: 32, IdleConnTimeout: 50 * time.Second, ResponseHeaderTimeout: 90 * time.Second,
	}
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	a.directTr = &http.Transport{DialContext: d.DialContext, MaxIdleConns: 32, IdleConnTimeout: 50 * time.Second}
	a.rebuildMatcher()
	return a, nil
}

func (a *App) rebuildMatcher() {
	s := a.store.Get()
	a.matcher.Store(newRouter(
		append(append([]string{}, s.Shared...), s.Personal...),
		append(append([]string{}, s.SharedForce...), s.PersonalForce...),
	))
}

func (a *App) dialUpstream(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", a.upAddr)
	if err != nil {
		return nil, err
	}
	if !a.useTLS {
		return raw, nil
	}
	tc := tls.Client(raw, a.tls)
	hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		raw.Close()
		return nil, err
	}
	return tc, nil
}

func (a *App) useProxy(host string) bool {
	if a.matcher.Load().Direct(host) {
		return false
	}
	s := a.store.Get()
	a.mu.Lock()
	link := a.link
	a.mu.Unlock()
	if !s.Enabled || link == LinkDenied || (s.Failsafe && link == LinkDown) {
		return false
	}
	return true
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		a.handleConnect(w, r)
		return
	}
	if !r.URL.IsAbs() || r.URL.Host == "" {
		http.Error(w, "Это локальный прокси "+a.cfg.Title+".", http.StatusBadRequest)
		return
	}
	var tr http.RoundTripper = a.directTr
	if a.useProxy(r.URL.Hostname()) {
		tr = watchTransport{a}
	}
	rp := &httputil.ReverseProxy{
		Director:      func(o *http.Request) { o.Header["X-Forwarded-For"] = nil },
		Transport:     tr,
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "Прокси не смог открыть адрес: "+err.Error(), http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}

func (a *App) handleConnect(w http.ResponseWriter, r *http.Request) {
	target := r.Host
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host, target = target, net.JoinHostPort(target, "443")
	}
	var up net.Conn
	var upR io.Reader
	if a.useProxy(host) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		tc, err := a.dialUpstream(ctx)
		cancel()
		if err != nil {
			a.noteNetErr(err)
			http.Error(w, "Нет связи с прокси-сервером", http.StatusBadGateway)
			return
		}
		_ = tc.SetDeadline(time.Now().Add(30 * time.Second))
		if a.cfg.Auth == "password" {
			cred := base64.StdEncoding.EncodeToString([]byte(a.cfg.Username + ":" + a.cfg.Password))
			_, _ = fmt.Fprintf(tc, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: Basic %s\r\n\r\n", target, target, cred)
		} else {
			_, _ = fmt.Fprintf(tc, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		}
		br := bufio.NewReader(tc)
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil {
			tc.Close()
			http.Error(w, "Прокси-сервер не ответил", http.StatusBadGateway)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			tc.Close()
			if strings.Contains(resp.Header.Get("X-Squid-Error"), "ACCESS_DENIED") {
				a.kick()
			}
			http.Error(w, "Прокси-сервер отказал: "+resp.Status, resp.StatusCode)
			return
		}
		_ = tc.SetDeadline(time.Time{})
		up, upR = tc, br
	} else {
		c, err := net.DialTimeout("tcp", target, 15*time.Second)
		if err != nil {
			http.Error(w, "Не удалось подключиться напрямую: "+err.Error(), http.StatusBadGateway)
			return
		}
		up, upR = c, c
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "hijack", http.StatusInternalServerError)
		return
	}
	cc, rw, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	if _, err := cc.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		cc.Close()
		up.Close()
		return
	}
	pipe(cc, rw.Reader, up, upR)
}

type watchTransport struct{ a *App }

func (w watchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := w.a.upTr.RoundTrip(r)
	if err != nil {
		w.a.noteNetErr(err)
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden && strings.Contains(resp.Header.Get("X-Squid-Error"), "ACCESS_DENIED") {
		w.a.kick()
	}
	return resp, nil
}

func pipe(a net.Conn, ar io.Reader, b net.Conn, br io.Reader) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(b, ar); closeWrite(b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(a, br); closeWrite(a); done <- struct{}{} }()
	<-done
	t := time.NewTimer(30 * time.Second)
	select {
	case <-done:
	case <-t.C:
	}
	t.Stop()
	a.Close()
	b.Close()
}

func closeWrite(c net.Conn) {
	switch v := c.(type) {
	case *net.TCPConn:
		_ = v.CloseWrite()
	case *tls.Conn:
		_ = v.CloseWrite()
	default:
		_ = c.Close()
	}
}

func (a *App) kick() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func isDenied(err error) bool {
	var ae tls.AlertError
	if errors.As(err, &ae) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "remote error: tls") || strings.Contains(s, "не подписан нашим CA")
}

func (a *App) noteNetErr(err error) {
	a.mu.Lock()
	a.lastErr = err.Error()
	a.mu.Unlock()
	a.kick()
}

type hbReply struct {
	Bypass   []string `json:"bypass"`
	Force    []string `json:"force"`
	Interval int      `json:"interval"`
}

func (a *App) heartbeat() (Link, int, string) {
	s := a.store.Get()
	a.mu.Lock()
	sysOn := a.sysOn
	a.mu.Unlock()
	pc, _ := os.Hostname()
	q := url.Values{"v": {Version}, "on": {b2s(s.Enabled)}, "sys": {b2s(sysOn)}, "pc": {pc}, "os": {"linux"}}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+a.cfg.API+"/proxy-api/hb?"+q.Encode(), nil)
	req.Header.Set("User-Agent", "proxy/"+Version)
	resp, err := a.upTr.RoundTrip(req)
	if err != nil {
		if isDenied(err) {
			return LinkDenied, 0, "Сервер не принял сертификат: " + err.Error()
		}
		return LinkDown, 0, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return LinkDenied, 0, "Прокси требует логин и пароль"
	}
	if resp.StatusCode == http.StatusForbidden && strings.Contains(resp.Header.Get("X-Squid-Error"), "ACCESS_DENIED") {
		return LinkDenied, 0, "Доступ закрыт администратором"
	}
	interval := 0
	if resp.StatusCode == http.StatusOK {
		var r hbReply
		if json.Unmarshal(body, &r) == nil {
			if r.Bypass != nil {
				ok, _ := cleanList(r.Bypass)
				a.store.Update(func(s *Settings) {
					if !s.SharedEdited {
						s.Shared = ok
					}
				})
			}
			if r.Force != nil {
				ok, _ := cleanList(r.Force)
				a.store.Update(func(s *Settings) {
					if !s.SharedForceEdited {
						s.SharedForce = ok
					}
				})
			}
			a.rebuildMatcher()
			interval = r.Interval
		}
	}
	return LinkOK, interval, ""
}

func b2s(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (a *App) monitor(stop <-chan struct{}) {
	for {
		link, interval, msg := a.heartbeat()
		a.mu.Lock()
		a.lastTry = time.Now()
		switch link {
		case LinkOK:
			a.fails, a.link, a.lastOK, a.lastErr = 0, LinkOK, time.Now(), ""
		case LinkDenied:
			a.fails, a.link, a.lastErr = 0, LinkDenied, msg
		default:
			a.fails++
			a.lastErr = msg
			if a.fails >= 2 || a.link == LinkUnknown {
				a.link = LinkDown
			}
		}
		cur, fails := a.link, a.fails
		a.mu.Unlock()
		a.apply()
		wait := 60 * time.Second
		if interval >= 15 && interval <= 600 {
			wait = time.Duration(interval) * time.Second
		}
		if cur != LinkOK {
			wait = 15 * time.Second
		}
		if fails > 0 {
			wait = 10 * time.Second
		}
		t := time.NewTimer(wait)
		select {
		case <-stop:
			t.Stop()
			return
		case <-a.wake:
			t.Stop()
			time.Sleep(time.Second)
		case <-t.C:
		}
	}
}

func (a *App) apply() {
	s := a.store.Get()
	a.mu.Lock()
	link := a.link
	want := s.Enabled && link != LinkDenied && link != LinkUnknown && !(s.Failsafe && link == LinkDown)
	changed := a.sysOn != want
	a.sysOn = want
	fn := a.OnChange
	a.mu.Unlock()
	if changed {
		a.kick()
	}
	if fn != nil {
		fn()
	}
}

func (a *App) SetEnabled(on bool) {
	a.store.Update(func(s *Settings) { s.Enabled = on })
	a.mu.Lock()
	if on && a.link != LinkOK {
		a.link = LinkUnknown
	}
	a.mu.Unlock()
	a.apply()
	a.kick()
}

type Status struct {
	Enabled           bool     `json:"enabled"`
	SysOn             bool     `json:"sys_on"`
	Link              string   `json:"link"`
	Text              string   `json:"text"`
	Error             string   `json:"error"`
	LastOK            string   `json:"last_ok"`
	Server            string   `json:"server"`
	Name              string   `json:"name"`
	Title             string   `json:"title"`
	Version           string   `json:"version"`
	Listen            string   `json:"listen"`
	Failsafe          bool     `json:"failsafe"`
	Personal          []string `json:"personal"`
	Shared            []string `json:"shared"`
	PersonalForce     []string `json:"personal_force"`
	SharedForce       []string `json:"shared_force"`
	SharedEdited      bool     `json:"shared_edited"`
	SharedForceEdited bool     `json:"shared_force_edited"`
	Autorun           bool     `json:"autorun"`
	CanAuto           bool     `json:"can_autorun"`
}

func (a *App) Status() Status {
	s := a.store.Get()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{Enabled: s.Enabled, SysOn: a.sysOn, Error: a.lastErr, Server: fmt.Sprintf("%s:%d", a.cfg.Server, a.cfg.Port),
		Name: a.cfg.Name, Title: a.cfg.Title, Version: Version, Listen: a.listenAt, Failsafe: s.Failsafe,
		Personal: displayList(s.Personal), Shared: displayList(s.Shared),
		PersonalForce: displayList(s.PersonalForce), SharedForce: displayList(s.SharedForce),
		SharedEdited: s.SharedEdited, SharedForceEdited: s.SharedForceEdited,
		Autorun: false, CanAuto: false}
	if !a.lastOK.IsZero() {
		st.LastOK = a.lastOK.Format(time.RFC3339)
	}
	switch a.link {
	case LinkOK:
		st.Link = "ok"
	case LinkDown:
		st.Link = "down"
	case LinkDenied:
		st.Link = "denied"
	default:
		st.Link = "unknown"
	}
	switch {
	case a.link == LinkDenied:
		if a.lastErr != "" {
			st.Text = "Доступ закрыт: " + a.lastErr
		} else {
			st.Text = "Доступ закрыт: сервер не принимает сертификат"
		}
	case !s.Enabled:
		st.Text = "Прокси выключен"
	case a.link == LinkUnknown:
		st.Text = "Проверяю связь с сервером…"
	case a.link == LinkDown && s.Failsafe:
		st.Text = "Нет связи с сервером, сайты открываются напрямую"
	case a.link == LinkDown:
		st.Text = "Нет связи с сервером"
	default:
		st.Text = "Прокси включён"
	}
	return st
}

func (a *App) Shutdown() {
	a.mu.Lock()
	a.sysOn = false
	a.mu.Unlock()
}

type ServerForm struct {
	Auth        string `json:"auth"`
	Server      string `json:"server"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	CA          string `json:"ca"`
	Cert        string `json:"cert"`
	HasKey      bool   `json:"has_key"`
	Insecure    bool   `json:"insecure"`
}

type ServerSave struct {
	Auth     string `json:"auth"`
	Server   string `json:"server"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Username string `json:"username"`
	Password string `json:"password"`
	CA       string `json:"ca"`
	Cert     string `json:"cert"`
	Key      string `json:"key"`
	Insecure bool   `json:"insecure"`
}

func validCA(pem string) bool {
	pool := x509.NewCertPool()
	return pool.AppendCertsFromPEM([]byte(pem))
}

func validServerHost(h string) bool {
	if h == "" || len(h) > 253 || strings.Contains(h, "://") || strings.ContainsAny(h, " /\\\t\r\n@") {
		return false
	}
	if net.ParseIP(h) != nil {
		return true
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return false
		}
	}
	return !strings.HasPrefix(h, ".") && !strings.HasPrefix(h, "-")
}

func (u *UI) serverForm() ServerForm {
	cfg := *u.app.cfg
	if c, err := loadClientConfigFile(); err == nil {
		cfg = *c
	}
	normalizeAuth(&cfg)
	return ServerForm{
		Auth: cfg.Auth, Server: cfg.Server, Port: cfg.Port, Protocol: cfg.Protocol,
		Username: cfg.Username, HasPassword: cfg.Password != "",
		CA: cfg.CA, Cert: cfg.Cert, HasKey: cfg.Key != "", Insecure: cfg.Insecure,
	}
}

func (u *UI) saveServer(in ServerSave) error {
	cfg := *u.app.cfg
	if c, err := loadClientConfigFile(); err == nil {
		cfg = *c
	}
	normalizeAuth(&cfg)
	server := strings.TrimSpace(in.Server)
	if !validServerHost(server) {
		return errors.New("Укажите адрес сервера без http://, пробелов и лишних символов")
	}
	if in.Port < 1 || in.Port > 65535 {
		return errors.New("Порт должен быть от 1 до 65535")
	}
	auth := strings.ToLower(strings.TrimSpace(in.Auth))
	if auth != "cert" && auth != "password" && auth != "none" {
		return errors.New("Неизвестный тип авторизации")
	}
	cfg.Auth = auth
	cfg.Server = server
	cfg.Port = in.Port
	if strings.TrimSpace(in.CA) != "" {
		cfg.CA = in.CA
	}
	if strings.TrimSpace(in.Cert) != "" {
		cfg.Cert = in.Cert
	}
	if strings.TrimSpace(in.Key) != "" {
		cfg.Key = in.Key
	}
	if auth == "cert" {
		cfg.Protocol = "https"
		cfg.Insecure = false
		cfg.Username = ""
		cfg.Password = ""
		if strings.TrimSpace(cfg.CA) == "" {
			return errors.New("Для режима с сертификатом нужен CA-сертификат сервера")
		}
		if !validCA(cfg.CA) {
			return errors.New("CA-сертификат сервера некорректен (нужен PEM)")
		}
		if strings.TrimSpace(cfg.Cert) == "" {
			return errors.New("Загрузите клиентский сертификат")
		}
		if strings.TrimSpace(cfg.Key) == "" {
			return errors.New("Загрузите приватный ключ клиента (или оставьте прежний)")
		}
		if _, err := tls.X509KeyPair([]byte(cfg.Cert), []byte(cfg.Key)); err != nil {
			return fmt.Errorf("Сертификат или ключ клиента некорректны: %v", err)
		}
	} else if auth == "password" {
		proto := strings.ToLower(strings.TrimSpace(in.Protocol))
		if proto == "" {
			proto = "http"
		}
		if proto != "http" && proto != "https" {
			return errors.New("Протокол должен быть HTTP или HTTPS")
		}
		cfg.Protocol = proto
		cfg.Insecure = in.Insecure && proto == "https"
		cfg.Username = strings.TrimSpace(in.Username)
		if cfg.Username == "" {
			return errors.New("Укажите логин")
		}
		if in.Password != "" {
			cfg.Password = in.Password
		}
		if cfg.Password == "" {
			return errors.New("Укажите пароль")
		}
		if proto == "https" && !cfg.Insecure {
			if strings.TrimSpace(cfg.CA) == "" {
				return errors.New("Для HTTPS нужен CA-сертификат сервера или включите «Не проверять сертификат»")
			}
			if !validCA(cfg.CA) {
				return errors.New("CA-сертификат сервера некорректен (нужен PEM)")
			}
		}
	} else {
		proto := strings.ToLower(strings.TrimSpace(in.Protocol))
		if proto == "" {
			proto = "http"
		}
		if proto != "http" && proto != "https" {
			return errors.New("Протокол должен быть HTTP или HTTPS")
		}
		cfg.Protocol = proto
		cfg.Insecure = in.Insecure && proto == "https"
		cfg.Username = ""
		cfg.Password = ""
		if proto == "https" && !cfg.Insecure {
			if strings.TrimSpace(cfg.CA) == "" {
				return errors.New("Для HTTPS нужен CA-сертификат сервера или включите «Не проверять сертификат»")
			}
			if !validCA(cfg.CA) {
				return errors.New("CA-сертификат сервера некорректен (нужен PEM)")
			}
		}
	}
	normalizeAuth(&cfg)
	if cfg.API == "" {
		cfg.API = "proxy-api.invalid"
	}
	if cfg.LocalPort == 0 {
		cfg.LocalPort = 13128
	}
	if cfg.Name == "" {
		cfg.Name = "router"
	}
	if cfg.Title == "" {
		cfg.Title = "Kproxy"
	}
	data, err := json.MarshalIndent(cfg, "", " ")
	if err != nil {
		return err
	}
	dir := configDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "client.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "client.json"))
}

type UI struct {
	app    *App
	addr   string
	token  string
	OnQuit func()
}

func (u *UI) URL() string { return "http://" + u.addr + "/?t=" + u.token }

func (u *UI) ok(r *http.Request) bool {
	if r.Host != u.addr {
		return false
	}
	t := r.Header.Get("X-Token")
	if t == "" {
		t = r.URL.Query().Get("t")
	}
	return subtle.ConstantTimeCompare([]byte(t), []byte(u.token)) == 1
}

func isLANRemote(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback())
}

func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/favicon.svg":
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconSVG)
		return
	case "/favicon.ico":
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconICO)
		return
	case "/favicon-32.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(favicon32)
		return
	case "/favicon-64.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(favicon64)
		return
	case "/favicon-256.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(favicon256)
		return
	case "/apple-touch-icon.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(favicon180)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.URL.Path == "/" && r.URL.Query().Get("t") == "" && r.Host == u.addr && isLANRemote(r.RemoteAddr) {
		http.Redirect(w, r, "/?t="+u.token, http.StatusFound)
		return
	}
	if !u.ok(r) {
		http.Error(w, "Откройте настройки через значок программы в трее.", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Token") == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
		_, _ = w.Write(uiHTML)
	case "/api/state":
		u.json(w, u.app.Status())
	case "/api/server":
		if r.Method == http.MethodGet {
			u.json(w, u.serverForm())
			return
		}
		var in ServerSave
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			u.json(w, map[string]any{"error": "Некорректные данные формы"})
			return
		}
		if err := u.saveServer(in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			u.json(w, map[string]any{"error": err.Error()})
			return
		}
		u.json(w, map[string]bool{"ok": true})
		scheduleRestart(400 * time.Millisecond)
	case "/api/toggle":
		var d struct{ On bool }
		_ = json.NewDecoder(r.Body).Decode(&d)
		u.app.SetEnabled(d.On)
		u.json(w, u.app.Status())
		scheduleRestart(400 * time.Millisecond)
	case "/api/personal":
		u.saveList(w, r, func(s *Settings, ok []string) { s.Personal = ok })
	case "/api/personal-force":
		u.saveList(w, r, func(s *Settings, ok []string) { s.PersonalForce = ok })
	case "/api/shared":
		u.saveList(w, r, func(s *Settings, ok []string) { s.Shared = ok; s.SharedEdited = true })
	case "/api/shared-force":
		u.saveList(w, r, func(s *Settings, ok []string) { s.SharedForce = ok; s.SharedForceEdited = true })
	case "/api/options":
		var d struct {
			Failsafe *bool
			Autorun  *bool
		}
		_ = json.NewDecoder(r.Body).Decode(&d)
		if d.Failsafe != nil {
			u.app.store.Update(func(s *Settings) { s.Failsafe = *d.Failsafe })
		}
		u.app.apply()
		u.json(w, u.app.Status())
	case "/api/restart":
		u.json(w, map[string]bool{"ok": true})
		scheduleRestart(400 * time.Millisecond)
	case "/api/quit":
		u.json(w, map[string]bool{"ok": true})
		if u.OnQuit != nil {
			go func() { time.Sleep(200 * time.Millisecond); u.OnQuit() }()
		}
	default:
		http.NotFound(w, r)
	}
}

func (u *UI) saveList(w http.ResponseWriter, r *http.Request, apply func(*Settings, []string)) {
	var d struct{ Text string }
	_ = json.NewDecoder(r.Body).Decode(&d)
	ok, bad := cleanList(strings.Split(d.Text, "\n"))
	if len(bad) > 0 {
		w.WriteHeader(http.StatusBadRequest)
		u.json(w, map[string]any{"error": "Не понял записи: " + strings.Join(bad, ", ")})
		return
	}
	if len(ok) > 1000 {
		w.WriteHeader(http.StatusBadRequest)
		u.json(w, map[string]any{"error": "Слишком длинный список, максимум 1000 строк."})
		return
	}
	u.app.store.Update(func(s *Settings) { apply(s, ok) })
	u.app.rebuildMatcher()
	u.app.apply()
	u.json(w, u.app.Status())
	scheduleRestart(400 * time.Millisecond)
}

func (u *UI) json(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func listenFreeOn(host string, start int) (net.Listener, int, error) {
	var last error
	for p := start; p < start+20; p++ {
		l, err := net.Listen("tcp", net.JoinHostPort(host, itoa(p)))
		if err == nil {
			return l, p, nil
		}
		last = err
	}
	return nil, 0, last
}

func listenFree(start int) (net.Listener, int, error) {
	return listenFreeOn("127.0.0.1", start)
}

func itoa(n int) string { return strconv.Itoa(n) }

type Runtime struct {
	App  *App
	UI   *UI
	stop chan struct{}
	srv  []*http.Server
	once sync.Once
}

func start(cfg *ClientConfig, store *Store) (*Runtime, error) {
	app, err := newApp(cfg, store)
	if err != nil {
		return nil, err
	}
	pl, pport, err := listenFree(cfg.LocalPort)
	if err != nil {
		return nil, err
	}
	app.listenAt = net.JoinHostPort("127.0.0.1", itoa(pport))
	uiBind := os.Getenv("PROXY_UI_BIND")
	if uiBind == "" {
		uiBind = "127.0.0.1"
	}
	ul, uport, err := listenFreeOn(uiBind, pport+1)
	if err != nil {
		pl.Close()
		return nil, err
	}
	store.Update(func(s *Settings) { s.UIPort = uport; s.UIBind = uiBind })
	ui := &UI{app: app, addr: net.JoinHostPort(uiBind, itoa(uport)), token: store.Get().Token}
	rt := &Runtime{App: app, UI: ui, stop: make(chan struct{})}
	ps := &http.Server{Handler: app, ReadHeaderTimeout: 30 * time.Second}
	us := &http.Server{Handler: ui, ReadHeaderTimeout: 10 * time.Second}
	rt.srv = []*http.Server{ps, us}
	go func() { _ = ps.Serve(pl) }()
	go func() { _ = us.Serve(ul) }()
	go app.monitor(rt.stop)
	return rt, nil
}

func (rt *Runtime) Close() {
	rt.once.Do(func() {
		close(rt.stop)
		rt.App.Shutdown()
		for _, s := range rt.srv {
			_ = s.Close()
		}
	})
}

func scheduleRestart(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		exe, err := os.Executable()
		if err != nil || exe == "" {
			exe = os.Args[0]
		}
		if err := syscall.Exec(exe, os.Args, os.Environ()); err != nil {
			os.Exit(1)
		}
	}()
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", a...)
	os.Exit(1)
}

func lockInstance() (*os.File, bool) {
	dir := configDir()
	_ = os.MkdirAll(dir, 0o700)
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return f, true
}

func loadAll() (*ClientConfig, *Store) {
	b, err := os.ReadFile(filepath.Join(configDir(), "client.json"))
	if err != nil {
		fail("Не найден файл настроек (%v). Установите настройки заново.", err)
	}
	cfg, err := parseConfig(b)
	if err != nil {
		fail("Настройки повреждены: %v", err)
	}
	st, err := openStore(configDir())
	if err != nil {
		fail("Не удалось открыть настройки: %v", err)
	}
	return cfg, st
}

func runApp() {
	lock, ok := lockInstance()
	if !ok {
		fmt.Println("Программа уже запущена.")
		return
	}
	defer lock.Close()
	cfg, store := loadAll()
	rt, err := start(cfg, store)
	if err != nil {
		fail("Не удалось запустить прокси: %v", err)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	var quitOnce sync.Once
	quit := func() {
		quitOnce.Do(func() {
			rt.Close()
			select {
			case stop <- syscall.SIGTERM:
			default:
			}
		})
	}
	rt.UI.OnQuit = quit
	fmt.Printf("%s: прокси %s, настройки %s\n", cfg.Title, rt.App.listenAt, rt.UI.URL())
	<-stop
	rt.Close()
}

func callAPI(path string, body any) (Status, error) {
	st, err := openStore(configDir())
	if err != nil {
		return Status{}, err
	}
	s := st.Get()
	if s.UIPort == 0 {
		return Status{}, errors.New("сервис не запущен")
	}
	var r io.Reader
	method := "GET"
	if body != nil {
		b, _ := json.Marshal(body)
		r, method = strings.NewReader(string(b)), "POST"
	}
	uiHost := s.UIBind
	if uiHost == "" || uiHost == "0.0.0.0" || uiHost == "::" {
		uiHost = "127.0.0.1"
	}
	req, _ := http.NewRequest(method, fmt.Sprintf("http://%s%s", net.JoinHostPort(uiHost, itoa(s.UIPort)), path), r)
	req.Header.Set("X-Token", s.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return Status{}, errors.New("сервис не отвечает")
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		_ = json.Unmarshal(data, &e)
		return Status{}, errors.New(e.Error)
	}
	var out Status
	_ = json.Unmarshal(data, &out)
	return out, nil
}

const usage = `proxy — клиент прокси.
  proxy run [--headless]
  proxy status
  proxy quit
  proxy version
`

func main() {
	args := os.Args[1:]
	cmd := "run"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "run":
		runApp()
	case "status":
		s, err := callAPI("/api/state", nil)
		if err != nil {
			fail("%v", err)
		}
		fmt.Printf("%s (клиент %s, сервер %s)\n%s\n", s.Title, s.Name, s.Server, s.Text)
		fmt.Printf("Локальный прокси %s, %s.\n", s.Listen, map[bool]string{true: "в системе включён", false: "в системе выключен"}[s.SysOn])
	case "quit":
		if _, err := callAPI("/api/quit", map[string]bool{}); err != nil {
			fail("%v", err)
		}
		time.Sleep(time.Second)
	case "restore":
	case "version", "--version", "-v":
		fmt.Println(Version)
	default:
		fmt.Print(usage)
	}
}
