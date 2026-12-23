package netdet

import (
	"bufio"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"
)

func queryIPEndpoint(url string, wantV6 bool) string {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "wimotek-edge-agent/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	if err != nil {
		return ""
	}
	if wantV6 && addr.Is6() && !addr.Is4In6() {
		return addr.String()
	}
	if !wantV6 && addr.Is4() {
		return addr.String()
	}
	return ""
}

func GetPublicIPv4() string {
	if env := strings.TrimSpace(os.Getenv("SERVER_IP")); env != "" {
		if addr, err := netip.ParseAddr(env); err == nil && addr.Is4() {
			return addr.String()
		}
	}
	endpoints := []string{
		"https://api.ipify.org",
		"https://v4.ident.me",
		"https://ipv4.icanhazip.com",
	}
	for _, url := range endpoints {
		if ip := queryIPEndpoint(url, false); ip != "" {
			return ip
		}
	}
	return ""
}

func isPublicGlobalIPv6(addr netip.Addr) bool {
	if !addr.Is6() || addr.Is4In6() {
		return false
	}
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLoopback() {
		return false
	}
	return true
}

func GetPublicIPv6() string {
	env := strings.TrimSpace(os.Getenv("SERVER_IPV6"))
	if env == "" {
		env = strings.TrimSpace(os.Getenv("SERVER_IP"))
	}
	if env != "" {
		if addr, err := netip.ParseAddr(env); err == nil && addr.Is6() && !addr.Is4In6() {
			return addr.String()
		}
	}

	endpoints := []string{
		"https://api6.ipify.org",
		"https://v6.ident.me",
		"https://ipv6.icanhazip.com",
	}
	for _, url := range endpoints {
		if ip := queryIPEndpoint(url, true); ip != "" {
			return ip
		}
	}

	// Fallback 1: UDP route selection (no packet sent)
	if conn, err := net.DialTimeout("udp6", "[2606:4700:4700::1111]:80", time.Second); err == nil {
		defer conn.Close()
		if udpAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			if addr, ok := netip.AddrFromSlice(udpAddr.IP.To16()); ok && isPublicGlobalIPv6(addr) {
				return addr.String()
			}
		}
	}

	// Fallback 2: Linux /proc/net/if_inet6
	f, err := os.Open("/proc/net/if_inet6")
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) < 1 || len(parts[0]) != 32 {
				continue
			}
			raw, err := hex.DecodeString(parts[0])
			if err != nil || len(raw) != 16 {
				continue
			}
			addr, ok := netip.AddrFromSlice(raw)
			if ok && isPublicGlobalIPv6(addr) {
				return addr.String()
			}
		}
	}

	return ""
}

// DetectListenAddress probes whether the host kernel allows dual-stack "::" sockets with IPV6_V6ONLY=0.
func DetectListenAddress() string {
	fd, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_STREAM, 0)
	if err != nil {
		return "0.0.0.0"
	}
	defer syscall.Close(fd)

	_ = syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY, 0)
	v6only, err := syscall.GetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY)
	if err != nil || v6only != 0 {
		return "0.0.0.0"
	}
	var sa syscall.SockaddrInet6
	if err := syscall.Bind(fd, &sa); err != nil {
		return "0.0.0.0"
	}
	return "::"
}

// DetectNetworkProfile returns (initialMode, publicIPv4, publicIPv6).
func DetectNetworkProfile(preferredMode string, forceReverse bool) (string, string, string) {
	v4 := GetPublicIPv4()
	v6 := GetPublicIPv6()
	if preferredMode == "reverse_wss" || forceReverse {
		return "reverse_wss", v4, v6
	}
	return "direct", v4, v6
}
