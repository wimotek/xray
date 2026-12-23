package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	CertDir         = "/app/certs"
	CertPath        = "/app/certs/fullchain.pem"
	KeyPath         = "/app/certs/privkey.pem"
	ExternalCertDir = "/certs"
)

func init() {
	if v := strings.TrimSpace(os.Getenv("CERT_DIR")); v != "" {
		CertDir = filepath.Clean(v)
		CertPath = filepath.Join(CertDir, "fullchain.pem")
		KeyPath = filepath.Join(CertDir, "privkey.pem")
	}
	if v := strings.TrimSpace(os.Getenv("EXTERNAL_CERT_DIR")); v != "" {
		ExternalCertDir = filepath.Clean(v)
	}
}

var (
	certCandidates = []string{"fullchain.pem", "certificate.crt", "fullchain.crt", "server.crt", "cert.pem", "bundle.crt"}
	keyCandidates  = []string{"privkey.pem", "private.key", "server.key", "key.pem"}

	infoMu    sync.Mutex
	cacheSig  string
	cacheInfo map[string]any
)

func EnsureDirs() {
	_ = os.MkdirAll(CertDir, 0o755)
}

func GenerateSelfSignedCert(targetCert, targetKey string) error {
	if targetCert == "" {
		targetCert = CertPath
	}
	if targetKey == "" {
		targetKey = KeyPath
	}
	_ = os.MkdirAll(filepath.Dir(targetCert), 0o755)

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now().Add(-1 * time.Hour)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Country:      []string{"US"},
			Province:     []string{"California"},
			Locality:     []string{"San Francisco"},
			Organization: []string{"Wimotek Edge"},
			CommonName:   "wimotek.internal",
		},
		NotBefore:             now,
		NotAfter:              now.Add(3650 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              []string{"localhost", "*.wimotek.com", "*.internal"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("0.0.0.0"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(targetCert, certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(targetKey, keyPEM, 0o600); err != nil {
		return err
	}
	infoMu.Lock()
	cacheSig = ""
	infoMu.Unlock()
	return nil
}

func importExternalCerts() bool {
	extDir := ExternalCertDir
	entries, err := os.ReadDir(extDir)
	if err != nil {
		return false
	}
	var cPath, kPath string
	for _, name := range certCandidates {
		p := filepath.Join(extDir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			cPath = p
			break
		}
	}
	for _, name := range keyCandidates {
		p := filepath.Join(extDir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			kPath = p
			break
		}
	}
	if cPath == "" || kPath == "" {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			p := filepath.Join(extDir, e.Name())
			if cPath == "" && (strings.HasSuffix(low, ".crt") || (strings.HasSuffix(low, ".pem") && !strings.Contains(low, "key"))) {
				cPath = p
			} else if kPath == "" && (strings.HasSuffix(low, ".key") || strings.Contains(low, "key")) {
				kPath = p
			}
		}
	}
	if cPath == "" || kPath == "" {
		return false
	}
	if _, err := tls.LoadX509KeyPair(cPath, kPath); err != nil {
		return false
	}
	cb, err := os.ReadFile(cPath)
	if err != nil {
		return false
	}
	kb, err := os.ReadFile(kPath)
	if err != nil {
		return false
	}
	EnsureDirs()
	if os.WriteFile(CertPath, cb, 0o644) != nil || os.WriteFile(KeyPath, kb, 0o600) != nil {
		return false
	}
	return true
}

func EnsureCertificates() (string, string, error) {
	EnsureDirs()
	if importExternalCerts() {
		return CertPath, KeyPath, nil
	}
	if _, err := tls.LoadX509KeyPair(CertPath, KeyPath); err == nil {
		_ = os.Chmod(CertPath, 0o644)
		_ = os.Chmod(KeyPath, 0o600)
		return CertPath, KeyPath, nil
	}
	if err := GenerateSelfSignedCert(CertPath, KeyPath); err != nil {
		return "", "", err
	}
	return CertPath, KeyPath, nil
}

func GetCertInfo() map[string]any {
	fi, err := os.Stat(CertPath)
	if err != nil {
		return map[string]any{"status": "none", "is_self_signed": true, "issuer": "", "days_left": 0}
	}
	sig := fmt.Sprintf("%s:%d:%d", CertPath, fi.ModTime().UnixNano(), fi.Size())
	infoMu.Lock()
	if sig == cacheSig && cacheInfo != nil {
		cp := make(map[string]any, len(cacheInfo))
		for k, v := range cacheInfo {
			cp[k] = v
		}
		infoMu.Unlock()
		return cp
	}
	infoMu.Unlock()

	raw, err := os.ReadFile(CertPath)
	if err != nil {
		return map[string]any{"status": "error", "is_self_signed": true, "issuer": "Error", "days_left": 0}
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return map[string]any{"status": "error", "is_self_signed": true, "issuer": "Invalid PEM", "days_left": 0}
	}
	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return map[string]any{"status": "error", "is_self_signed": true, "issuer": "Parse Error", "days_left": 0}
	}
	issuer := parsed.Issuer.CommonName
	if issuer == "" && len(parsed.Issuer.Organization) > 0 {
		issuer = parsed.Issuer.Organization[0]
	}
	if issuer == "" {
		issuer = "Unknown"
	}
	subject := parsed.Subject.CommonName
	isSelf := (issuer != "" && issuer == subject) || strings.Contains(issuer, "wimotek.internal") || strings.Contains(issuer, "xray.internal")
	daysLeft := int(time.Until(parsed.NotAfter).Hours() / 24)
	if daysLeft < 0 {
		daysLeft = 0
	}
	status := "valid"
	if daysLeft <= 0 {
		status = "expired"
	}
	info := map[string]any{
		"status":         status,
		"is_self_signed": isSelf,
		"issuer":         issuer,
		"days_left":      daysLeft,
		"cert_path":      CertPath,
		"key_path":       KeyPath,
	}
	infoMu.Lock()
	cacheSig = sig
	cacheInfo = info
	infoMu.Unlock()
	cp := make(map[string]any, len(info))
	for k, v := range info {
		cp[k] = v
	}
	return cp
}
