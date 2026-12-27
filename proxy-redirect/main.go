package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

//go:embed ru.zone
var ruZoneData string

type ipRange struct{ lo, hi uint32 }

var ruRanges []ipRange

func initRU() {
	for _, line := range strings.Split(ruZoneData, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") { continue }
		_, n, err := net.ParseCIDR(line)
		if err != nil { continue }
		ip4 := n.IP.To4()
		if ip4 == nil { continue }
		lo := binary.BigEndian.Uint32(ip4)
		mask := binary.BigEndian.Uint32(n.Mask)
		hi := lo | ^mask
		ruRanges = append(ruRanges, ipRange{lo, hi})
	}
	sort.Slice(ruRanges, func(i, j int) bool { return ruRanges[i].lo < ruRanges[j].lo })
	merged := ruRanges[:0]
	for _, r := range ruRanges {
		if len(merged) > 0 && r.lo <= merged[len(merged)-1].hi+1 {
			if r.hi > merged[len(merged)-1].hi { merged[len(merged)-1].hi = r.hi }
			continue
		}
		merged = append(merged, r)
	}
	ruRanges = merged
}

func isRU(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil { return false }
	v := binary.BigEndian.Uint32(ip4)
	i := sort.Search(len(ruRanges), func(i int) bool { return ruRanges[i].hi >= v })
	return i < len(ruRanges) && ruRanges[i].lo <= v
}

const (
	maxSniff   = 16384
	soOriginal = 80
)

var (
	listenAddr = envOr("REDIRECT_LISTEN", "0.0.0.0:13200")
	upAddr     = envOr("REDIRECT_UPSTREAM", "127.0.0.1:13128")
	debug      = os.Getenv("REDIRECT_DEBUG") == "1"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" { return v }
	return d
}

func main() {
	initRU()
	log.SetFlags(log.LstdFlags)
	log.Printf("proxy-redirect: listen=%s upstream=%s", listenAddr, upAddr)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil { log.Fatalf("listen: %v", err) }
	for {
		c, err := ln.Accept()
		if err != nil { log.Printf("accept: %v", err); continue }
		go handle(c.(*net.TCPConn))
	}
}

func originalDst(c *net.TCPConn) (net.IP, int, error) {
	raw, err := c.SyscallConn()
	if err != nil { return nil, 0, err }
	var addr [16]byte
	var vallen uint32 = 16
	var errno unix.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, errno = unix.Syscall6(unix.SYS_GETSOCKOPT, fd, unix.SOL_IP, soOriginal,
			uintptr(unsafe.Pointer(&addr[0])), uintptr(unsafe.Pointer(&vallen)), 0)
	}); err != nil { return nil, 0, err }
	if errno != 0 { return nil, 0, errno }
	if binary.LittleEndian.Uint16(addr[0:2]) != unix.AF_INET { return nil, 0, fmt.Errorf("unexpected family") }
	return net.IPv4(addr[4], addr[5], addr[6], addr[7]), int(binary.BigEndian.Uint16(addr[2:4])), nil
}

func handle(c *net.TCPConn) {
	defer func() {
		if r := recover(); r != nil { log.Printf("panic: %v", r) }
		c.Close()
	}()
	ip, port, err := originalDst(c)
	if err != nil {
		if debug { log.Printf("origdst error: %v", err) }
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
	buf, host, _ := sniff(c, port)
	_ = c.SetReadDeadline(time.Time{})
	if len(buf) == 0 { return }
	if host == "" {
		if isRU(ip) {
			if debug { log.Printf("direct %s:%d (no SNI, RU ip)", ip, port) }
			direct(c, ip, port, buf)
			return
		}
		// No SNI/Host (ECH or non-TLS): non-RU destination -> proxy by IP via local proxy.
		host = ip.String()
		if debug { log.Printf("proxy %s:%d (no SNI, non-RU ip)", host, port) }
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))
	up, br, err := connectVia(target)
	if err != nil {
		if debug { log.Printf("fallback direct %s (upstream: %v)", target, err) }
		direct(c, ip, port, buf)
		return
	}
	if debug { log.Printf("proxy %s (orig %s:%d)", target, ip, port) }
	if _, err := up.Write(buf); err != nil { up.Close(); return }
	splice(c, up, br)
}

func sniff(c *net.TCPConn, port int) ([]byte, string, error) {
	var buf []byte
	tmp := make([]byte, 4096)
	for len(buf) < maxSniff {
		n, err := c.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if host, done := detect(buf, port); done { return buf, host, nil }
		}
		if err != nil { return buf, "", err }
		if n == 0 { return buf, "", io.EOF }
	}
	host, _ := detect(buf, port)
	return buf, host, nil
}

