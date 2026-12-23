package health

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type Status struct {
	Status          string `json:"status"`
	Healthy         bool   `json:"healthy"`
	CoreType        string `json:"core_type"`
	CoreAlive       bool   `json:"core_alive"`
	XrayAlive       bool   `json:"xray_alive"`
	CorePID         *int   `json:"core_pid"`
	NetMode         string `json:"net_mode"`
	ListenPort      int    `json:"listen_port"`
	PortReady       bool   `json:"port_ready"`
	Hy2Ready        *bool  `json:"hy2_ready"`
	Hy2Port         *int   `json:"hy2_port"`
	StatsReady      bool   `json:"stats_ready"`
	TunnelConnected *bool  `json:"tunnel_connected"`
}

func checkTCPListeningProc(port int) (bool, bool) {
	if port <= 0 {
		return false, true
	}
	hexPort := fmt.Sprintf(":%04X", port)
	readableAny := false
	for _, path := range []string{"/proc/net/tcp6", "/proc/net/tcp"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		readableAny = true
		sc := bufio.NewScanner(f)
		sc.Scan() // skip header
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) >= 4 && strings.EqualFold(parts[3], "0A") && strings.HasSuffix(strings.ToUpper(parts[1]), hexPort) {
				f.Close()
				return true, true
			}
		}
		f.Close()
	}
	return false, readableAny
}

func CheckTCPLocal(port int) bool {
	if ok, readable := checkTCPListeningProc(port); readable {
		return ok
	}
	for _, addr := range []string{fmt.Sprintf("127.0.0.1:%d", port), fmt.Sprintf("[::1]:%d", port)} {
		conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
		if err == nil {
			conn.Close()
			return true
		}
	}
	return false
}

func CheckUDPListening(port int) bool {
	if port <= 0 {
		return false
	}
	hexPort := fmt.Sprintf(":%04X", port)
	for _, path := range []string{"/proc/net/udp6", "/proc/net/udp"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Scan() // skip header
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) >= 2 && strings.HasSuffix(strings.ToUpper(parts[1]), hexPort) {
				f.Close()
				return true
			}
		}
		f.Close()
	}
	return false
}

func Evaluate(
	coreType string,
	coreAlive bool,
	pid int,
	netMode string,
	port int,
	bridgePort int,
	statsPort int,
	isStandalone bool,
	hy2Enabled bool,
	hy2Port int,
	tunnelActive bool,
	tunnelConnected bool,
) Status {
	targetPort := port
	if netMode == "reverse_wss" {
		targetPort = bridgePort
	}
	portReady := coreAlive && CheckTCPLocal(targetPort)
	statsReady := isStandalone || (coreAlive && CheckTCPLocal(statsPort))

	hy2Active := netMode == "direct" && hy2Enabled && hy2Port > 0
	var hy2ReadyPtr *bool
	var hy2PortPtr *int
	if hy2Active {
		r := coreAlive && CheckUDPListening(hy2Port)
		p := hy2Port
		hy2ReadyPtr = &r
		hy2PortPtr = &p
	}

	var tunnelPtr *bool
	if netMode == "reverse_wss" && tunnelActive {
		tc := tunnelConnected
		tunnelPtr = &tc
	}

	healthy := coreAlive && portReady && statsReady
	if hy2Active && hy2ReadyPtr != nil && !*hy2ReadyPtr {
		healthy = false
	}
	if tunnelPtr != nil && !*tunnelPtr {
		healthy = false
	}

	var pidPtr *int
	if coreAlive && pid > 0 {
		p := pid
		pidPtr = &p
	}
	state := "unhealthy"
	if healthy {
		state = "ok"
	}
	return Status{
		Status:          state,
		Healthy:         healthy,
		CoreType:        coreType,
		CoreAlive:       coreAlive,
		XrayAlive:       coreAlive,
		CorePID:         pidPtr,
		NetMode:         netMode,
		ListenPort:      targetPort,
		PortReady:       portReady,
		Hy2Ready:        hy2ReadyPtr,
		Hy2Port:         hy2PortPtr,
		StatsReady:      statsReady,
		TunnelConnected: tunnelPtr,
	}
}

func StartServer(port int, fn func() Status) *http.Server {
	if port <= 0 {
		return nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		st := fn()
		code := http.StatusOK
		if !st.Healthy {
			code = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(st)
	})
	srv := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", port),
		Handler:           mux,
		ReadHeaderTimeout: 3 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("[Healthz] ⚠️ 本地端口 127.0.0.1:%d 不可用 (%v)\n", port, err)
		}
	}()
	fmt.Printf("[Healthz] 🩺 本地健康检查点已就绪: http://127.0.0.1:%d/healthz (仅回环可见)\n", port)
	return srv
}

// RunCLIProbe runs a zero-dependency container HEALTHCHECK probe.
func RunCLIProbe(healthPort int, fallbackPort int) int {
	if healthPort > 0 {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", healthPort))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return 0
			}
			return 1
		}
	}
	if CheckTCPLocal(fallbackPort) {
		return 0
	}
	return 1
}
