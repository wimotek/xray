package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/cert"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/scheduler"
	"wimotek/hub-go/internal/server"
	"wimotek/hub-go/internal/version"
	"wimotek/hub-go/internal/webui"
)

type certReloader struct {
	mu          sync.RWMutex
	certPath    string
	keyPath     string
	cert        *tls.Certificate
	certModTime time.Time
	keyModTime  time.Time
	lastCheck   time.Time
}

func newCertReloader(certPath, keyPath string) (*certReloader, error) {
	cr := &certReloader{certPath: certPath, keyPath: keyPath}
	if err := cr.reload(); err != nil {
		return nil, err
	}
	return cr, nil
}

func (cr *certReloader) reload() error {
	kp, err := tls.LoadX509KeyPair(cr.certPath, cr.keyPath)
	if err != nil {
		return err
	}
	var cMod, kMod time.Time
	if st, err := os.Stat(cr.certPath); err == nil {
		cMod = st.ModTime()
	}
	if st, err := os.Stat(cr.keyPath); err == nil {
		kMod = st.ModTime()
	}
	cr.mu.Lock()
	cr.cert = &kp
	cr.certModTime = cMod
	cr.keyModTime = kMod
	cr.lastCheck = time.Now()
	cr.mu.Unlock()
	return nil
}

func (cr *certReloader) maybeAutoReload() {
	now := time.Now()
	cr.mu.RLock()
	shouldCheck := now.Sub(cr.lastCheck) >= 15*time.Second
	prevC, prevK := cr.certModTime, cr.keyModTime
	cr.mu.RUnlock()
	if !shouldCheck {
		return
	}
	cSt, errC := os.Stat(cr.certPath)
	kSt, errK := os.Stat(cr.keyPath)
	if errC != nil || errK != nil {
		cr.mu.Lock()
		cr.lastCheck = now
		cr.mu.Unlock()
		return
	}
	if cSt.ModTime().Equal(prevC) && kSt.ModTime().Equal(prevK) {
		cr.mu.Lock()
		cr.lastCheck = now
		cr.mu.Unlock()
		return
	}
	if err := cr.reload(); err != nil {
		log.Printf("[TLS] Auto cert reload failed: %v", err)
		cr.mu.Lock()
		cr.lastCheck = now
		cr.mu.Unlock()
	} else {
		log.Printf("[TLS] Detected updated TLS certificate on disk and reloaded automatically")
	}
}

func (cr *certReloader) getCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	cr.maybeAutoReload()
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	if cr.cert == nil {
		return nil, errors.New("TLS certificate not loaded")
	}
	return cr.cert, nil
}

func runHealthcheck() int {
	cfg := config.Get()
	scheme := "https"
	if !cfg.SSLEnable || cfg.SeparateFrontend {
		scheme = "http"
	}
	url := fmt.Sprintf("%s://127.0.0.1:%d/healthz", scheme, cfg.WebPort)
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	client := &http.Client{Transport: tr, Timeout: 4 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return 0
	}
	return 1
}

func main() {
	healthFlag := flag.Bool("healthcheck", false, "Probe local /healthz endpoint and exit")
	versionFlag := flag.Bool("version", false, "Print version information and exit")
	flag.Parse()
	if *versionFlag {
		fmt.Println(version.String())
		return
	}
	if *healthFlag {
		os.Exit(runHealthcheck())
	}

	cfg := config.Get()
	log.Printf("==> Starting Wimotek Hub %s (Go single binary) on port %d (ssl=%v, separate_frontend=%v, mode=%s)",
		version.Version, cfg.WebPort, cfg.SSLEnable, cfg.SeparateFrontend, cfg.AppMode)

	cache.Init(nil)
	if err := db.Get().InitDB(false); err != nil {
		log.Printf("[DB] Initial database open deferred (setup wizard may be required): %v", err)
	} else {
		log.Printf("[DB] Ready (dialect=%s, setup_required=%v)", db.Get().Dialect(), db.Get().IsSetupRequired())
	}

	webFS, err := webui.FS()
	if err != nil {
		log.Printf("[WebUI] Embedded assets unavailable: %v", err)
	}

	srv := server.New(webFS)
	addr := ":" + strconv.Itoa(cfg.WebPort)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	stopCh := make(chan struct{})
	scheduler.Start(stopCh)

	var reloader *certReloader
	useTLS := cfg.SSLEnable && !cfg.SeparateFrontend
	if useTLS {
		cPath, kPath, err := cert.EnsureCertificates()
		if err != nil {
			log.Fatalf("[TLS] Failed to prepare TLS certificates: %v", err)
		}
		reloader, err = newCertReloader(cPath, kPath)
		if err != nil {
			log.Fatalf("[TLS] Failed to load TLS key pair: %v", err)
		}
		srv.OnCertReload = reloader.reload
		httpSrv.TLSConfig = &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: reloader.getCertificate,
		}
	}

	hupCh := make(chan os.Signal, 1)
	signal.Notify(hupCh, syscall.SIGHUP)
	go func() {
		for range hupCh {
			if reloader != nil {
				if err := reloader.reload(); err != nil {
					log.Printf("[TLS] SIGHUP cert reload failed: %v", err)
				} else {
					log.Printf("[TLS] SIGHUP cert reloaded successfully")
				}
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		if useTLS {
			log.Printf("==> HTTPS server listening on %s", addr)
			errCh <- httpSrv.ListenAndServeTLS("", "")
		} else {
			log.Printf("==> HTTP server listening on %s", addr)
			errCh <- httpSrv.ListenAndServe()
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("==> Received %v, shutting down gracefully...", sig)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("==> HTTP server failed: %v", err)
		}
		return
	}

	close(stopCh)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		log.Printf("==> Graceful shutdown error: %v", err)
	}
	_ = db.Get().ResetEngine()
	log.Printf("==> Hub stopped cleanly")
}