func detect(buf []byte, port int) (host string, done bool) {
	defer func() {
		if recover() != nil { host, done = "", true }
	}()
	if len(buf) == 0 { return "", false }
	if buf[0] == 0x16 {
		if len(buf) < 5 { return "", false }
		recLen := int(binary.BigEndian.Uint16(buf[3:5]))
		if recLen < 38 || recLen > maxSniff { return "", true }
		if len(buf) < 5+recLen { return "", false }
		return parseClientHello(buf[5 : 5+recLen]), true
	}
	if isTokenStart(buf[0]) {
		idx := bytes.Index(buf, []byte("\r\n\r\n"))
		if idx < 0 {
			if len(buf) >= maxSniff { return "", true }
			return "", false
		}
		return parseHTTPHost(buf[:idx]), true
	}
	return "", true
}

func isTokenStart(b byte) bool { return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') }

func parseHTTPHost(head []byte) string {
	lines := strings.Split(string(head), "\r\n")
	if len(lines) == 0 { return "" }
	parts := strings.SplitN(lines[0], " ", 3)
	if len(parts) < 3 || !strings.HasPrefix(parts[2], "HTTP/") || !validMethod(parts[0]) { return "" }
	for _, l := range lines[1:] {
		if len(l) >= 5 && strings.EqualFold(l[:5], "host:") {
			h := strings.TrimSpace(l[5:])
			if host, _, err := net.SplitHostPort(h); err == nil { h = host }
			return normalizeHost(h)
		}
	}
	return ""
}

func validMethod(m string) bool {
	switch m {
	case "GET", "POST", "HEAD", "PUT", "DELETE", "OPTIONS", "PATCH", "CONNECT", "TRACE": return true
	}
	return false
}

func normalizeHost(h string) string {
	h = strings.TrimSpace(strings.Trim(h, "[]"))
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if len(h) == 0 || len(h) > 253 { return "" }
	if ip := net.ParseIP(h); ip != nil { return h }
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') { return "" }
	}
	return h
}

func parseClientHello(d []byte) string {
	if len(d) < 4 || d[0] != 0x01 { return "" }
	hl := int(d[1])<<16 | int(d[2])<<8 | int(d[3])
	if hl <= 0 || 4+hl > len(d) { return "" }
	d = d[4 : 4+hl]
	if len(d) < 38 { return "" }
	p := 2 + 32
	if p >= len(d) { return "" }
	sidLen := int(d[p]); p += 1 + sidLen
	if p+2 > len(d) { return "" }
	csLen := int(binary.BigEndian.Uint16(d[p : p+2])); p += 2 + csLen
	if p+1 > len(d) { return "" }
	compLen := int(d[p]); p += 1 + compLen
	if p+2 > len(d) { return "" }
	extTotal := int(binary.BigEndian.Uint16(d[p : p+2])); p += 2
	end := p + extTotal
	if end > len(d) { end = len(d) }
	sni := ""
	for p+4 <= end {
		et := binary.BigEndian.Uint16(d[p : p+2])
		el := int(binary.BigEndian.Uint16(d[p+2 : p+4]))
		p += 4
		if el <= 0 || p+el > end { break }
		if et == 0x0000 && sni == "" {
			q := d[p : p+el]
			if len(q) >= 5 {
				listLen := int(binary.BigEndian.Uint16(q[0:2])); q = q[2:]
				if listLen > len(q) { listLen = len(q) }
				q = q[:listLen]
				for len(q) >= 3 {
					nt := q[0]; nl := int(binary.BigEndian.Uint16(q[1:3])); q = q[3:]
					if nl > len(q) { break }
					if nt == 0 { sni = normalizeHost(string(q[:nl])); break }
					q = q[nl:]
				}
			}
		}
		p += el
	}
	return sni
}

func connectVia(target string) (*net.TCPConn, *bufio.Reader, error) {
	conn, err := net.DialTimeout("tcp", upAddr, 3*time.Second)
	if err != nil { return nil, nil, err }
	up := conn.(*net.TCPConn)
	_ = up.SetDeadline(time.Now().Add(12 * time.Second))
	if _, err := fmt.Fprintf(up, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target); err != nil {
		up.Close(); return nil, nil, err
	}
	br := bufio.NewReader(up)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil { up.Close(); return nil, nil, err }
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK { up.Close(); return nil, nil, fmt.Errorf("upstream HTTP %d", resp.StatusCode) }
	_ = up.SetDeadline(time.Time{})
	return up, br, nil
}

func direct(c *net.TCPConn, ip net.IP, port int, buf []byte) {
	d, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)), 6*time.Second)
	if err != nil {
		if debug { log.Printf("direct dial %s:%d: %v", ip, port, err) }
		return
	}
	dc := d.(*net.TCPConn)
	if _, err := dc.Write(buf); err != nil { dc.Close(); return }
	splice(c, dc, dc)
}

func splice(client *net.TCPConn, up *net.TCPConn, upReader io.Reader) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, client); _ = up.CloseWrite(); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, upReader); _ = client.CloseWrite(); done <- struct{}{} }()
	<-done
	select {
	case <-done:
	case <-time.After(30 * time.Second):
	}
	up.Close(); client.Close()
}
