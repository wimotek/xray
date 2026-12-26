package tunnel

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

type Supervisor struct {
	PanelURL      string
	NodeID        string
	NodeKey       string
	BridgePort    int
	CertPinSHA256 string

	connected atomic.Bool
	running   atomic.Bool
	cancel    context.CancelFunc
	mu        sync.Mutex
}

func NewSupervisor(panelURL, nodeID, nodeKey string, bridgePort int, certPinSHA256 string) *Supervisor {
	return &Supervisor{
		PanelURL:      strings.TrimRight(strings.TrimSpace(panelURL), "/"),
		NodeID:        nodeID,
		NodeKey:       nodeKey,
		BridgePort:    bridgePort,
		CertPinSHA256: strings.ToLower(strings.ReplaceAll(strings.TrimSpace(certPinSHA256), ":", "")),
	}
}

func (s *Supervisor) IsConnected() bool {
	return s.connected.Load()
}

func (s *Supervisor) IsRunning() bool {
	return s.running.Load()
}

func (s *Supervisor) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running.Load() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running.Store(true)
	go s.loop(ctx)
}

func (s *Supervisor) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	s.running.Store(false)
	s.connected.Store(false)
	if cancel != nil {
		cancel()
	}
}

func (s *Supervisor) buildEndpoint() (string, string, string, bool, string, error) {
	u, err := url.Parse(s.PanelURL)
	if err != nil {
		return "", "", "", false, "", err
	}
	if u.Scheme == "" {
		u, err = url.Parse("https://" + s.PanelURL)
		if err != nil {
			return "", "", "", false, "", err
		}
	}
	useTLS := u.Scheme == "https" || u.Scheme == "wss"
	hostname := u.Hostname()
	port := u.Port()
	if port == "" {
		if useTLS {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(hostname, port)
	path := fmt.Sprintf("/api/tunnel/bridge/%s", s.NodeID)
	return addr, u.Host, hostname, useTLS, path, nil
}

func (s *Supervisor) dialWS(ctx context.Context) (net.Conn, *bufio.Reader, error) {
	addr, hostHeader, serverName, useTLS, path, err := s.buildEndpoint()
	if err != nil {
		return nil, nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	var conn net.Conn
	if useTLS {
		tlsCfg := &tls.Config{
			ServerName:         serverName,
			InsecureSkipVerify: true,
		}
		if len(s.CertPinSHA256) == 64 {
			tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("no peer cert")
				}
				sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
				if hex.EncodeToString(sum[:]) != s.CertPinSHA256 {
					return errors.New("cert pin mismatch")
				}
				return nil
			}
		}
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	reqStr := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nX-Node-ID: %s\r\nX-Node-Key: %s\r\nUser-Agent: wimotek-edge-agent/1.0\r\n\r\n",
		path, hostHeader, wsKey, s.NodeID, s.NodeKey,
	)
	if _, err := conn.Write([]byte(reqStr)); err != nil {
		conn.Close()
		return nil, nil, err
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, nil, fmt.Errorf("unexpected WS status %d", resp.StatusCode)
	}
	h := sha1.New()
	_, _ = io.WriteString(h, wsKey+wsGUID)
	expectedAccept := base64.StdEncoding.EncodeToString(h.Sum(nil))
	if resp.Header.Get("Sec-WebSocket-Accept") != expectedAccept {
		conn.Close()
		return nil, nil, errors.New("invalid Sec-WebSocket-Accept")
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, br, nil
}

func writeMaskedFrame(w io.Writer, mu *sync.Mutex, opcode byte, payload []byte) error {
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(n))
		header = append(header, 0x80|127)
		header = append(header, lenBuf[:]...)
	}
	header = append(header, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}

	mu.Lock()
	defer mu.Unlock()
	if _, err := w.Write(header); err != nil {
		return err
	}
	if n > 0 {
		if _, err := w.Write(masked); err != nil {
			return err
		}
	}
	return nil
}

func readWSFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode := hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 10*1024*1024 {
		return 0, nil, errors.New("ws frame too large")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
	}
	return opcode, payload, nil
}

func (s *Supervisor) loop(ctx context.Context) {
	backoff := time.Second
	fmt.Printf("[WssTunnel] 🚀 WSS 隧道守护线程就绪，目标: %s/api/tunnel/bridge/%s\n", s.PanelURL, s.NodeID)

	for s.running.Load() {
		select {
		case <-ctx.Done():
			return
		default:
		}

		wsConn, br, err := s.dialWS(ctx)
		if err != nil {
			s.connected.Store(false)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff *= 2
			if backoff > 60*time.Second {
				backoff = 60 * time.Second
			}
			continue
		}

		fmt.Println("[WssTunnel] 🟢 已成功建立到 Hub 的反向 WebSocket 隧道通道！")
		backoff = time.Second

		localConn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", s.BridgePort), 3*time.Second)
		if err != nil {
			wsConn.Close()
			fmt.Printf("[WssTunnel] 本地核心桥接端口尚未就绪 (%v)，稍后重试\n", err)
			time.Sleep(2 * time.Second)
			continue
		}

		s.connected.Store(true)
		var wmu sync.Mutex
		done := make(chan struct{})
		closeOnce := sync.OnceFunc(func() {
			close(done)
			wsConn.Close()
			localConn.Close()
		})

		// Keepalive ping loop
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					closeOnce()
					return
				case <-done:
					return
				case <-ticker.C:
					if err := writeMaskedFrame(wsConn, &wmu, 0x9, nil); err != nil {
						closeOnce()
						return
					}
				}
			}
		}()

		// Local TCP -> WS binary frames
		go func() {
			defer closeOnce()
			buf := make([]byte, 32*1024)
			for {
				n, rerr := localConn.Read(buf)
				if n > 0 {
					if werr := writeMaskedFrame(wsConn, &wmu, 0x2, buf[:n]); werr != nil {
						return
					}
				}
				if rerr != nil {
					return
				}
			}
		}()

		// WS frames -> Local TCP
		func() {
			defer closeOnce()
			for {
				_ = wsConn.SetReadDeadline(time.Now().Add(60 * time.Second))
				opcode, payload, rerr := readWSFrame(br)
				if rerr != nil {
					return
				}
				switch opcode {
				case 0x1, 0x2:
					if len(payload) > 0 {
						if _, werr := localConn.Write(payload); werr != nil {
							return
						}
					}
				case 0x8: // close
					_ = writeMaskedFrame(wsConn, &wmu, 0x8, nil)
					return
				case 0x9: // ping
					_ = writeMaskedFrame(wsConn, &wmu, 0xA, payload)
				case 0xA: // pong
				}
			}
		}()

		<-done
		s.connected.Store(false)
	}
}
