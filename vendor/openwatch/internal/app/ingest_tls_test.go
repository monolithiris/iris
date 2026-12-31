// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/netowner"
	"openwatch/internal/paths"
	"openwatch/internal/telemetry"
)

func writeTestTLSPair(t *testing.T, dir string) (certPath, keyPath string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return certPath, keyPath, pool
}

// Catches: HTTPS telemetry ingest failing TLS handshake or local/remote network validation regressing.
func TestIngestTLSAndRemoteNetworkConfig(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, pool := writeTestTLSPair(t, dir)

	cfg := DefaultConfig()
	cfg.IngestCert = certFile
	if _, err := Resolve(cfg, paths.Paths{}); err == nil {
		t.Fatal("mismatched cert without key unexpectedly resolved")
	}

	localNonLoopback := DefaultConfig()
	localNonLoopback.IngestBind = "0.0.0.0"
	if _, err := resolveNetwork(localNonLoopback); err == nil {
		t.Fatal("non-loopback IngestBind outside hosting mode unexpectedly allowed")
	}

	hostCfg := DefaultConfig()
	hostCfg.Hosting = true
	hostCfg.Bind = "0.0.0.0"
	hostCfg.Advertise = "198.51.100.10"
	hostCfg.SourceURL = "https://example.org"
	hostCfg.IngestBind = "0.0.0.0"
	if resolved, err := resolveNetwork(hostCfg); err != nil || resolved.IngestBind != "0.0.0.0" {
		t.Fatalf("resolveNetwork(hostCfg) = (%q, %v)", resolved.IngestBind, err)
	}

	logPath := filepath.Join(dir, "telemetry.jsonl")
	reports, err := telemetry.Open(logPath)
	if err != nil {
		t.Fatal(err)
	}
	games := newLocalGames(`C:\game\client.exe`, "Alpha")
	games.peerOf = func(net.Conn) (netowner.Process, error) {
		return netowner.Process{PID: 7, Image: `C:\game\client.exe`}, nil
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done, err := startIngest(ctx, l, certFile, keyFile, games, reports, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool},
		},
	}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("https://%s/data", l.Addr()), bytes.NewReader(envelopeOf("Pro.Client.Engine", "GameData", "tls-ok")))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Close = true
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("HTTPS POST failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HTTPS status = %d, want 200", resp.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	reports.Close()

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"group":"Pro.Client.Engine/GameData"`) {
		t.Fatalf("TLS event missing from log: %s", raw)
	}
}
