package keys

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func RandomHex(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failure: %v", err))
	}
	return hex.EncodeToString(b)
}

func LoadOrCreateNodeID(path string) string {
	if raw, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(raw)); id != "" {
			return id
		}
	}
	id := RandomHex(8)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(id+"\n"), 0o600)
	return id
}

func LoadOrCreateShortID(path string) string {
	if raw, err := os.ReadFile(path); err == nil {
		if sid := strings.TrimSpace(string(raw)); len(sid) == 16 {
			return sid
		}
	}
	sid := RandomHex(8)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(sid+"\n"), 0o600)
	return sid
}

func DeriveX25519PublicKey(privB64 string) (string, error) {
	clean := strings.TrimSpace(privB64)
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(clean, "="))
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return "", err
		}
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

func GenerateX25519Keypair() (string, string, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	privB64 := base64.RawURLEncoding.EncodeToString(priv.Bytes())
	pubB64 := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	return privB64, pubB64, nil
}

func extractPrivKeyFromConfig(configPath string) string {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	inbounds, _ := doc["inbounds"].([]any)
	for _, item := range inbounds {
		ib, ok := item.(map[string]any)
		if !ok {
			continue
		}
		// sing-box format: tls.reality.private_key
		if tlsObj, ok := ib["tls"].(map[string]any); ok {
			if r, ok := tlsObj["reality"].(map[string]any); ok {
				if pk, ok := r["private_key"].(string); ok && strings.TrimSpace(pk) != "" {
					return strings.TrimSpace(pk)
				}
			}
		}
		// xray format: streamSettings.realitySettings.privateKey
		if ss, ok := ib["streamSettings"].(map[string]any); ok {
			if rs, ok := ss["realitySettings"].(map[string]any); ok {
				if pk, ok := rs["privateKey"].(string); ok && strings.TrimSpace(pk) != "" {
					return strings.TrimSpace(pk)
				}
			}
		}
	}
	return ""
}

// LoadOrCreateRealityKeys loads persisted REALITY X25519 keys or generates a fresh keypair natively.
func LoadOrCreateRealityKeys(configPath, privPath, pubPath, label string) (string, string, error) {
	var privKey, pubKey string

	if raw, err := os.ReadFile(privPath); err == nil {
		privKey = strings.TrimSpace(string(raw))
	}
	if privKey == "" {
		privKey = extractPrivKeyFromConfig(configPath)
	}
	if raw, err := os.ReadFile(pubPath); err == nil {
		firstLine := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
		if len(firstLine) >= 42 {
			pubKey = firstLine
		}
	}

	if privKey != "" && pubKey == "" {
		if derived, err := DeriveX25519PublicKey(privKey); err == nil {
			pubKey = derived
		}
	}

	if privKey == "" || pubKey == "" {
		var err error
		privKey, pubKey, err = GenerateX25519Keypair()
		if err != nil {
			return "", "", err
		}
	}

	_ = os.MkdirAll(filepath.Dir(privPath), 0o755)
	_ = os.WriteFile(privPath, []byte(privKey+"\n"), 0o600)

	pubDoc := fmt.Sprintf(
		"%s\n\n# ================================================================\n# %s REALITY 客户端真实配对公钥\n# ================================================================\n",
		pubKey,
		label,
	)
	_ = os.WriteFile(pubPath, []byte(pubDoc), 0o644)
	return privKey, pubKey, nil
}

// GenerateSelfSignedCert writes an ECDSA P-256 self-signed TLS certificate and 0600 private key.
func GenerateSelfSignedCert(sni, certPath, keyPath string, days int) error {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return err
	}
	host := strings.TrimSpace(sni)
	if host == "" {
		host = "www.bing.com"
	}
	if days <= 0 {
		days = 3650
	}
	notBefore := time.Now().Add(-10 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber:          serialNumber,
		Subject:               pkix.Name{CommonName: host},
		NotBefore:             notBefore,
		NotAfter:              notBefore.Add(time.Duration(days) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{host},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return err
	}
	return os.WriteFile(keyPath, keyPEM, 0o600)
}

// ComputeCertSHA256 returns the lowercase 64-char hex SHA-256 fingerprint of the leaf PEM certificate.
func ComputeCertSHA256(certPath string) string {
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(raw)
	if block == nil || len(block.Bytes) == 0 {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

// IsCertValid checks that certPath/keyPath form a valid TLS keypair and the leaf cert is not expired (with a 7-day buffer).
func IsCertValid(certPath, keyPath string) bool {
	return IsCertValidForHost(certPath, keyPath, "")
}

// IsCertValidForHost checks that certPath/keyPath form a valid, non-expired TLS keypair
// and that expectedHost (when non-empty) matches the leaf certificate's SAN DNSNames or CommonName.
func IsCertValidForHost(certPath, keyPath, expectedHost string) bool {
	kp, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil || len(kp.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(kp.Certificate[0])
	if err != nil {
		return false
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.Add(7*24*time.Hour).After(leaf.NotAfter) {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(expectedHost))
	if target == "" {
		return true
	}
	for _, dns := range leaf.DNSNames {
		if strings.EqualFold(strings.TrimSpace(dns), target) {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(leaf.Subject.CommonName), target)
}
